package hub

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
	"github.com/tomMoulard/tutti/internal/voice"
)

// A scheduled message that is later than this does not leave. "I am in front
// of your door" is harmful two days later.
const maxLateness = time.Hour

// maxSendTries ends the new tries long before maxLateness.
const maxSendTries = 5

const (
	maxBody    = 64 << 10
	maxSubject = 300
)

// outgoing is what the user wrote.
type outgoing struct {
	body    string
	topicID string
	files   []string // The IDs of uploads.
	// moved holds the files of a failed message that this one replaces.
	moved   []*tuttiv1.Attachment
	replyTo string
	inChat  bool // Shows a reply also outside of its thread.
	// answers is a message that a workflow answers. The text goes to the same
	// address, from the same account, and it does not quote the message.
	answers string
	// thread is the discussion that an email to one person continues.
	thread string
	// newEmail starts a discussion with this subject.
	newEmail bool
	subject  string
	// forwardedFrom is the author of a copied message, when the user names it.
	forwardedFrom string
	copied        bool // A copy of a message gets no signature.
	// accountID is the account that the user selected.
	accountID string
	// receivers are the people of an email. Empty means everyone.
	receivers []*tuttiv1.Receiver
	// onlyAddress is the person who gets an answer to the sender only. Nil means
	// the one of the last discussion.
	onlyAddress *string
	mentions    []*tuttiv1.Mention // Only for a team.
	// place takes the place of the text and the files. With live, it is the first
	// position of a live location.
	place *core.Place
	live  *live
	card  *core.MessageCard // It also takes the place of the text and the files.
	// asLink sends links to the files, also to a network that carries files.
	asLink bool
}

// draft is a message that is ready to go in the queue.
type draft struct {
	msg        db.CreateMessageParams
	personID   string // Empty for a team.
	files      []string
	deliveries []draftDelivery
	// hold is the time to undo the send.
	hold time.Duration
	// receivers are the people of an email with many people.
	receivers []connector.Receiver
	private   bool // Only one of them gets it.
	place     *core.Place
	live      *live
	card      *core.MessageCard
	links     []fileLink
}

type draftDelivery struct {
	conversationID string
	network        string
	body           string
}

func checkBody(body string) error {
	if strings.TrimSpace(body) == "" {
		return invalid("the message is empty")
	}
	if len(body) > maxBody {
		return invalid("the message is too long")
	}
	return nil
}

// continues returns the message whose discussion this one is in.
func (o outgoing) continues() string { return cmp.Or(o.replyTo, o.thread) }

func (o outgoing) count() int { return len(o.files) + len(o.moved) }

func (o outgoing) check() error {
	if o.count() > maxFiles {
		return invalid("a message can have %d files", maxFiles)
	}
	if (o.count() > 0 || o.place != nil || o.card != nil) && len(o.body) <= maxBody {
		return nil // A file, a place, and a card need no text.
	}
	return checkBody(o.body)
}

// envelope is what changes the text of a message on its way to a network.
type envelope struct {
	tag           string // Set for a team.
	sender        string
	forwardedFrom string
	question      string
	files         []string
	voice         bool // The only file is a recording.
	// rules has the signatures. It is nil for a text that the user did not write.
	rules map[string]*tuttiv1.NetworkRules
	place *core.Place
	live  *live
	card  *core.MessageCard
	// answers is true for a message that shows its question.
	answers bool
	// links has the address of each file, or is empty when no link can leave.
	links  []string
	asLink bool
}

// wire returns the text for one conversation. A network that cannot show a
// question or a file gets them as text. A file that must be alone leaves
// without the question.
func (e envelope) wire(network string, caps connector.Capabilities, isGroup bool, body string) string {
	written := body != ""
	if e.place != nil {
		body = e.withPlace(caps, isGroup, body)
	}
	if e.card != nil && !e.showsCard(caps, isGroup, body) {
		body = strings.TrimSpace(body + "\n" + e.card.Note())
	}
	body = core.ForwardBody(e.forwardedFrom, body)
	if len(e.files) > 0 && (!caps.Files || e.asLink) {
		body = e.nameFiles(body)
	}
	if written {
		body = core.Sign(body, e.rules[network].GetSignature())
	}
	alone := body == "" && (len(e.files) > 0 && caps.NoCaption || e.voice && !caps.VoiceWithText())
	if e.question != "" && !caps.Replies && !alone {
		body = core.QuoteBody(e.question, body)
	}
	if e.tag == "" || alone && e.sender == "" {
		return body
	}
	return core.RelayBody(e.tag, isGroup, e.sender, body)
}

// nameFiles adds the files that do not leave as files to a text.
func (e envelope) nameFiles(body string) string {
	if len(e.links) == 0 {
		return core.FilesNote(body, e.files)
	}
	return core.LinksNote(body, e.files, e.links, fileLinkDays)
}

// leavesApart tells if a recording and its text can leave as two messages. The
// name of the first author must stay together with the recording.
func (e envelope) leavesApart(body string) bool {
	return e.voice && body != "" && e.forwardedFrom == "" && !e.asLink
}

// prepare fills the parts of a draft that a person and a team have in common.
// inChat tells if the question is in the same chat.
func (h *Hub) prepare(ctx context.Context, d *draft, o outgoing, threads bool, inChat func(*tuttiv1.Message, string) error) (envelope, error) {
	e := envelope{forwardedFrom: o.forwardedFrom, place: o.place, live: o.live, card: o.card, asLink: o.asLink}
	d.place, d.live, d.card = o.place, o.live, o.card
	d.msg.Card = storeCard(o.card)
	if o.live == nil {
		d.msg.Place = storePlace(o.place)
	}
	var ids []string
	if len(o.files) > 0 {
		uploads, err := h.q.ListUploads(ctx, db.ListUploadsParams{OwnerID: h.ownerID, Ids: o.files})
		if err != nil {
			return e, err
		}
		if len(uploads) != len(o.files) {
			return e, invalid("a file is missing: add it again")
		}
		for _, u := range uploads {
			e.files = append(e.files, u.Name)
			ids = append(ids, u.ID)
			e.voice = u.Voice
		}
		d.files = o.files
	}
	for _, f := range o.moved {
		e.files = append(e.files, f.Name)
		ids = append(ids, f.Id)
		e.voice = f.Voice
	}
	d.links = h.linkFiles(ids)
	e.links = h.addresses(d.links)
	e.voice = e.voice && len(e.files) == 1
	if !o.copied && o.forwardedFrom == "" {
		s, err := h.options(ctx)
		if err != nil {
			return e, err
		}
		e.rules = s.NetworkRules
	}
	d.msg.ForwardedFrom, d.msg.Copied = o.forwardedFrom, o.copied
	if o.continues() == "" {
		return e, nil
	}
	question, err := h.visibleMessage(ctx, o.continues())
	if err != nil {
		return e, err
	}
	if err := inChat(question.Message, question.personID); err != nil {
		return e, err
	}
	if o.replyTo == "" {
		d.msg.ThreadID, d.msg.AlsoInChat = threadOf(question.Id, optional(question.ThreadId)), true
		return e, nil
	}
	d.msg.ReplyToID, e.answers = &o.replyTo, true
	d.msg.ThreadID = threadOf(question.Id, optional(question.ThreadId))
	d.msg.AlsoInChat, d.msg.FromQuote = o.inChat || !threads, !threads
	if !question.AuthorDeleted {
		e.question = question.Body
	}
	return e, nil
}

