package hub

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// ingest stores one event. It is idempotent. An error makes the connector
// deliver the event again.
func (h *Hub) ingest(ctx context.Context, x *link, e connector.Event) error {
	switch e := cleanEvent(e).(type) {
	case connector.Connected:
		return nil // The link handles it.
	case connector.MessageReceived:
		err := h.ingestMessage(ctx, x, e, time.Since(orNow(e.At)) > oldAge)
		h.photosWanted() // The message can have a new person.
		return err
	case connector.MessageEdited:
		return h.ingestChange(ctx, x, e.ConversationID, func(q *db.Queries, conv string) (string, *string, error) {
			delivery, signature, err := h.signatureOf(ctx, q, conv, e.ExternalID)
			if err != nil {
				return "", nil, err
			}
			body, mentions, err := h.readMentions(ctx, q, x.network, strings.TrimSuffix(e.Body, signature), e.Mentions)
			if err != nil {
				return "", nil, err
			}
			answer := body
			if !h.capabilities(x.network).Replies {
				_, answer = core.ReadQuote(body)
			}
			row, err := q.EditMessage(ctx, db.EditMessageParams{
				Signature: signature, Body: body, Answer: answer, Mentions: mentions, At: &e.At, OwnerID: h.ownerID, ConversationID: &conv, ExternalID: e.ExternalID,
			})
			if err == nil && signature != "" { // The next change also finds the signature.
				err = q.SetDeliveryBody(ctx, db.SetDeliveryBodyParams{ID: delivery, Body: e.Body})
			}
			return row.ID, row.TeamID, err
		})
	case connector.MessageDeleted:
		return h.ingestDeletion(ctx, x, e)
	case connector.PositionChanged:
		return h.ingestPosition(ctx, x, e)
	case connector.CardAnswered:
		return h.ingestAnswer(ctx, x, e)
	case connector.CardCounted:
		return h.ingestCounts(ctx, x, e)
	case connector.ReactionChanged:
		return h.ingestReaction(ctx, x, e, false)
	case connector.ReactionsCounted:
		return h.ingestReactionCounts(ctx, x, e)
	case connector.MessagesArrived:
		return h.ingestReceipt(ctx, x, receipt{conversationID: e.ConversationID, externalID: e.ExternalID, only: e.Only, from: e.From, at: orNow(e.At)})
	case connector.MessagesRead:
		if e.ByOwner {
			return h.ingestOwnRead(ctx, x, e)
		}
		return h.ingestReceipt(ctx, x, receipt{conversationID: e.ConversationID, externalID: e.ExternalID, read: true, from: e.From, at: orNow(e.At), sentAt: e.SentAt})
	case connector.Typing:
		return h.ingestTyping(ctx, x, e)
	case connector.TimerChanged:
		return h.ingestTimer(ctx, x, e)
	case connector.PresenceChanged:
		return h.ingestPresence(ctx, x, e)
	case connector.CallReceived:
		return h.ingestCall(ctx, x, e)
	case connector.CallChanged:
		return h.setCallState(ctx, e.CallID, e.State, e.Error, e.At)
	case connector.PhotoChanged:
		// The search has the limits of each round, also for a network that tells
		// many changes.
		err := h.q.ForgetPhotoCheck(ctx, db.ForgetPhotoCheckParams{OwnerID: h.ownerID, Network: x.network, Address: cmp.Or(e.ConversationID, e.Address)})
		h.photosWanted()
		return err
	default:
		return fmt.Errorf("unknown event %T", e)
	}
}