// threadOf returns the thread of an answer: an answer to an answer joins its thread.
func threadOf(questionID string, questionThread *string) *string {
	if questionThread != nil {
		return questionThread
	}
	return &questionID
}

// answerIdentity returns the address that a message to a person goes to. An
// answer goes to the address of the question, because the person can have a
// second address with a newer message.
func (h *Hub) answerIdentity(ctx context.Context, personID, network, questionID string) (db.Identity, error) {
	usual, err := h.pickIdentity(ctx, personID, network, "")
	if err != nil || questionID == "" {
		return usual, err
	}
	asked, err := h.q.GetQuestionIdentity(ctx, db.GetQuestionIdentityParams{OwnerID: h.ownerID, ID: questionID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (asked.PersonID != personID || asked.Network != network)) {
		return usual, nil
	}
	return asked, err
}

func (h *Hub) draftToPerson(ctx context.Context, personID, network string, o outgoing) (draft, error) {
	var none draft
	if err := o.check(); err != nil {
		return none, err
	}
	if o.accountID == "" && o.continues() != "" {
		question, err := h.visibleMessage(ctx, o.continues())
		if err != nil {
			return none, err
		}
		if question.Network == network {
			o.accountID = question.AccountId
		}
	}
	if o.accountID == "" && o.answers != "" {
		m, err := h.message(ctx, o.answers)
		if err != nil {
			return none, err
		}
		o.accountID = m.AccountId
	}
	from, err := h.pickLink(ctx, personID, network, o.accountID)
	if err != nil {
		return none, err
	}
	caps := from.connector.Capabilities()
	if o.count() > 0 && (!caps.Files || o.asLink) && h.fileURL == "" {
		return none, precondition("%s cannot send files", core.Label(network))
	}
	person, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: personID})
	if err != nil {
		return none, found(err, "person")
	}
	identity, err := h.answerIdentity(ctx, personID, network, cmp.Or(o.continues(), o.answers))
	if errors.Is(err, pgx.ErrNoRows) {
		return none, precondition("%s has no %s address", person.Name, core.Label(network))
	}
	if err != nil {
		return none, err
	}
	if !core.CanReply(network, identity.Address) {
		return none, precondition("you cannot reply to this sender")
	}
	if err := checkBlocked(identity); err != nil {
		return none, err
	}
	conv, err := h.openDirect(ctx, h.q, from, identity)
	if err != nil {
		return none, err
	}
	d := draft{personID: personID, msg: db.CreateMessageParams{ID: newID(), OwnerID: h.ownerID, ConversationID: &conv.ID, Body: o.body}}
	e, err := h.prepare(ctx, &d, o, caps.Threads, func(q *tuttiv1.Message, id string) error {
		if q.TeamId != "" || id != personID || q.Network != network {
			return invalid("the answer must be on the same network and in the same chat as the question")
		}
		if q.AccountId != from.accountID {
			return invalid("the answer must leave from the account that has the question")
		}
		return nil
	})
	if err != nil {
		return none, err
	}
	if o.newEmail {
		if d.msg.Subject, err = o.subjectWith(e.files); err != nil {
			return none, err
		}
	}
	if err := checkFiles(network, caps, e, o.body, core.ForwardBody(o.forwardedFrom, o.body)); err != nil && !o.asLink {
		return none, err
	}
	text := e.wire(network, caps, false, o.body)
	if err := checkLive(network, o.live, text); err != nil {
		return none, err
	}
	d.deliveries = []draftDelivery{{conv.ID, network, text}}
	if o.topicID == "" {
		return d, nil
	}
	if _, err := h.q.GetTopic(ctx, db.GetTopicParams{OwnerID: h.ownerID, ID: o.topicID}); err != nil {
		return none, found(err, "topic")
	}
	rules, err := h.q.ListTopicRules(ctx, db.ListTopicRulesParams{OwnerID: h.ownerID, PersonID: personID})
	if err != nil {
		return none, err
	}
	for _, r := range rules {
		if r.Network == network && r.TopicID == o.topicID {
			return d, nil // The rule gives the same topic.
		}
	}
	d.msg.TopicIsManual, d.msg.TopicID = true, &o.topicID
	return d, nil
}

func (h *Hub) openDirect(ctx context.Context, q *db.Queries, x *link, identity db.Identity) (db.Conversation, error) {
	externalID, err := x.connector.OpenDirect(ctx, identity.Address)
	if err != nil {
		return db.Conversation{}, connect.NewError(connect.CodeUnavailable, cmp.Or(h.links.refusal(x), err))
	}
	return q.UpsertConversation(ctx, db.UpsertConversationParams{
		ID: newID(), OwnerID: h.ownerID, AccountID: x.accountID, Network: x.network,
		ExternalID: externalID, IdentityID: &identity.ID,
	})
}