// signatureOf returns the delivery of a message of the user, and the signature
// that the network has below its text, with the empty line before it. Tutti does
// not show the signature.
func (h *Hub) signatureOf(ctx context.Context, q *db.Queries, conv, externalID string) (delivery, signature string, err error) {
	d, err := q.FindDeliveredText(ctx, db.FindDeliveredTextParams{OwnerID: h.ownerID, ConversationID: conv, ExternalID: externalID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	if rest, ok := strings.CutPrefix(d.Sent, d.Body); ok && strings.HasPrefix(rest, "\n\n") {
		signature = rest
	}
	return d.ID, signature, err
}

// oldAge is the age of a message or a reaction that is only a part of the
// history: it is read, and nobody gets a notification or a copy of it.
const oldAge = 31 * 24 * time.Hour

func (h *Hub) ingestMessage(ctx context.Context, x *link, e connector.MessageReceived, history bool) error {
	network := x.network
	if old, err := h.tooOld(ctx, x, e); err != nil || old {
		return err
	}
	if e.Conversation.Peer == nil {
		h.groupMu.Lock()
		defer h.groupMu.Unlock()
	}
	var personID, teamID, senderID, writerID string
	var isNew, noted, answered bool
	var read []string
	var timed *db.Conversation // The timer of the chat, or of a message of Tutti, changed.
	var news *news
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		// A network gives a message again, for example each email of the last
		// month at each start. It stops here, before the work of a new message.
		known, err := q.IsKnownMessage(ctx, db.IsKnownMessageParams{
			OwnerID: h.ownerID, AccountID: x.accountID, ConversationExternalID: e.Conversation.ID, ExternalID: e.ExternalID,
		})
		if err != nil || known {
			return err
		}
		conv, peer, err := h.findConversation(ctx, q, x, e.Conversation)
		if err != nil {
			return err
		}
		if e.Timer > 0 && !history {
			changed, err := h.storeTimer(ctx, q, conv.ID, e.Timer, orNow(e.At))
			if err != nil {
				return err
			}
			if changed {
				timed = &conv
			}
		}
		if e.Sender == nil {
			own, err := q.IsOwnDelivery(ctx, db.IsOwnDeliveryParams{
				OwnerID: h.ownerID, Ref: e.Ref, ConversationID: conv.ID, ExternalID: e.ExternalID,
			})
			if err != nil {
				return err
			}
			if own {
				if e.Timer > 0 {
					timed = &conv
				}
				return h.startOwnTimer(ctx, q, conv.ID, e)
			}
			// Without a Ref, this can be the echo of a send that is not
			// recorded yet. Wait until the send finishes.
			if e.Ref == "" && !history {
				busy, err := q.HasSendingDelivery(ctx, db.HasSendingDeliveryParams{OwnerID: h.ownerID, ConversationID: conv.ID})
				if err != nil {
					return err
				}
				if busy {
					return errors.New("a send is in progress in this conversation")
				}
			}
		}
		msg := db.CreateMessageParams{
			ID: newID(), OwnerID: h.ownerID, ConversationID: &conv.ID, ExternalID: &e.ExternalID,
			Body: e.Body, SentAt: e.At, Notice: e.Notice,
		}
		senderName := ""
		if e.Sender != nil {
			sender := peer
			if sender == nil {
				if sender, err = h.findIdentity(ctx, q, network, *e.Sender); err != nil {
					return err
				}
			}
			senderID, senderName, writerID = sender.ID, sender.DisplayName, sender.PersonID
			msg.SenderIdentityID = &senderID
			msg.Unread = !e.Seen && !history
		}
		team, err := h.findMailTeam(ctx, q, x, conv, e)
		if err != nil {
			return err
		}
		body := e.Body
		if team == nil {
			if team, body, err = h.findTeam(onTx(ctx, tx), q, conv, e); errors.Is(err, errOldGroup) {
				return nil
			} else if err != nil {
				return err
			}
		}
		msg.Subject = e.Subject
		if team != nil {
			msg.TeamID, msg.Body, teamID = &team.ID, body, team.ID
		} else {
			personID = peer.PersonID
		}
		question, err := h.linkAnswer(ctx, q, &msg, team, x, e)
		if err != nil {
			return err
		}
		if err := h.nameMentions(ctx, q, network, e, &msg); err != nil {
			return err
		}
		body = msg.Body
		msg.ForwardedFrom = e.ForwardedFrom
		if e.Timer > 0 {
			if stays, err := h.setTimer(onTx(ctx, tx), x, &msg, e, personID+teamID); err != nil || !stays {
				return err
			}
		}
		if e.LiveUntil.IsZero() {
			msg.Place = storePlace(e.Place)
			msg.Card = storeCard(e.Card)
		}
		_, err = q.CreateMessage(ctx, msg)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // The event is a repetition.
		}
		if err != nil {
			return err
		}
		isNew = true
		if err := h.storeMail(ctx, q, network, msg, e); err != nil {
			return err
		}
		var rules *fileRules // Nil when the files stay on the network.
		if len(e.Files) > 0 && time.Since(e.At) < newAge {
			if rules, err = h.fileRules(onTx(ctx, tx)); err != nil {
				return err
			}
		}
		if err := h.receivePlace(ctx, tx, q, msg.ID, e); err != nil {
			return err
		}
		names := make([]string, len(e.Files))
		for i, f := range e.Files {
			names[i] = f.Name
			file, err := h.saveFile(ctx, q, &msg.ID, f, rules.roll(network, personID+teamID))
			if err != nil {
				return err
			}
			if rules.get(network, personID+teamID, f) {
				if err := h.insert(ctx, tx, fileArgs{FileID: file.ID}, river.InsertOpts{Queue: fileQueue, MaxAttempts: fileTries}); err != nil {
					return err
				}
			}
		}
		if history || e.Notice {
			return nil
		}
		if err := h.readNumbers(ctx, q, msg); err != nil {
			return err
		}
		if answered, err = h.closeDrafts(ctx, q, db.DismissDraftsParams{ConversationID: msg.ConversationID}); err != nil {
			return err
		}
		if e.Sender == nil {
			// The owner answered in the native app, so the owner read the rest.
			read, err = q.MarkConversationRead(ctx, db.MarkConversationReadParams{OwnerID: h.ownerID, ConversationID: &conv.ID, SentAt: e.At})
			if err != nil {
				return err
			}
			if err := q.MarkMessageActivityRead(ctx, db.MarkMessageActivityReadParams{OwnerID: h.ownerID, MessageIds: list(read)}); err != nil {
				return err
			}
			noted = len(read) > 0
		} else if title, err := h.titleOf(ctx, q, personID, senderName); err != nil {
			return err
		} else if news, noted, err = h.noteMessage(ctx, tx, q, msg, network, x.accountID, personID, title, team, newsText(msg, !e.LiveUntil.IsZero(), names), e.Mentioned || connector.ForOwner(e.Mentions)); err != nil {
			return err
		} else if err := h.tellWebhooks(ctx, tx, webhookEvent{
			Event: "message.received", Network: network, MessageID: msg.ID, PersonID: personID, TeamID: teamID,
		}, x.accountID); err != nil {
			return err
		}
		if team == nil || core.Mode(team.Mode) != core.Relay {
			return nil
		}
		if e.Sender != nil {
			senderName = core.PublicName(senderName, e.Sender.Address) // The address stays private.
		}
		copied := envelope{sender: senderName, forwardedFrom: e.ForwardedFrom, question: question, files: names}
		if !e.LiveUntil.IsZero() {
			body = strings.TrimSpace(body + "\n[Live location, only on " + core.Label(network) + "]")
		} else {
			copied.place, copied.card = e.Place, e.Card
		}
		return h.forward(ctx, tx, q, *team, conv.ID, msg.ID, body, copied)
	})
	if err == nil && (timed != nil || (isNew && e.Timer > 0)) {
		h.timersChanged()
	}
	if err == nil && timed != nil {
		err = h.tellConversation(ctx, *timed)
	}
	if err == nil && isNew && !history {
		h.bus.chat(personID, teamID)
		if senderID != "" {
			h.bus.typingEnds(personID, teamID, senderID)
		}
		h.lines.read(read)
		if noted {
			h.bus.activity()
		}
		if answered {
			h.workflowChanged()
		}
		if news != nil {
			news.writerID, news.accounts = writerID, []string{x.accountID}
			h.notify(ctx, *news)
		}
	}
	return err
}

// linkAnswer finds the question that a message answers, and returns its text.
// An answer never links to a message of a different chat, and shows no quote of
// it, because its text can be private. When Tutti does not have the question, the
// answer keeps the quote of the network.
func (h *Hub) linkAnswer(ctx context.Context, q *db.Queries, msg *db.CreateMessageParams, team *db.Team, x *link, e connector.MessageReceived) (string, error) {
	quote, answer := connector.Quote{}, msg.Body
	if e.Quote != nil {
		quote = *e.Quote
	}
	if e.ReplyTo == "" && !h.capabilities(x.network).Replies {
		quote.Body, answer = core.ReadQuote(msg.Body)
	}
	question, err := h.findQuestion(ctx, q, msg, x, e, quote.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		// The text can be private, so it does not go to the other people of a relay.
		if team == nil || core.Mode(team.Mode) != core.Relay {
			msg.Body, msg.QuotedText, msg.QuotedName, msg.QuotedMine = answer, quote.Body, quote.Author, quote.Mine
		}
		return "", nil
	}
	if err != nil || value(question.TeamID) != value(msg.TeamID) {
		return "", err
	}
	threads := h.capabilities(x.network).Threads
	if msg.TeamID != nil {
		legs, err := q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: *msg.TeamID})
		if err != nil {
			return "", err
		}
		threads = h.anyThreads(legs)
	}
	msg.Body, msg.ReplyToID = answer, &question.ID
	msg.ThreadID = threadOf(question.ID, question.ThreadID)
	msg.AlsoInChat, msg.FromQuote = e.InChat || !threads, !threads
	return question.Body, nil
}