func (h *Hub) draftToTeam(ctx context.Context, teamID string, o outgoing) (draft, error) {
	if err := o.check(); err != nil {
		return draft{}, err
	}
	team, err := h.q.GetTeam(ctx, db.GetTeamParams{OwnerID: h.ownerID, ID: teamID})
	if err != nil {
		return draft{}, found(err, "team")
	}
	legs, err := h.q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: teamID})
	if err != nil {
		return draft{}, err
	}
	if len(legs) == 0 {
		return draft{}, errLeft
	}
	d := draft{msg: db.CreateMessageParams{ID: newID(), OwnerID: h.ownerID, TeamID: &teamID, Body: o.body}}
	if d.msg.Mentions, err = h.checkMentions(ctx, teamID, legs, o.body, o.mentions); err != nil {
		return draft{}, err
	}
	e, err := h.prepare(ctx, &d, o, h.anyThreads(legs), func(q *tuttiv1.Message, _ string) error {
		if q.TeamId != teamID {
			return invalid("the answer must be in the same team as the question")
		}
		return nil
	})
	if err != nil {
		return draft{}, err
	}
	e.tag = team.Tag
	if err := h.addMailReceivers(ctx, &d, team, o); err != nil {
		return draft{}, err
	}
	for _, leg := range legs {
		x, err := h.linkOf(leg.AccountID, leg.Network)
		if err != nil {
			return draft{}, err
		}
		text := e.wire(leg.Network, x.connector.Capabilities(), leg.IsGroup, o.body)
		if err := checkFiles(leg.Network, x.connector.Capabilities(), e, o.body, text); err != nil {
			return draft{}, err
		}
		if err := checkLive(leg.Network, o.live, text); err != nil {
			return draft{}, err
		}
		d.deliveries = append(d.deliveries, draftDelivery{leg.ConversationID, leg.Network, text})
	}
	return d, nil
}

// checkFiles tells if the network can carry the files of a message together
// with its text. text is what the network gets for the body.
func checkFiles(network string, caps connector.Capabilities, e envelope, body, text string) error {
	switch {
	case len(e.files) > 1 && caps.OneFile:
		return precondition("%s sends one file with each message", core.Label(network))
	case len(e.files) > 0 && caps.NoCaption && text != "" && !e.leavesApart(body):
		return precondition("%s cannot send a file and a text in one message: send the file first, then the text", core.Label(network))
	}
	return nil
}

// anyThreads tells if one of the networks of a team has threads. All the
// answers in the team then go in a thread.
func (h *Hub) anyThreads(legs []db.ListTeamLegsRow) bool {
	return slices.ContainsFunc(legs, func(l db.ListTeamLegsRow) bool { return h.capabilities(l.Network).Threads })
}

// queue stores a message and its jobs in one transaction. With the same client
// ID, it returns the first message and does nothing else.
func (h *Hub) queue(ctx context.Context, tx pgx.Tx, q *db.Queries, d draft, clientID string, sendAt *timestamppb.Timestamp) (string, error) {
	now := time.Now()
	d.msg.ClientID, d.msg.SentAt = optional(clientID), now
	switch {
	case sendAt != nil:
		at, err := checkSendAt(sendAt)
		if err != nil {
			return "", err
		}
		d.msg.SentAt, d.msg.ScheduledAt, d.msg.PlannedAt = at, &at, &now
	case d.hold > 0:
		at := now.Add(d.hold).Truncate(time.Millisecond)
		d.msg.ScheduledAt, d.msg.Held, d.msg.WrittenAt = &at, true, &now
	}
	identities, err := h.receiverIdentities(ctx, q, &d)
	if err != nil {
		return "", err
	}
	id, err := q.CreateMessage(ctx, d.msg)
	if errors.Is(err, pgx.ErrNoRows) {
		return q.FindMessageByClientID(ctx, db.FindMessageByClientIDParams{OwnerID: h.ownerID, ClientID: &clientID})
	}
	if err != nil {
		return "", err
	}
	if err := h.storeReceivers(ctx, q, id, d.receivers, identities); err != nil {
		return "", err
	}
	if err := h.storeLive(ctx, tx, q, id, d); err != nil {
		return "", err
	}
	if d.card != nil && d.card.Event != nil { // A person who invites comes too.
		if err := storeAnswer(ctx, q, h.ownerID, id, nil, []int{core.Going}, now); err != nil {
			return "", err
		}
	}
	if len(d.files) > 0 {
		n, err := q.AttachFiles(ctx, db.AttachFilesParams{MessageID: id, OwnerID: h.ownerID, Ids: d.files})
		if err != nil {
			return "", err
		}
		if int(n) != len(d.files) {
			return "", invalid("a different message has this file: add it again")
		}
		if err := h.storeLinks(ctx, q, d); err != nil {
			return "", err
		}
	}
	for _, delivery := range d.deliveries {
		if _, err := h.storeDelivery(ctx, q, id, delivery); err != nil {
			return "", err
		}
	}
	if d.msg.ScheduledAt == nil {
		return id, h.leave(ctx, tx, q, id)
	}
	if d.msg.Held {
		// The queue looks for its jobs only every few seconds. The job stays
		// for the case that Tutti stops.
		time.AfterFunc(d.hold+50*time.Millisecond, func() {
			if err := h.releaseDue(context.WithoutCancel(ctx), id, *d.msg.ScheduledAt); err != nil {
				slog.Warn("send a held message, the job queue tries again", "error", err)
			}
		})
	}
	return id, h.scheduleRelease(ctx, tx, id, *d.msg.ScheduledAt)
}

func checkSendAt(ts *timestamppb.Timestamp) (time.Time, error) {
	if err := ts.CheckValid(); err != nil {
		return time.Time{}, invalid("the time is not valid")
	}
	at := ts.AsTime().Truncate(time.Second)
	if at.Before(time.Now().Add(-time.Second)) {
		return at, invalid("the time is in the past")
	}
	return at, nil
}

func (h *Hub) storeDelivery(ctx context.Context, q *db.Queries, messageID string, d draftDelivery) (id string, err error) {
	id = newID()
	return id, q.CreateDelivery(ctx, db.CreateDeliveryParams{
		ID: id, OwnerID: h.ownerID, MessageID: messageID, ConversationID: d.conversationID, Body: d.body,
	})
}

// leave gives the deliveries of a message to the queues of their networks.
func (h *Hub) leave(ctx context.Context, tx pgx.Tx, q *db.Queries, id string) error {
	parts, err := h.parts(onTx(ctx, tx), q, id)
	if err != nil {
		return err
	}
	for _, part := range parts {
		deliveries, err := q.ListQueuedDeliveries(ctx, part)
		if err != nil {
			return err
		}
		for _, d := range deliveries {
			if err := h.enqueueSend(ctx, tx, d.ID, d.Network); err != nil {
				return err
			}
		}
	}
	return nil
}

// parts returns the messages that leave for one that the user wrote. When a
// network cannot carry a recording with a text, the text becomes a second
// message. Before that moment it is one message, so an undo gives all of it back.
func (h *Hub) parts(ctx context.Context, q *db.Queries, id string) ([]string, error) {
	whole := []string{id}
	m, err := q.GetText(ctx, db.GetTextParams{OwnerID: h.ownerID, ID: id})
	if err != nil || m.Body == "" {
		return whole, err
	}
	e, err := h.envelopeOf(ctx, q, m)
	if err != nil || !e.leavesApart(m.Body) {
		return whole, err
	}
	deliveries, err := q.ListQueuedDeliveries(ctx, id)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(deliveries, func(d db.ListQueuedDeliveriesRow) bool { return !h.capabilities(d.Network).VoiceWithText() }) {
		return whole, nil
	}
	text := newID()
	if err := q.CopyText(ctx, db.CopyTextParams{CopyID: text, OwnerID: h.ownerID, ID: id}); err != nil {
		return nil, err
	}
	if err := q.ClearText(ctx, db.ClearTextParams{OwnerID: h.ownerID, ID: id}); err != nil {
		return nil, err
	}
	for _, d := range deliveries {
		if _, err := h.storeDelivery(ctx, q, text, draftDelivery{conversationID: d.ConversationID}); err != nil {
			return nil, err
		}
	}
	for _, part := range []string{id, text} {
		if m, err = q.GetText(ctx, db.GetTextParams{OwnerID: h.ownerID, ID: part}); err != nil {
			return nil, err
		}
		if err := h.rewriteDeliveries(ctx, q, m); err != nil {
			return nil, err
		}
	}
	return []string{id, text}, nil
}

func (h *Hub) enqueueSend(ctx context.Context, tx pgx.Tx, deliveryID, network string) error {
	return h.insert(ctx, tx, sendArgs{DeliveryID: deliveryID}, river.InsertOpts{Queue: sendQueue(network)})
}

// send queues a draft in its own transaction and tells the clients.
func (h *Hub) send(ctx context.Context, d draft, clientID string, sendAt *timestamppb.Timestamp) (id string, err error) {
	answered := false
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if id, err = h.queue(ctx, tx, q, d, clientID, sendAt); err != nil {
			return err
		}
		// The user can send the text of a draft on a different network.
		answered, err = h.closeDrafts(ctx, q, db.DismissDraftsParams{PersonID: optional(d.personID)})
		return err
	})
	if err != nil {
		return "", err
	}
	h.messageChanged(ctx, id)
	if answered {
		h.workflowChanged()
	}
	return id, nil
}

// messageChanged tells the clients which chat to load again.
func (h *Hub) messageChanged(ctx context.Context, messageID string) {
	target, err := h.q.GetMessageTarget(ctx, db.GetMessageTargetParams{OwnerID: h.ownerID, ID: messageID})
	if err != nil {
		slog.Error("find the chat of a message", "error", err)
		return
	}
	if target.TeamID != nil {
		target.PersonID = ""
	}
	h.bus.chat(target.PersonID, value(target.TeamID))
	if target.OnlyPersonID != "" {
		h.bus.chat(target.OnlyPersonID, "")
	}
}

// holdTime is how long the user can undo a send. A chat wins over a network.
func (h *Hub) holdTime(ctx context.Context, network, chatID string) (time.Duration, error) {
	s, err := h.options(ctx)
	if err != nil {
		return 0, err
	}
	n := s.UndoSendSeconds
	if rule := s.NetworkRules[network]; rule != nil && rule.UndoSendSeconds != nil {
		n = *rule.UndoSendSeconds
	}
	chat, err := h.chatOptions(ctx, chatID)
	if err != nil {
		return 0, err
	}
	if chat.UndoSendSeconds != nil {
		n = *chat.UndoSendSeconds
	}
	return time.Duration(n) * time.Second, nil
}