// findQuestion finds a question by its ID on the network, or else by its text.
func (h *Hub) findQuestion(ctx context.Context, q *db.Queries, msg *db.CreateMessageParams, x *link, e connector.MessageReceived, text string) (db.FindMessageByExternalIDRow, error) {
	if e.ReplyTo == "" {
		if text == "" {
			return db.FindMessageByExternalIDRow{}, pgx.ErrNoRows
		}
		quoted, err := q.FindQuotedMessage(ctx, db.FindQuotedMessageParams{
			OwnerID: h.ownerID, ConversationID: msg.ConversationID, At: e.At, Quote: text, Start: core.QuoteStart(text),
		})
		return db.FindMessageByExternalIDRow(quoted), err
	}
	question, err := q.FindMessageByExternalID(ctx, db.FindMessageByExternalIDParams{
		OwnerID: h.ownerID, ConversationID: msg.ConversationID, ExternalID: e.ReplyTo,
	})
	if errors.Is(err, pgx.ErrNoRows) && msg.TeamID != nil && core.IsMail(x.network) {
		var mail db.FindMailRow
		mail, err = q.FindMail(ctx, db.FindMailParams{OwnerID: h.ownerID, AccountID: x.accountID, ExternalID: e.ReplyTo})
		question = db.FindMessageByExternalIDRow(mail)
	}
	return question, err
}