// sentBefore returns the message that already has this client ID, if there is
// one. It has its files, so a new draft would miss them.
func (h *Hub) sentBefore(ctx context.Context, clientID string) (string, error) {
	if clientID == "" {
		return "", nil
	}
	id, err := h.q.FindMessageByClientID(ctx, db.FindMessageByClientIDParams{OwnerID: h.ownerID, ClientID: &clientID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// SendMessage implements the API.
func (h *Hub) SendMessage(ctx context.Context, r *tuttiv1.SendMessageRequest) (*tuttiv1.SendMessageResponse, error) {
	if err := h.guard(ctx, r.PersonId); err != nil {
		return nil, err
	}
	if id, err := h.sentBefore(ctx, r.ClientId); err != nil || id != "" {
		return &tuttiv1.SendMessageResponse{MessageId: id}, err
	}
	o := outgoing{
		accountID: r.AccountId,
		body:      r.Body, topicID: r.TopicId, files: r.AttachmentIds, replyTo: r.ReplyTo, inChat: r.AlsoInChat,
	}
	if err := addDiscussion(&o, r); err != nil {
		return nil, err
	}
	if err := h.addPlace(&o, r.Place, r.LiveMinutes, r.SendAt != nil); err != nil {
		return nil, err
	}
	if err := h.addCard(ctx, &o, r.Card); err != nil {
		return nil, err
	}
	d, err := h.draftToPerson(ctx, r.PersonId, r.Network, o)
	if err != nil {
		return nil, err
	}
	if d.hold, err = h.holdTime(ctx, r.Network, r.PersonId); err != nil {
		return nil, err
	}
	id, err := h.send(ctx, d, r.ClientId, r.SendAt)
	return &tuttiv1.SendMessageResponse{MessageId: id}, err
}

// addDiscussion selects the discussion of an email to one person.
func addDiscussion(o *outgoing, r *tuttiv1.SendMessageRequest) error {
	if r.ThreadId == "" && !r.NewEmail {
		return nil
	}
	if !core.IsMail(r.Network) {
		return invalid("only an email has a subject and a discussion")
	}
	if o.thread = r.ThreadId; !r.NewEmail {
		return nil
	}
	if o.continues() != "" {
		return invalid("a new email answers no message")
	}
	o.newEmail, o.subject = true, strings.Join(strings.Fields(r.Subject), " ")
	if len(o.subject) > maxSubject {
		return invalid("the subject is too long")
	}
	return nil
}

// subjectWith returns the subject of a new email with these files. Without one
// of the user, it is the first words, or the name of the first file.
func (o outgoing) subjectWith(files []string) (string, error) {
	subject := cmp.Or(o.subject, core.FirstWords(o.body))
	if subject == "" && len(files) > 0 {
		subject = files[0]
	}
	if subject == "" {
		return "", invalid("write the subject of the email")
	}
	return subject, nil
}

// startsThread tells if a message starts a new conversation. In a team, the
// subject is only the name of the team.
func startsThread(s *tuttiv1.Settings, d db.GetDeliveryRow) bool {
	if d.ReplyToID != nil {
		return false
	}
	if d.TeamID != nil {
		return s.NewEmail
	}
	return d.ThreadID == nil && (s.NewEmail || d.Subject != "")
}

// SendTeamMessage implements the API.
func (h *Hub) SendTeamMessage(ctx context.Context, r *tuttiv1.SendTeamMessageRequest) (*tuttiv1.SendTeamMessageResponse, error) {
	if err := h.guard(ctx, r.TeamId); err != nil {
		return nil, err
	}
	if id, err := h.sentBefore(ctx, r.ClientId); err != nil || id != "" {
		return &tuttiv1.SendTeamMessageResponse{MessageId: id}, err
	}
	o := outgoing{
		body: r.Body, files: r.AttachmentIds, replyTo: r.ReplyTo, inChat: r.AlsoInChat, receivers: r.Receivers, onlyAddress: r.OnlyAddress, mentions: r.Mentions,
	}
	if err := h.addPlace(&o, r.Place, r.LiveMinutes, r.SendAt != nil); err != nil {
		return nil, err
	}
	if err := h.addCard(ctx, &o, r.Card); err != nil {
		return nil, err
	}
	d, err := h.draftToTeam(ctx, r.TeamId, o)
	if err != nil {
		return nil, err
	}
	if d.hold, err = h.holdTime(ctx, "", r.TeamId); err != nil {
		return nil, err
	}
	id, err := h.send(ctx, d, r.ClientId, r.SendAt)
	return &tuttiv1.SendTeamMessageResponse{MessageId: id}, err
}

// RetryDelivery implements the API.
func (h *Hub) RetryDelivery(ctx context.Context, r *tuttiv1.RetryDeliveryRequest) (*tuttiv1.RetryDeliveryResponse, error) {
	var messageID string
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		ctx := onTx(ctx, tx)
		failed, err := q.GetFailedDelivery(ctx, db.GetFailedDeliveryParams{OwnerID: h.ownerID, ID: r.DeliveryId})
		if err != nil {
			return found(err, "failed delivery")
		}
		if _, err := h.visibleMessage(ctx, failed.MessageID); err != nil {
			return err
		}
		row, err := q.RequeueDelivery(ctx, db.RequeueDeliveryParams{OwnerID: h.ownerID, ID: r.DeliveryId})
		if err != nil {
			return found(err, "failed delivery")
		}
		if err := q.DeleteSolvedActivity(ctx, db.DeleteSolvedActivityParams{OwnerID: h.ownerID, MessageID: failed.MessageID}); err != nil {
			return err
		}
		messageID = row.MessageID
		return h.enqueueSend(ctx, tx, r.DeliveryId, row.Network)
	})
	if err != nil {
		return nil, err
	}
	h.messageChanged(ctx, messageID)
	h.bus.activity()
	return &tuttiv1.RetryDeliveryResponse{}, nil
}

// ResendDelivery implements the API. It is the only way to send a message on a
// different network, and only the user can ask for it.
func (h *Hub) ResendDelivery(ctx context.Context, r *tuttiv1.ResendDeliveryRequest) (*tuttiv1.ResendDeliveryResponse, error) {
	var id string
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		ctx := onTx(ctx, tx)
		failed, err := q.GetFailedDelivery(ctx, db.GetFailedDeliveryParams{OwnerID: h.ownerID, ID: r.DeliveryId})
		if err != nil {
			return found(err, "failed delivery")
		}
		if failed.TeamID != nil {
			return precondition("a message of a team stays on the networks of the team")
		}
		old, err := h.visibleMessage(ctx, failed.MessageID)
		if err != nil {
			return err
		}
		o := outgoing{body: failed.Body, forwardedFrom: failed.ForwardedFrom, copied: failed.Copied, moved: old.Attachments, asLink: r.AsLink && len(old.Attachments) > 0}
		if err := h.addCard(ctx, &o, old.Card); err != nil {
			return err
		}
		if failed.TopicIsManual {
			o.topicID = value(failed.TopicID)
		}
		if old.Live != nil && old.Live.EndedAt != nil {
			return precondition("this live location ended: share it again")
		}
		if old.Live != nil && failed.PossiblyShown {
			return precondition("this network possibly shows your live location: stop it, then share it again")
		}
		if old.Place != nil {
			p := readPlace(old.Place)
			o.place = &p
		}
		if old.Live != nil {
			o.live = h.newLive(old.Live.EndsAt.AsTime())
		}
		d, err := h.draftToPerson(ctx, old.personID, r.Network, o)
		if err != nil {
			return err
		}
		if d.files, err = q.DetachFiles(ctx, db.DetachFilesParams{OwnerID: h.ownerID, MessageID: old.Id}); err != nil {
			return err
		}
		if err := dropMessage(ctx, q, old.Id); err != nil {
			return err
		}
		id, err = h.queue(ctx, tx, q, d, "", nil)
		return err
	})
	if err != nil {
		return nil, err
	}
	h.messageChanged(ctx, id)
	h.bus.activity()
	return &tuttiv1.ResendDeliveryResponse{MessageId: id}, nil
}

func dropMessage(ctx context.Context, q *db.Queries, id string) error {
	if err := q.DropDeliveries(ctx, id); err != nil {
		return err
	}
	return q.DropMessage(ctx, id)
}

// dropUnsent removes a message that nobody got. Its files are uploads again, so
// that the user can send them later.
func dropUnsent(ctx context.Context, q *db.Queries, ownerID, id string) error {
	if _, err := q.DetachFiles(ctx, db.DetachFilesParams{OwnerID: ownerID, MessageID: id}); err != nil {
		return err
	}
	return dropMessage(ctx, q, id)
}

// ForwardMessage implements the API.
func (h *Hub) ForwardMessage(ctx context.Context, r *tuttiv1.ForwardMessageRequest) (*tuttiv1.ForwardMessageResponse, error) {
	if len(r.Targets) == 0 || len(r.Targets) > 20 {
		return nil, invalid("select 1 to 20 chats")
	}
	if len(r.MoreMessageIds) > 49 {
		return nil, invalid("select 50 messages at most")
	}
	options, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return nil, err
	}
	sources := []located{}
	for _, id := range append([]string{r.MessageId}, r.MoreMessageIds...) {
		m, err := h.visibleMessage(ctx, id)
		if err != nil {
			return nil, err
		}
		if m.Deleted || m.Notice {
			return nil, precondition("this message has no text to forward")
		}
		if m.Live != nil {
			return nil, precondition("a live location stays in its chat")
		}
		if m.AuthorDeleted && !r.AuthorDeleted {
			return nil, precondition("the author deleted this message: confirm the forward")
		}
		if hidden[m.personID] || hidden[m.TeamId] {
			switch options.HiddenForward {
			case tuttiv1.HiddenForward_HIDDEN_FORWARD_NEVER:
				return nil, precondition("your options do not permit a forward from a hidden chat")
			case tuttiv1.HiddenForward_HIDDEN_FORWARD_UNSPECIFIED:
				if !r.FromHidden {
					return nil, precondition("this message is in a hidden chat: confirm the forward")
				}
			}
		}
		sources = append(sources, m)
	}
	var drafts []draft
	var clientIDs []string
	there := lookAt(ctx, r.SpaceId)
	for i, t := range r.Targets {
		if err := h.guard(there, t.PersonId, t.TeamId); err != nil {
			return nil, err
		}
		add := func(o outgoing, name string) (err error) {
			var d draft
			if t.TeamId != "" {
				d, err = h.draftToTeam(there, t.TeamId, o)
			} else {
				d, err = h.draftToPerson(there, t.PersonId, t.Network, o)
			}
			if err != nil {
				return err
			}
			if d.hold, err = h.holdTime(ctx, t.Network, t.PersonId+t.TeamId); err != nil {
				return err
			}
			id := ""
			if r.ClientId != "" {
				id = fmt.Sprintf("%s/%d%s", r.ClientId, i, name)
			}
			drafts, clientIDs = append(drafts, d), append(clientIDs, id)
			return nil
		}
		for n, source := range sources {
			if len(source.Attachments) > 0 && t.TeamId == "" && !h.capabilities(t.Network).Files && h.fileURL == "" {
				return nil, precondition("%s cannot send files", core.Label(t.Network))
			}
			files, err := h.copyFiles(ctx, source.Attachments)
			if err != nil {
				return nil, err
			}
			author, name := "", ""
			if r.SayAuthor {
				if author = source.SenderName; source.FromMe {
					author = h.name()
				}
			}
			if n > 0 {
				name = fmt.Sprintf("/%d", n)
			}
			o := outgoing{accountID: t.AccountId, body: source.Body, forwardedFrom: author, copied: true, files: files}
			if source.Place != nil {
				p := readPlace(source.Place)
				o.place = &p
			}
			if err := h.copyCard(ctx, &o, source.Card); err != nil {
				return nil, err
			}
			if err := add(o, name); err != nil {
				return nil, err
			}
		}
		if strings.TrimSpace(r.Comment) == "" {
			continue
		}
		if err := add(outgoing{accountID: t.AccountId, body: r.Comment}, "/comment"); err != nil {
			return nil, err
		}
	}
	if !r.ToOtherSpace {
		other, err := h.leavesSpace(ctx, sources, drafts)
		if err != nil || other != nil {
			return &tuttiv1.ForwardMessageResponse{OtherSpace: other}, err
		}
	}
	// All the messages leave, or none.
	ids := make([]string, len(drafts))
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) (err error) {
		for i, d := range drafts {
			if ids[i], err = h.queue(ctx, tx, q, d, clientIDs[i], nil); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		h.messageChanged(ctx, id)
	}
	return &tuttiv1.ForwardMessageResponse{}, nil
}

func sendQueue(network string) string { return "send_" + network }

type sendArgs struct {
	DeliveryID string `json:"delivery_id"`
}

func (sendArgs) Kind() string { return "send_delivery" }

type sendWorker struct {
	river.WorkerDefaults[sendArgs]
	hub *Hub
}

// sendTimeout is the time for one delivery. The queue gives a job one minute,
// which is too short for large files on a slow connection.
const sendTimeout = 10 * time.Minute

func (w *sendWorker) Timeout(*river.Job[sendArgs]) time.Duration { return sendTimeout }

// Work sends one delivery at most one time. Only the user can send it again.
func (w *sendWorker) Work(ctx context.Context, job *river.Job[sendArgs]) error {
	h, id := w.hub, job.Args.DeliveryID
	d, err := h.q.GetDelivery(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // The user stopped the message while it waited.
	}
	if err != nil {
		return err // Nothing left, so the queue can try again.
	}
	if d.Status == "queued" { // A second try of this job finds "sending", and the message possibly left.
		if h.mustWait(d) {
			return h.hold(ctx, d)
		}
		if d.WaitsSince != nil && tooLate(*d.WaitsSince) {
			return h.ask(ctx, d)
		}
	}
	claimed, err := h.q.ClaimDelivery(ctx, id)
	if err != nil {
		return err
	}
	if claimed == 0 {
		return w.unfinished(ctx, job.Attempt, d)
	}
	result := db.FinishDeliveryParams{ID: id, Status: "sent"}
	x, err := h.linkOf(d.AccountID, d.Network)
	if err == nil {
		err = h.links.refusal(x)
	}
	if err == nil {
		// The user can block the person while a message waits.
		err = checkBlocked(db.Identity{Network: d.Network, Blocked: d.Blocked})
	}
	if err == nil {
		var externalID string
		out := connector.Outgoing{Ref: id, ConversationID: d.ConversationExternalID, Body: d.Body, Timer: time.Duration(d.TimerSeconds) * time.Second}
		if err = placeToSend(&out, d); err == nil {
			err = h.addToOutgoing(ctx, &out, d, x.connector.Capabilities())
		}
		if err == nil {
			externalID, err = x.connector.Send(ctx, out)
			result.ExternalID = optional(externalID)
			// The time ended before the network told the result.
			result.Unsure = err != nil && ctx.Err() != nil
		}
	}
	store := context.WithoutCancel(ctx) // Record the result during a shutdown too.
	if err != nil {
		if stays, problem := h.staysQueued(store, d, err); stays || problem != nil {
			return problem
		}
		result.Status, result.Error, result.ExternalID = "failed", reason(err), nil
	}
	if result.Unsure {
		result.Error = "The send did not end in time. The message is possibly sent."
	}
	if err := h.q.FinishDelivery(store, result); err != nil {
		return err
	}
	h.messageChanged(store, d.MessageID)
	if result.Status == "failed" {
		h.noteFailed(store, d.MessageID)
	} else if d.LiveEndsAt != nil {
		h.stopLate(store, d.MessageID)
	}
	return nil
}