func (h *Hub) ingestReaction(ctx context.Context, x *link, e connector.ReactionChanged, history bool) error {
	old := history || time.Since(orNow(e.At)) > oldAge
	network := x.network
	var personID, teamID string
	var news *news
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		conv, err := q.FindConversation(ctx, db.FindConversationParams{OwnerID: h.ownerID, AccountID: x.accountID, ExternalID: e.ConversationID})
		if err != nil {
			return err
		}
		m, err := q.FindMessageByExternalID(ctx, db.FindMessageByExternalIDParams{OwnerID: h.ownerID, ConversationID: &conv.ID, ExternalID: e.ExternalID})
		if err != nil {
			return err
		}
		teamID = value(m.TeamID)
		var from *db.Identity
		if e.From != nil {
			if from, err = h.findIdentity(ctx, q, network, *e.From); err != nil {
				return err
			}
			personID = from.PersonID
		}
		if teamID != "" {
			personID = "" // The news of a team opens the team, not the chat of the person.
		}
		changed, err := h.storeReaction(ctx, q, network, m.ID, from, e.Emoji, e.Removed)
		if err != nil || !changed || old || e.Removed || from == nil || m.SenderIdentityID != nil {
			return err
		}
		err = q.CreateActivity(ctx, db.CreateActivityParams{
			ID: newID(), OwnerID: h.ownerID, Kind: "reaction", IdentityID: &from.ID, MessageID: &m.ID, Emoji: e.Emoji, CreatedAt: orNow(e.At),
		})
		news = newNews(core.NewsReaction, network, personID, teamID, from.DisplayName, e.Emoji+" "+m.Body)
		news.accounts = []string{x.accountID}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // Tutti does not have this message.
	}
	if err != nil {
		return err
	}
	if history {
		return nil
	}
	h.bus.chat(personID, teamID)
	h.bus.activity()
	if news != nil && time.Since(orNow(e.At)) < maxLateness {
		h.notify(ctx, *news)
	}
	return nil
}

// ingestReactionCounts keeps how many people reacted that the network does not
// name.
func (h *Hub) ingestReactionCounts(ctx context.Context, x *link, e connector.ReactionsCounted) error {
	return h.ingestChange(ctx, x, e.ConversationID, func(q *db.Queries, conv string) (string, *string, error) {
		m, err := q.FindMessageByExternalID(ctx, db.FindMessageByExternalIDParams{OwnerID: h.ownerID, ConversationID: &conv, ExternalID: e.ExternalID})
		if err != nil {
			return "", nil, err
		}
		err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
			if err := q.ClearUnnamedReactions(ctx, db.ClearUnnamedReactionsParams{OwnerID: h.ownerID, MessageID: m.ID}); err != nil {
				return err
			}
			for emoji, people := range e.Counts {
				err := q.SetUnnamedReactions(ctx, db.SetUnnamedReactionsParams{OwnerID: h.ownerID, MessageID: m.ID, Emoji: emoji, People: int32(people)}) //nolint:gosec // A number of people.
				if err != nil {
					return err
				}
			}
			return nil
		})
		return m.ID, m.TeamID, err
	})
}

// forward copies a message to all the other legs of a relay team.
func (h *Hub) forward(ctx context.Context, tx pgx.Tx, q *db.Queries, team db.Team, fromConv, messageID, body string, e envelope) error {
	legs, err := q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: team.ID})
	if err != nil {
		return err
	}
	e.tag = team.Tag
	for _, leg := range legs {
		if leg.ConversationID == fromConv {
			continue
		}
		d := draftDelivery{leg.ConversationID, leg.Network, e.wire(leg.Network, h.capabilities(leg.Network), leg.IsGroup, body)}
		id, err := h.storeDelivery(ctx, q, messageID, d)
		if err != nil {
			return err
		}
		if err := h.enqueueSend(ctx, tx, id, d.network); err != nil {
			return err
		}
	}
	return nil
}

var errOldGroup = errors.New("the message is from before the user left the group")

// findTeam returns the team of a message, or nil for a private message. In a
// direct conversation, only a message that starts with the team tag goes to
// the team. All other messages stay private.
func (h *Hub) findTeam(ctx context.Context, q *db.Queries, conv db.Conversation, e connector.MessageReceived) (*db.Team, string, error) {
	teams, err := q.ListTeamsOfConversation(ctx, db.ListTeamsOfConversationParams{OwnerID: h.ownerID, ConversationID: conv.ID})
	if err != nil {
		return nil, "", err
	}
	if e.Conversation.Peer != nil {
		if e.Sender == nil {
			return nil, "", nil
		}
		tag, rest := core.ParseTag(e.Body)
		for _, t := range teams {
			if tag == t.Tag {
				return &t, rest, nil
			}
		}
		return nil, "", nil
	}
	if len(teams) > 0 {
		if core.Mode(teams[0].Mode) == core.Native && !core.IsMail(conv.Network) {
			err = h.syncMembers(ctx, q, teams[0], e.Conversation)
		}
		return &teams[0], e.Body, err
	}
	// An import can give an older message of a group that the user left. It must
	// not make a new team.
	old, err := q.HasLaterTeamMessage(ctx, db.HasLaterTeamMessageParams{OwnerID: h.ownerID, ConversationID: &conv.ID, At: e.At})
	if err != nil {
		return nil, "", err
	}
	if old {
		return nil, "", errOldGroup
	}
	// A group that exists on the network and that Tutti sees for the first time.
	tags, err := q.ListTeamTags(ctx, h.ownerID)
	if err != nil {
		return nil, "", err
	}
	name := e.Conversation.Title
	if name == "" {
		name = core.Label(conv.Network)
	}
	team := db.Team{ID: newID(), Name: name, Mode: string(core.Native), Tag: core.NewTag(name, tags)}
	err = q.CreateTeam(ctx, db.CreateTeamParams{ID: team.ID, OwnerID: h.ownerID, Name: name, Mode: team.Mode, Tag: team.Tag})
	if err != nil {
		return nil, "", err
	}
	err = q.AddTeamLeg(ctx, db.AddTeamLegParams{OwnerID: h.ownerID, TeamID: team.ID, ConversationID: conv.ID})
	if err != nil {
		return nil, "", err
	}
	group := e.Conversation
	if len(group.Members) == 0 && e.Sender != nil {
		// The network could not describe the group. Its first known member
		// is the person who wrote.
		group.Members, group.Partial = []connector.Contact{*e.Sender}, true
	}
	return &team, e.Body, h.syncMembers(ctx, q, team, group)
}

// syncMembers makes the members of a native team equal to the group. The
// context must be on the transaction of q.
func (h *Hub) syncMembers(ctx context.Context, q *db.Queries, team db.Team, group connector.Conversation) error {
	members := group.Members
	if len(members) == 0 {
		return nil // The network did not give the list.
	}
	if known := !group.Partial; known != team.MembersKnown {
		if err := q.SetMembersKnown(ctx, db.SetMembersKnownParams{OwnerID: h.ownerID, ID: team.ID, MembersKnown: known}); err != nil {
			return err
		}
	}
	legs, err := q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: team.ID})
	if err != nil {
		return err
	}
	// Some networks send the list with each message. The hub reads the
	// stored members one time, and writes only what is different.
	network := legs[0].Network
	current, err := q.ListMemberIdentities(ctx, db.ListMemberIdentitiesParams{OwnerID: h.ownerID, TeamID: team.ID})
	if err != nil {
		return err
	}
	stored := make(map[string]db.Identity, len(current))
	for _, i := range current {
		if i.Network == network {
			stored[i.Address] = i
		}
	}
	keep := make([]string, 0, len(members))
	var joined []string
	for _, m := range members {
		identity, isMember := stored[m.Address]
		if phone, email := contactDetails(network, m); !isMember || newName(identity, m) != "" || missesDetails(identity, phone, email) {
			found, err := h.findIdentity(ctx, q, network, m)
			if err != nil {
				return err
			}
			identity = *found
		}
		keep = append(keep, identity.ID)
		if !isMember {
			joined = append(joined, identity.ID)
		}
	}
	left := slices.ContainsFunc(current, func(i db.Identity) bool { return !slices.Contains(keep, i.ID) })
	if len(joined) == 0 && !left {
		return nil
	}
	change := func() error {
		for _, id := range joined {
			if err := q.AddTeamMember(ctx, db.AddTeamMemberParams{OwnerID: h.ownerID, TeamID: team.ID, IdentityID: id}); err != nil {
				return err
			}
		}
		return q.RemoveOtherTeamMembers(ctx, db.RemoveOtherTeamMembersParams{OwnerID: h.ownerID, TeamID: team.ID, KeepIdentityIds: keep})
	}
	if len(current) == 0 {
		return change() // A new group takes the rules of the chat with the same people.
	}
	return h.changePeople(ctx, q, team.ID, change)
}