// reason is the text of an error for the user, without the code of the API.
func reason(err error) string {
	var e *connect.Error
	if errors.As(err, &e) {
		return core.PlainReason(strings.Replace(err.Error(), e.Error(), e.Message(), 1))
	}
	return core.PlainReason(err.Error())
}

// unfinished ends a delivery when the job runs again after an error. The first
// attempt possibly sent the message, but could not store the result.
func (w *sendWorker) unfinished(ctx context.Context, attempt int, d db.GetDeliveryRow) error {
	if attempt < 2 {
		return nil
	}
	n, err := w.hub.q.FailUnfinishedDelivery(ctx, db.FailUnfinishedDeliveryParams{
		ID: d.ID, Error: "Tutti could not store the result of the send. The message is possibly sent.",
	})
	if err != nil || n == 0 {
		return err
	}
	w.hub.messageChanged(ctx, d.MessageID)
	w.hub.noteFailed(ctx, d.MessageID)
	return nil
}

// addToOutgoing adds the mentions, the files, and the question of a message.
func (h *Hub) addToOutgoing(ctx context.Context, out *connector.Outgoing, d db.GetDeliveryRow, caps connector.Capabilities) error {
	if err := h.addMentions(ctx, out, d, caps); err != nil {
		return err
	}
	s, err := h.options(ctx)
	if err != nil {
		return err
	}
	out.NewThread = startsThread(s, d)
	cardToSend(out, d, caps)
	if err := h.addFiles(ctx, out, d, caps, s.KeepPhotoPlace); err != nil {
		return err
	}
	if core.IsMail(d.Network) {
		if err := h.addMail(ctx, out, d); err != nil {
			return err
		}
	}
	if d.ReplyToID == nil || !caps.Replies {
		return nil
	}
	places, err := h.q.ListExternalIDs(ctx, db.ListExternalIDsParams{OwnerID: h.ownerID, ID: *d.ReplyToID})
	for _, p := range places {
		if p.ConversationID == d.ConversationID || (core.IsMail(d.Network) && p.AccountID == d.AccountID) {
			out.ReplyTo = value(p.ExternalID)
		}
	}
	return err
}

// addFiles adds the files that do not leave as a link.
func (h *Hub) addFiles(ctx context.Context, out *connector.Outgoing, d db.GetDeliveryRow, caps connector.Capabilities, keepPlace bool) error {
	files, err := h.q.ListAttachments(ctx, db.ListAttachmentsParams{OwnerID: h.ownerID, MessageIds: []string{d.MessageID}})
	if err != nil {
		return err
	}
	if files, err = h.leaveAsLinks(ctx, d, files); err != nil || !caps.Files {
		return err
	}
	for _, f := range files {
		data, err := h.fileData(ctx, f.ID)
		if err != nil {
			return fmt.Errorf("the file %s: %w", f.Name, err)
		}
		if !keepPlace {
			data = core.WithoutPlace(data)
		}
		file := connector.File{
			Name: f.Name, MediaType: f.MediaType, Voice: f.Voice, GIF: f.Gif || f.MediaType == gifType,
			Duration: time.Duration(f.DurationMs) * time.Millisecond, Data: data,
		}
		if file.GIF {
			h.convertGIF(ctx, &file, caps.GIFType)
		}
		if f.Voice && caps.VoiceType != "" {
			if !voice.Is(file.MediaType, caps.VoiceType) {
				if file.Name, file.Data, err = h.convertVoice(ctx, d.Network, file.Name, data, caps.VoiceType); err != nil {
					return err
				}
			}
			file.MediaType = caps.VoiceType // With its options, which the database does not keep.
		}
		file.Size = int64(len(file.Data))
		out.Files = append(out.Files, file)
	}
	return nil
}

const gifType = "image/gif"

// convertGIF gives a GIF the format of a network. When that fails, it leaves as
// a usual file, which each phone can open.
func (h *Hub) convertGIF(ctx context.Context, f *connector.File, mediaType string) {
	if mediaType == "" || voice.Is(f.MediaType, mediaType) {
		return
	}
	name, data, err := h.voice.Convert(ctx, f.Name, f.Data, mediaType)
	if err != nil {
		slog.Warn("a GIF leaves as a file", "problem", err)
		return
	}
	f.Name, f.Data, f.MediaType = name, data, mediaType
}

// convertVoice gives a recording the format of a network. After an error, the
// message must not leave: the other person could not play it.
func (h *Hub) convertVoice(ctx context.Context, network, name string, data []byte, mediaType string) (string, []byte, error) {
	name, data, err := h.voice.Convert(ctx, name, data, mediaType)
	if err == nil {
		return name, data, nil
	}
	slog.Warn("a voice message stays here", "network", network, "problem", err)
	if !errors.Is(err, voice.ErrMissing) {
		err = errors.New("the program ffmpeg refused the recording")
	}
	return "", nil, fmt.Errorf("Tutti cannot change this voice message to the format of %s: %w", core.Label(network), err) //nolint:staticcheck // The user reads it.
}

// releaseArgs holds the planned time. If the time in the database is different,
// the user changed it and this job is stale.
type releaseArgs struct {
	MessageID string    `json:"message_id"`
	At        time.Time `json:"at"`
}

func (releaseArgs) Kind() string { return "release_scheduled" }

func (h *Hub) scheduleRelease(ctx context.Context, tx pgx.Tx, messageID string, at time.Time) error {
	return h.insert(ctx, tx, releaseArgs{MessageID: messageID, At: at}, river.InsertOpts{ScheduledAt: at})
}

type releaseWorker struct {
	river.WorkerDefaults[releaseArgs]
	hub *Hub
}

// Work moves a scheduled message to the send queues.
func (w *releaseWorker) Work(ctx context.Context, job *river.Job[releaseArgs]) error {
	if wait := time.Until(job.Args.At); wait > 0 {
		return river.JobSnooze(wait)
	}
	return w.hub.releaseDue(ctx, job.Args.MessageID, job.Args.At)
}

// releaseDue sends a message, if its time did not change. The second call for
// the same message has no effect.
func (h *Hub) releaseDue(ctx context.Context, id string, at time.Time) error {
	released, problem := false, ""
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		m, err := q.LockScheduled(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !m.ScheduledAt.Equal(at)) {
			return nil
		}
		if err != nil {
			return err
		}
		if problem, err = h.staysHere(ctx, q, m); err != nil {
			return err
		}
		released = true
		return h.release(ctx, tx, q, m, problem)
	})
	if err != nil || !released {
		return err
	}
	h.messageChanged(ctx, id)
	if problem != "" {
		h.noteFailed(ctx, id)
	}
	return nil
}