// contactDetails returns the phone and the email of a contact. On some
// networks the address is one of them.
func contactDetails(network string, c connector.Contact) (phone, email string) {
	phone, email = core.NormalizePhone(c.Phone), core.NormalizeEmail(c.Email)
	switch network {
	case "sms", "whatsapp":
		if phone == "" {
			phone = core.NormalizePhone(c.Address)
		}
	case "email", "teams":
		if email == "" {
			email = core.NormalizeEmail(c.Address)
		}
	}
	return phone, email
}

// newName returns the name that a contact gives to an identity that has only
// a number or an address as its name. It is empty when the name stays.
func newName(identity db.Identity, c connector.Contact) string {
	old := identity.DisplayName
	if name := strings.TrimSpace(c.Name); name != "" && name != old && !core.IsNumber(name) && (core.IsNumber(old) || old == identity.Address) {
		return name
	}
	return ""
}

// missesDetails tells that a contact has a phone or an email that the identity
// does not have yet.
func missesDetails(identity db.Identity, phone, email string) bool {
	return (phone != "" && identity.Phone == "") || (email != "" && identity.Email == "")
}

// findConversation returns the stored conversation, and the other person when
// it is direct. It creates what is missing.
func (h *Hub) findConversation(ctx context.Context, q *db.Queries, x *link, c connector.Conversation) (db.Conversation, *db.Identity, error) {
	var peer *db.Identity
	var identityID *string
	if c.Peer != nil {
		var err error
		if peer, err = h.findIdentity(ctx, q, x.network, *c.Peer); err != nil {
			return db.Conversation{}, nil, err
		}
		identityID = &peer.ID
	}
	conv, err := q.UpsertConversation(ctx, db.UpsertConversationParams{
		ID: newID(), OwnerID: h.ownerID, AccountID: x.accountID, Network: x.network,
		ExternalID: c.ID, IdentityID: identityID,
	})
	return conv, peer, err
}

// findIdentity returns the identity of a contact. A new contact is a new
// person, unless one contact in the address book has the two addresses.
func (h *Hub) findIdentity(ctx context.Context, q *db.Queries, network string, c connector.Contact) (*db.Identity, error) {
	phone, email := contactDetails(network, c)
	identity, err := q.FindIdentity(ctx, db.FindIdentityParams{OwnerID: h.ownerID, Network: network, Address: c.Address})
	if err == nil {
		if name := newName(identity, c); name != "" {
			if err := q.NameIdentity(ctx, db.NameIdentityParams{Name: name, OwnerID: h.ownerID, ID: identity.ID, Old: identity.DisplayName}); err != nil {
				return nil, err
			}
			identity.DisplayName = name
		}
		if missesDetails(identity, phone, email) {
			err = q.FillIdentityContact(ctx, db.FillIdentityContactParams{Phone: phone, Email: email, OwnerID: h.ownerID, ID: identity.ID})
		}
		return &identity, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = c.Address
	}
	personName := name
	if unnamed(name, c.Address) {
		// The contact names the person only. The name of the identity can leave
		// in a relay or in a forwarded message, and the contacts never do.
		known, err := contactName(ctx, q, h.ownerID, phone, email)
		if err != nil {
			return nil, err
		}
		personName = cmp.Or(known, name)
	}
	personID, err := h.contactPerson(ctx, q, phone, email)
	if err != nil {
		return nil, err
	}
	if personID == "" {
		personID = newID()
		if err := q.CreatePerson(ctx, db.CreatePersonParams{ID: personID, OwnerID: h.ownerID, Name: personName}); err != nil {
			return nil, err
		}
	}
	identity, err = q.CreateIdentity(ctx, db.CreateIdentityParams{
		ID: newID(), OwnerID: h.ownerID, PersonID: personID, Network: network,
		Address: c.Address, DisplayName: name, Phone: phone, Email: email, Blocked: h.blocks.has(network, c.Address),
	})
	return &identity, err
}

// contactPerson returns the only person who is one contact with these addresses.
// It returns an empty string for a new person, and when the choice is not clear.
func (h *Hub) contactPerson(ctx context.Context, q *db.Queries, phone, email string) (string, error) {
	points := slices.DeleteFunc([]string{phone, email}, func(p string) bool { return p == "" })
	if len(points) == 0 {
		return "", nil
	}
	links, err := h.contactPersons(ctx, q, points)
	if err != nil || len(links) == 0 || slices.ContainsFunc(links, func(l core.ContactPerson) bool { return l.PersonID != links[0].PersonID }) {
		return "", err
	}
	return links[0].PersonID, nil
}

// titleOf returns the name of a person in the notification of a direct message.
// In a team, it is the name of the sender.
func (h *Hub) titleOf(ctx context.Context, q *db.Queries, personID, sender string) (string, error) {
	if personID == "" {
		return sender, nil
	}
	p, err := q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: personID})
	return p.Name, err
}

// ingestChange applies an edit or a deletion. Tutti does not forward changes
// to the other legs of a relay team.
func (h *Hub) ingestChange(ctx context.Context, x *link, convExternalID string, apply func(q *db.Queries, conv string) (string, *string, error)) error {
	conv, err := h.q.FindConversation(ctx, db.FindConversationParams{OwnerID: h.ownerID, AccountID: x.accountID, ExternalID: convExternalID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	id, teamID, err := apply(h.q, conv.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // Tutti does not have this message.
	}
	if err != nil {
		return err
	}
	// A device keeps a copy of each chat, so the event names the chat.
	personID := ""
	if teamID == nil {
		target, err := h.q.GetMessageTarget(ctx, db.GetMessageTargetParams{OwnerID: h.ownerID, ID: id})
		if err != nil {
			return err
		}
		personID = target.PersonID
	}
	h.bus.chat(personID, value(teamID))
	return nil
}

func (h *Hub) ingestCall(ctx context.Context, x *link, e connector.CallReceived) error {
	network := x.network
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		identity, err := h.findIdentity(ctx, q, network, e.From)
		if err != nil {
			return err
		}
		return q.CreateCall(ctx, db.CreateCallParams{
			ID: e.CallID, OwnerID: h.ownerID, IdentityID: identity.ID, Network: network, Incoming: true, StartedAt: orNow(e.At), AccountID: &x.accountID,
		})
	})
	if err == nil {
		h.callChanged(e.CallID)
	}
	return err
}

func orNow(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now()
	}
	return t
}

// cleanEvent removes from each text of an event what the database refuses: the
// character zero, and bytes that are not UTF-8. A connector repeats an event
// until the hub accepts it, so one such text would stop its account for all time.
func cleanEvent(e connector.Event) connector.Event {
	if e == nil {
		return nil
	}
	v := reflect.New(reflect.TypeOf(e)).Elem()
	v.Set(reflect.ValueOf(e))
	cleanText(v)
	return v.Interface().(connector.Event) //nolint:forcetypeassert // The same type as e.
}

func cleanText(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		if s := v.String(); strings.ContainsRune(s, 0) || !utf8.ValidString(s) {
			v.SetString(strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", ""))
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); f.CanSet() {
				cleanText(f)
			}
		}
	case reflect.Slice:
		// Not the content of a file. The connector keeps its own event, so the
		// change goes in a copy.
		if v.Type().Elem().Kind() != reflect.Uint8 && v.Len() > 0 {
			mine := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
			reflect.Copy(mine, v)
			v.Set(mine)
			for i := range v.Len() {
				cleanText(v.Index(i))
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			mine := reflect.New(v.Type().Elem())
			mine.Elem().Set(v.Elem())
			v.Set(mine)
			cleanText(mine.Elem())
		}
	default:
	}
}