// staysHere tells why a message does not leave at its time. The user then
// decides. It is empty for a message that can leave.
func (h *Hub) staysHere(ctx context.Context, q *db.Queries, m db.Message) (string, error) {
	if tooLate(*m.ScheduledAt) {
		return "Not sent: Tutti was off at the scheduled time.", nil
	}
	if m.PlannedAt == nil {
		return "", nil // The undo time of a message that the user sent.
	}
	target, err := q.GetMessageTarget(ctx, db.GetMessageTargetParams{OwnerID: h.ownerID, ID: m.ID})
	if err != nil {
		return "", err
	}
	wrote, err := q.WroteSince(ctx, db.WroteSinceParams{OwnerID: h.ownerID, ChatID: cmp.Or(value(target.TeamID), target.PersonID), Since: *m.PlannedAt})
	if err != nil || !wrote {
		return "", err
	}
	return "You wrote in this chat after you planned this message.", nil
}

// release gives a message that waited to the send queues, or marks it as
// failed when there is a problem.
func (h *Hub) release(ctx context.Context, tx pgx.Tx, q *db.Queries, m db.Message, problem string) error {
	if err := q.ReleaseScheduled(ctx, db.ReleaseScheduledParams{ID: m.ID, SentAt: time.Now()}); err != nil {
		return err
	}
	if problem != "" {
		return q.FailMessageDeliveries(ctx, db.FailMessageDeliveriesParams{MessageID: m.ID, Error: problem, WaitsSince: *m.ScheduledAt})
	}
	return h.leave(ctx, tx, q, m.ID)
}

// changeScheduled runs fn on a message that still waits.
func (h *Hub) changeScheduled(ctx context.Context, id string, fn func(tx pgx.Tx, q *db.Queries, m db.Message) error) error {
	target, err := h.visibleMessage(ctx, id)
	if err != nil {
		return err
	}
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		m, err := q.LockScheduled(ctx, id)
		if err != nil {
			return found(err, "scheduled message")
		}
		return fn(tx, q, m)
	})
	if err == nil {
		h.bus.chat(target.personID, target.TeamId)
	}
	return err
}

// UpdateScheduled implements the API.
func (h *Hub) UpdateScheduled(ctx context.Context, r *tuttiv1.UpdateScheduledRequest) (*tuttiv1.UpdateScheduledResponse, error) {
	err := h.changeScheduled(ctx, r.MessageId, func(tx pgx.Tx, q *db.Queries, m db.Message) error {
		ctx := onTx(ctx, tx)
		at := *m.ScheduledAt
		if r.SendAt != nil {
			var err error
			if at, err = checkSendAt(r.SendAt); err != nil {
				return err
			}
		}
		if r.Body != "" {
			if err := checkBody(r.Body); err != nil {
				return err
			}
			m.Body, m.Mentions = r.Body, moveMentions(m.Body, r.Body, m.Mentions)
			if err := h.rewriteDeliveries(ctx, q, m); err != nil {
				return err
			}
		}
		var planned *time.Time
		if !m.Held && !r.SendNow {
			planned = new(time.Now())
		}
		if err := q.UpdateScheduled(ctx, db.UpdateScheduledParams{ID: m.ID, Body: m.Body, Mentions: m.Mentions, PlannedAt: planned, SendAt: at}); err != nil {
			return err
		}
		if r.SendNow {
			return h.release(ctx, tx, q, m, "")
		}
		if at.Equal(*m.ScheduledAt) {
			return nil
		}
		return h.scheduleRelease(ctx, tx, m.ID, at)
	})
	return &tuttiv1.UpdateScheduledResponse{}, err
}

func (h *Hub) rewriteDeliveries(ctx context.Context, q *db.Queries, m db.Message) error {
	if m.Place != nil {
		return invalid("a place has no text")
	}
	if m.Card != nil {
		return invalid("a poll and an event have no text")
	}
	deliveries, err := q.ListQueuedDeliveries(ctx, m.ID)
	if err != nil {
		return err
	}
	e, err := h.envelopeOf(ctx, q, m)
	if err != nil {
		return err
	}
	for _, d := range deliveries {
		caps := h.capabilities(d.Network)
		body := e.wire(d.Network, caps, d.IsGroup, m.Body)
		if err := checkFiles(d.Network, caps, e, m.Body, body); err != nil {
			return err
		}
		if err := q.SetDeliveryBody(ctx, db.SetDeliveryBodyParams{ID: d.ID, Body: body}); err != nil {
			return err
		}
	}
	return nil
}

// envelopeOf returns the envelope of a message that is stored already.
func (h *Hub) envelopeOf(ctx context.Context, q *db.Queries, m db.Message) (envelope, error) {
	var e envelope
	if m.TeamID != nil {
		team, err := q.GetTeam(ctx, db.GetTeamParams{OwnerID: h.ownerID, ID: *m.TeamID})
		if err != nil {
			return e, err
		}
		e.tag = team.Tag
	}
	if e.forwardedFrom = m.ForwardedFrom; e.forwardedFrom == "" && !m.Copied {
		s, err := h.options(ctx)
		if err != nil {
			return e, err
		}
		e.rules = s.NetworkRules
	}
	loaded, err := h.loadMessages(ctx, []string{m.ID})
	if err != nil {
		return e, err
	}
	e.question = loaded[0].ReplyTo.GetBody()
	files, err := q.ListAttachments(ctx, db.ListAttachmentsParams{OwnerID: h.ownerID, MessageIds: []string{m.ID}})
	for _, f := range files {
		e.files = append(e.files, f.Name)
		if f.Secret != "" {
			e.links = append(e.links, h.fileURL+f.Secret)
		}
	}
	e.voice = len(files) == 1 && files[0].Voice
	e.asLink = len(e.links) > 0 && m.TeamID == nil // A network of a team can carry the file.
	return e, err
}

// CancelScheduled implements the API.
func (h *Hub) CancelScheduled(ctx context.Context, r *tuttiv1.CancelScheduledRequest) (*tuttiv1.CancelScheduledResponse, error) {
	err := h.changeScheduled(ctx, r.MessageId, func(_ pgx.Tx, q *db.Queries, m db.Message) error {
		return dropUnsent(ctx, q, h.ownerID, m.ID)
	})
	return &tuttiv1.CancelScheduledResponse{}, err
}
