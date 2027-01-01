package hub

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// news is a possible notification.
type news struct {
	kind                      core.NewsKind
	network, personID, teamID string
	title, body               string
	// writerID is the person who wrote a message, also in a team.
	writerID string
	// messageID is set for a message that a summary can hold.
	messageID string
	// sentAt is the time of this message. It is zero for the other news.
	sentAt time.Time
	// accounts have the news, so that a closed space stays silent.
	accounts []string
	// named is true for a message that names or answers the user.
	named bool
}

func newNews(kind core.NewsKind, network, personID, teamID, title, body string) *news {
	return &news{kind: kind, network: network, personID: personID, teamID: teamID, title: title, body: body}
}

// isFromPerson tells that the title is the name of a person or a team. It is
// false for an event, such as "Not sent".
func (n news) isFromPerson() bool {
	switch n.kind {
	case core.NewsPerson, core.NewsTeam, core.NewsMention, core.NewsReaction, core.NewsCall:
		return true
	default:
		return false
	}
}

// notify tells the clients to show a notification, when the options of the user
// permit it. A problem here never stops a message.
func (h *Hub) notify(ctx context.Context, n news) {
	if err := h.tryNotify(ctx, n); err != nil && ctx.Err() == nil {
		slog.Error("notification", "error", err)
	}
}

func (h *Hub) tryNotify(ctx context.Context, n news) error {
	s, err := h.options(ctx)
	if err != nil {
		return err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return err
	}
	chatID := n.teamID
	if chatID == "" {
		chatID = n.personID
	}
	options, err := readChatOptions(flags[chatID])
	if err != nil {
		return err
	}
	tells, otherSpace, err := h.spaceTells(ctx, n, options.AlwaysNotify)
	if err != nil || tells == tellsNothing {
		return err
	}
	writer, err := readChatOptions(flags[n.writerID])
	if err != nil {
		return err
	}
	info, _ := core.FindNetwork(n.network)
	in := core.News{
		Kind: n.kind, Network: n.network, Body: n.body, Work: info.Work, Muted: mutedNow(flags[chatID], options), Named: n.named, Always: options.AlwaysNotify,
		VIP: writer.Vip, QuietVIP: s.Notifications.GetNoVipInQuiet(),
		Ways: map[core.NewsKind]core.Way{},
	}
	if x := s.Notifications; x != nil {
		for kind, w := range x.Ways {
			start := core.DefaultWay(core.NewsKind(kind))
			way := core.Way{Banner: w.Banner, Sound: w.Sound, Phone: start.Phone, Watch: start.Watch}
			if w.Phone != nil {
				way.Phone = *w.Phone
			}
			if w.Watch != nil {
				way.Watch = *w.Watch
			}
			in.Ways[core.NewsKind(kind)] = way
		}
		if x.PausedUntil != nil {
			in.PausedUntil = x.PausedUntil.AsTime()
		}
		in.WorkWeekend = x.QuietWorkWeekend
		for _, r := range x.WordRules {
			rule := core.WordRule{Words: r.Words, Networks: r.Networks}
			if r.Until != nil {
				rule.Until = r.Until.AsTime()
			}
			in.Words = append(in.Words, rule)
		}
	}
	quiet := s.Notifications.GetQuiet()
	if rule := s.NetworkRules[n.network]; rule.GetQuiet() != nil {
		quiet = rule.Quiet
	}
	in.Quiet = core.Quiet{Start: int(quiet.GetStartMinute()), End: int(quiet.GetEndMinute())}
	if s.Notifications.GetQuietWhenBusy() {
		in.Busy = h.busyNow(ctx, location(s))
	}
	if in.QuietSection, err = h.inQuietSection(ctx, s, n, flags); err != nil {
		return err
	}
	now := time.Now().In(location(s))
	if in.OutOfHours, err = h.outOfHours(ctx, n, now); err != nil {
		return err
	}
	way := core.Notify(in, now)
	if !way.Banner && !way.Phone && n.messageID != "" {
		if err := h.holdForSummary(ctx, s, n.messageID, now); err != nil {
			return err
		}
	}
	if !way.Banner && !way.Sound && !way.Phone {
		return nil
	}
	e := &tuttiv1.SubscribeResponse{
		Kind: tuttiv1.ChangeKind_CHANGE_KIND_NOTIFICATION, PersonId: n.personID, TeamId: n.teamID,
		Notification: &tuttiv1.Notification{Title: n.title, Body: n.body, Banner: way.Banner, Sound: way.Sound, Phone: way.Phone, Watch: way.Watch, Network: n.network, At: timestamppb.New(core.NotifiedAt(now, n.sentAt)), SpaceId: otherSpace},
	}
	if s.Notifications.GetHideText() {
		e.Notification.Body = "New message"
	}
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return err
	}
	if tells == tellsNotSent {
		e.PersonId, e.TeamId, e.Notification.Body = "", "", "A message in another space was not sent"
	} else if tells == tellsNoName || hidden[n.personID] || hidden[n.teamID] {
		if s.HiddenSilent {
			return nil
		}
		e.PersonId, e.TeamId, e.Notification.Body, e.Notification.Network, e.Notification.SpaceId = "", "", "New message", "", nil
		if tells == tellsNoName || !s.HiddenNameOnly || !n.isFromPerson() {
			e.Notification.Title = "Tutti"
		}
	}
	return h.tell(ctx, s, e, n.messageID)
}

// location returns the time zone of the user.
func location(s *tuttiv1.Settings) *time.Location {
	if loc, err := time.LoadLocation(s.TimeZone); err == nil && s.TimeZone != "" {
		return loc
	}
	return time.Local
}

// noteMessage adds a new message to the activity, and starts the workflows and
// the assistant. mentioned tells that the network says so. A message that the
// owner read in another app is only in the list. It returns the notification to
// show after the commit, and noted when the activity has a new line.
func (h *Hub) noteMessage(ctx context.Context, tx pgx.Tx, q *db.Queries, msg db.CreateMessageParams, network, accountID, personID, sender string, team *db.Team, text string, mentioned bool) (*news, bool, error) {
	noted := false
	named := false
	kind, n := "message", newNews(core.NewsPerson, network, personID, "", sender, text)
	if team != nil {
		kind, n = "", newNews(core.NewsTeam, network, "", team.ID, team.Name, sender+": "+text)
		if named = core.Mentions(msg.Body, h.name()); named || mentioned {
			kind, n.kind, n.named = "mention", core.NewsMention, true
		}
	}
	if msg.ThreadID != nil && !named {
		stored, err := q.GetSettings(ctx, h.ownerID)
		if err != nil {
			return nil, false, err
		}
		s, err := readOptions(stored)
		if err != nil {
			return nil, false, err
		}
		thread, err := q.GetThreadFollow(ctx, db.GetThreadFollowParams{OwnerID: h.ownerID, ID: *msg.ThreadID})
		if err != nil {
			return nil, false, err
		}
		shown := h.capabilities(network).Threads || !s.QuotesInChat
		if shown && follows(s.FollowThreads, thread, team != nil) {
			kind = "thread"
			if team != nil {
				n.kind = core.NewsMention // An answer to you is as important as your name.
			}
		}
	}
	if kind != "" {
		err := q.CreateActivity(ctx, db.CreateActivityParams{
			ID: newID(), OwnerID: h.ownerID, Kind: kind, IdentityID: msg.SenderIdentityID, MessageID: &msg.ID, CreatedAt: msg.SentAt, IsRead: !msg.Unread,
		})
		if err != nil {
			return nil, false, err
		}
		noted = true
	}
	if !msg.Unread || time.Since(msg.SentAt) >= maxLateness {
		return nil, noted, nil // Old mail after the first connection tells nothing new.
	}
	if err := h.startTriggers(ctx, tx, q, msg, network, accountID, personID); err != nil {
		return nil, false, err
	}
	n.messageID, n.sentAt = msg.ID, msg.SentAt
	return n, noted, nil
}

// noteFailed adds a message that did not leave to the activity.
func (h *Hub) noteFailed(ctx context.Context, messageID string) {
	err := func() error {
		m, err := h.message(ctx, messageID)
		if err != nil {
			return err
		}
		err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
			// A relay can fail on many networks. One line is sufficient.
			if err := q.DeleteFailedActivity(ctx, db.DeleteFailedActivityParams{OwnerID: h.ownerID, MessageID: messageID}); err != nil {
				return err
			}
			if err := q.CreateActivity(ctx, db.CreateActivityParams{
				ID: newID(), OwnerID: h.ownerID, Kind: "failed", MessageID: &messageID, CreatedAt: time.Now(),
			}); err != nil {
				return err
			}
			return h.tellWebhooks(ctx, tx, webhookEvent{
				Event: "message.not_sent", Network: m.Network, MessageID: messageID, PersonID: m.personID, TeamID: m.TeamId,
			}, m.AccountId)
		})
		if err != nil {
			return err
		}
		h.bus.activity()
		n := newNews(core.NewsFailed, m.Network, m.personID, m.TeamId, "Not sent", m.Body)
		n.accounts = []string{m.AccountId}
		return h.tryNotify(ctx, *n)
	}()
	if err != nil {
		slog.Error("note a failed message", "error", err)
	}
}

// noteMissedCall adds a call to the activity when it ended before an answer.
func (h *Hub) noteMissedCall(ctx context.Context, id string) error {
	call, err := h.q.GetCall(ctx, db.GetCallParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return err
	}
	if call.EndedByMe || !call.Incoming || call.ConnectedAt != nil || call.State != string(core.Ended) {
		return nil
	}
	err = h.q.CreateActivity(ctx, db.CreateActivityParams{
		ID: newID(), OwnerID: h.ownerID, Kind: "call", IdentityID: &call.IdentityID, CallID: &id, CreatedAt: time.Now(),
	})
	if err != nil {
		return err
	}
	h.bus.activity()
	n := newNews(core.NewsCall, call.Network, call.PersonID, "", call.PersonName, "Missed call")
	n.accounts = []string{value(call.AccountID)}
	h.notify(ctx, *n)
	return nil
}

var activityKinds = map[string]tuttiv1.ActivityKind{
	"message": tuttiv1.ActivityKind_ACTIVITY_KIND_MESSAGE, "mention": tuttiv1.ActivityKind_ACTIVITY_KIND_MENTION,
	"thread": tuttiv1.ActivityKind_ACTIVITY_KIND_THREAD, "reaction": tuttiv1.ActivityKind_ACTIVITY_KIND_REACTION,
	"failed": tuttiv1.ActivityKind_ACTIVITY_KIND_FAILED, "call": tuttiv1.ActivityKind_ACTIVITY_KIND_CALL,
	"reminder": tuttiv1.ActivityKind_ACTIVITY_KIND_REMINDER,
}

// ListActivity implements the API.
func (h *Hub) ListActivity(ctx context.Context, r *tuttiv1.ListActivityRequest) (*tuttiv1.ListActivityResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListActivityResponse, error) { return h.listActivity(ctx, r) })
}

func (h *Hub) listActivity(ctx context.Context, r *tuttiv1.ListActivityRequest) (*tuttiv1.ListActivityResponse, error) {
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, err
	}
	hidden := unseen.list()
	kinds := []string{}
	for name, k := range activityKinds {
		if slices.Contains(r.Kinds, k) {
			kinds = append(kinds, name)
		}
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	without := []string{}
	for name, k := range activityKinds {
		if slices.Contains(s.ActivityHidden, k) {
			without = append(without, name)
		}
	}
	rows, err := h.q.ListActivity(ctx, db.ListActivityParams{OwnerID: h.ownerID, Kinds: kinds, OnlyUnread: r.OnlyUnread, Hidden: hidden, Networks: list(r.Networks), Without: without, Words: strings.TrimSpace(r.Text), Closed: unseen.closed})
	if err != nil {
		return nil, err
	}
	teams, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListActivityResponse{}
	for _, a := range rows {
		item := &tuttiv1.Activity{
			Id: a.ID, Kind: activityKinds[a.Kind], Name: a.Name, Body: a.Body, Emoji: a.Emoji, Network: a.Network,
			Unread: a.Unread, At: timestamppb.New(a.CreatedAt), Title: a.Title, ThreadId: a.ThreadID, SenderId: a.SenderID,
			RangSeconds: a.RangSeconds, Subject: a.Subject,
		}
		if a.TeamID != nil {
			item.Chat = &tuttiv1.Activity_TeamId{TeamId: *a.TeamID}
			item.Title = teams.title([]string{*a.TeamID})
		} else {
			item.Chat = &tuttiv1.Activity_PersonId{PersonId: a.PersonID}
		}
		res.Items = append(res.Items, item)
	}
	count, err := h.q.CountUnreadActivity(ctx, db.CountUnreadActivityParams{OwnerID: h.ownerID, Hidden: hidden, Without: without, Closed: unseen.closed})
	if err != nil {
		return nil, err
	}
	res.Unread, res.Dot = count.Unread, count.Unseen
	switch {
	case s.ActivityDotByAnswer:
		res.Dot, err = h.q.CountUnansweredActivity(ctx, db.CountUnansweredActivityParams{OwnerID: h.ownerID, Hidden: hidden, Without: without, Closed: unseen.closed})
		if err != nil {
			return nil, err
		}
	case s.ActivityDotByLine:
		res.Dot = count.Unread
	}
	if res.UnreadCalls, err = h.q.CountMissedCalls(ctx, db.CountMissedCallsParams{OwnerID: h.ownerID, Hidden: hidden, Closed: unseen.closed}); err != nil {
		return nil, err
	}
	res.UnreadThreads, err = h.q.CountUnreadThreads(ctx, db.CountUnreadThreadsParams{OwnerID: h.ownerID, Quotes: s.QuotesInChat, Hidden: hidden, Closed: unseen.closed})
	return res, err
}

// MarkActivityRead implements the API.
func (h *Hub) MarkActivityRead(ctx context.Context, r *tuttiv1.MarkActivityReadRequest) (*tuttiv1.MarkActivityReadResponse, error) {
	if r.Unread && len(r.Ids) == 0 {
		return nil, invalid("select the lines that are new again")
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	if r.OnlyDot {
		err := h.q.MarkActivitySeen(ctx, db.MarkActivitySeenParams{OwnerID: h.ownerID, Closed: closed.accounts, ClosedTeams: list(closed.teams)})
		h.bus.activity()
		return &tuttiv1.MarkActivityReadResponse{}, err
	}
	err = h.q.MarkActivityRead(ctx, db.MarkActivityReadParams{
		OwnerID: h.ownerID, Ids: list(r.Ids), Unread: r.Unread, Closed: closed.accounts, ClosedTeams: list(closed.teams),
	})
	h.bus.activity()
	return &tuttiv1.MarkActivityReadResponse{}, err
}

// MarkRead implements the API.
func (h *Hub) MarkRead(ctx context.Context, r *tuttiv1.MarkReadRequest) (*tuttiv1.MarkReadResponse, error) {
	last, err := h.visibleMessage(ctx, r.LastMessageId)
	if err != nil {
		return nil, err
	}
	var ids []string
	var personID, teamID string
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		ctx := onTx(ctx, tx)
		if r.GetThreadId() != "" {
			if last.ThreadId != r.GetThreadId() && last.Id != r.GetThreadId() {
				return invalid("the last message is not in this thread")
			}
			personID, teamID = last.personID, last.TeamId
			ids, err = q.MarkThreadRead(ctx, db.MarkThreadReadParams{OwnerID: h.ownerID, ThreadID: r.GetThreadId(), LastMessageID: r.LastMessageId})
		} else {
			chat, err := h.chatIDs(ctx, r.GetPersonId(), r.GetTeamId())
			if err != nil {
				return err
			}
			personID, teamID = r.GetPersonId(), r.GetTeamId()
			teams := []string{}
			if teamID != "" {
				teams = chat
			}
			s, err := h.options(ctx)
			if err != nil {
				return err
			}
			closed, err := h.closed(ctx)
			if err != nil {
				return err
			}
			ids, err = q.MarkChatRead(ctx, db.MarkChatReadParams{
				OwnerID: h.ownerID, TeamIds: teams, PersonIds: []string{personID}, Replies: s.RepliesInChat, Quotes: s.QuotesInChat, Until: last.SentAt.AsTime(), Closed: closed.accounts,
			})
			if err != nil {
				return err
			}
			if err := q.MarkChatActivityRead(ctx, db.MarkChatActivityReadParams{OwnerID: h.ownerID, TeamIds: teams, PersonIds: []string{personID}, Closed: closed.accounts}); err != nil {
				return err
			}
		}
		if err != nil || len(ids) == 0 {
			return err
		}
		return q.MarkMessageActivityRead(ctx, db.MarkMessageActivityReadParams{OwnerID: h.ownerID, MessageIds: ids})
	})
	if err == nil && len(ids) > 0 {
		h.bus.chat(personID, teamID)
		h.bus.activity()
		h.ownerRead(ctx, ids)
	}
	return &tuttiv1.MarkReadResponse{}, err
}

// ownerRead tells the phones, the timers, and the networks that the owner read
// these messages.
func (h *Hub) ownerRead(ctx context.Context, ids []string) {
	h.lines.read(ids)
	h.timersChanged()
	h.sendReceipts(ctx, ids)
}

// MarkChatsRead implements the API.
func (h *Hub) MarkChatsRead(ctx context.Context, r *tuttiv1.MarkChatsReadRequest) (*tuttiv1.MarkChatsReadResponse, error) {
	if r.Until == nil {
		return nil, invalid("the time of the newest message is missing")
	}
	persons := list(r.PersonIds)
	teams, err := snapshot(ctx, h, func(ctx context.Context) ([]string, error) { return h.teamsOf(ctx, persons, r.TeamIds) })
	if err != nil {
		return nil, err
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) (err error) {
		ids, err = q.MarkChatRead(ctx, db.MarkChatReadParams{
			OwnerID: h.ownerID, TeamIds: teams, PersonIds: persons, Replies: true, Until: r.Until.AsTime(), Closed: closed.accounts,
		})
		if err != nil {
			return err
		}
		if err := q.MarkChatActivityRead(ctx, db.MarkChatActivityReadParams{OwnerID: h.ownerID, TeamIds: teams, PersonIds: persons, Closed: closed.accounts}); err != nil {
			return err
		}
		return q.MarkMessageActivityRead(ctx, db.MarkMessageActivityReadParams{OwnerID: h.ownerID, MessageIds: list(ids)})
	})
	if err != nil {
		return nil, err
	}
	for _, id := range persons {
		h.bus.chat(id, "")
	}
	for _, id := range r.TeamIds {
		h.bus.chat("", id)
	}
	h.bus.activity()
	h.ownerRead(ctx, ids)
	return &tuttiv1.MarkChatsReadResponse{}, nil
}

// teamsOf returns the teams that the chats of teamIDs show together. It refuses
// the complete list when one of the chats is hidden or unknown.
func (h *Hub) teamsOf(ctx context.Context, personIDs, teamIDs []string) ([]string, error) {
	for _, id := range personIDs {
		if _, err := h.chatIDs(ctx, id, ""); err != nil {
			return nil, err
		}
	}
	teams := []string{}
	for _, id := range teamIDs {
		chat, err := h.chatIDs(ctx, "", id)
		if err != nil {
			return nil, err
		}
		teams = append(teams, chat...)
	}
	return teams, nil
}

// MarkUnread implements the API.
func (h *Hub) MarkUnread(ctx context.Context, r *tuttiv1.MarkUnreadRequest) (*tuttiv1.MarkUnreadResponse, error) {
	m, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	if m.FromMe || m.Deleted || m.Notice {
		return nil, precondition("only a message of another person can be unread")
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	teams := []string{}
	if m.TeamId != "" {
		if teams, err = h.chatIDs(ctx, "", m.TeamId); err != nil {
			return nil, err
		}
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	n, err := h.q.MarkUnread(ctx, db.MarkUnreadParams{
		OwnerID: h.ownerID, ID: r.MessageId, Replies: s.RepliesInChat, Quotes: s.QuotesInChat, TeamIds: teams, PersonID: m.personID, Closed: closed.accounts,
	})
	if n > 0 {
		h.bus.chat(m.personID, m.TeamId)
	}
	return &tuttiv1.MarkUnreadResponse{}, err
}

// PinMessage implements the API.
func (h *Hub) PinMessage(ctx context.Context, r *tuttiv1.PinMessageRequest) (*tuttiv1.PinMessageResponse, error) {
	m, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	if r.Pinned && (m.Deleted || m.Notice || m.ScheduledAt != nil) {
		return nil, precondition("this message cannot have a pin")
	}
	err = h.q.PinMessage(ctx, db.PinMessageParams{OwnerID: h.ownerID, ID: r.MessageId, Pinned: r.Pinned, At: time.Now()})
	if err == nil {
		h.bus.chat(m.personID, m.TeamId)
	}
	return &tuttiv1.PinMessageResponse{}, err
}

// pinned returns the pinned messages of a person, or of the teams of one chat.
func (h *Hub) pinned(ctx context.Context, personID string, teams []string) ([]*tuttiv1.Message, error) {
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := h.q.ListPinnedMessages(ctx, db.ListPinnedMessagesParams{OwnerID: h.ownerID, PersonID: personID, TeamIds: list(teams), Closed: closed.accounts})
	if err != nil {
		return nil, err
	}
	return h.loadMessages(ctx, ids)
}

// storeReaction returns false when nothing changed. A nil person is the owner.
func (h *Hub) storeReaction(ctx context.Context, q *db.Queries, network, messageID string, from *db.Identity, emoji string, removed bool) (bool, error) {
	var identityID *string
	if from != nil {
		identityID = &from.ID
	}
	one := h.capabilities(network).OneReaction
	lines := db.DeleteReactionActivityParams{OwnerID: h.ownerID, MessageID: messageID, Emoji: emoji}
	if from != nil {
		lines.IdentityID = from.ID
	}
	if removed {
		// WhatsApp does not tell which reaction a person removed.
		every := emoji == "" || one
		n, err := q.RemoveReaction(ctx, db.RemoveReactionParams{OwnerID: h.ownerID, MessageID: messageID, IdentityID: identityID, Emoji: emoji, Every: every})
		if err == nil && n > 0 && from != nil {
			lines.Every = every
			err = q.DeleteReactionActivity(ctx, lines)
		}
		if err == nil && n == 0 && from != nil {
			err = q.RemoveUnnamedReaction(ctx, db.RemoveUnnamedReactionParams{OwnerID: h.ownerID, MessageID: messageID, Emoji: emoji})
		}
		return n > 0, err
	}
	if one {
		err := q.RemoveOtherReactions(ctx, db.RemoveOtherReactionsParams{OwnerID: h.ownerID, MessageID: messageID, IdentityID: identityID, Emoji: emoji})
		if err == nil && from != nil {
			lines.Other = true
			err = q.DeleteReactionActivity(ctx, lines)
		}
		if err != nil {
			return false, err
		}
	}
	n, err := q.AddReaction(ctx, db.AddReactionParams{ID: newID(), OwnerID: h.ownerID, MessageID: messageID, IdentityID: identityID, Emoji: emoji})
	return n > 0, err
}

// SetReaction implements the API.
func (h *Hub) SetReaction(ctx context.Context, r *tuttiv1.SetReactionRequest) (*tuttiv1.SetReactionResponse, error) {
	if r.Emoji == "" || len(r.Emoji) > 64 || strings.ContainsAny(r.Emoji, " \n<>&") {
		return nil, invalid("select an emoji")
	}
	m, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	if m.AuthorDeleted {
		return nil, precondition("the author deleted this message, so a reaction would tell that you keep it")
	}
	places, err := h.q.ListExternalIDs(ctx, db.ListExternalIDsParams{OwnerID: h.ownerID, ID: r.MessageId})
	if err != nil {
		return nil, err
	}
	top, err := h.topEmoji(ctx)
	if err != nil {
		return nil, err
	}
	last, err := h.q.ListOwnReactions(ctx, db.ListOwnReactionsParams{OwnerID: h.ownerID, MessageID: r.MessageId})
	if err != nil {
		return nil, err
	}
	if err := h.react(ctx, r, places); err != nil {
		return nil, err
	}
	if !r.Remove {
		last = slices.DeleteFunc(last, func(emoji string) bool { return emoji == r.Emoji })
		err = h.takeBackReactions(ctx, r.MessageId, last, places)
	}
	h.bus.chat(m.personID, m.TeamId)
	if err != nil {
		return nil, err
	}
	now, err := h.topEmoji(ctx)
	if now != top {
		h.bus.directory() // The pages load it with the options.
	}
	return &tuttiv1.SetReactionResponse{}, err
}

// takeBackReactions removes the last reactions of the user after a new one, in
// the places that keep many. The other networks replaced them already.
func (h *Hub) takeBackReactions(ctx context.Context, messageID string, last []string, places []db.ListExternalIDsRow) error {
	places = slices.DeleteFunc(slices.Clone(places), func(p db.ListExternalIDsRow) bool {
		x, err := h.linkOf(p.AccountID, p.Network)
		return err != nil || !x.connector.Capabilities().Reactions || x.connector.Capabilities().OneReaction
	})
	if len(places) == 0 {
		return nil
	}
	for _, emoji := range last {
		if err := h.react(ctx, &tuttiv1.SetReactionRequest{MessageId: messageID, Emoji: emoji, Remove: true}, places); err != nil {
			return err
		}
	}
	return nil
}

// react changes one reaction of the user in each place of the message. The
// change appears only after the network accepted it.
func (h *Hub) react(ctx context.Context, r *tuttiv1.SetReactionRequest, places []db.ListExternalIDsRow) error {
	done := ""
	for _, p := range places {
		x, err := h.linkOf(p.AccountID, p.Network)
		if err != nil || !x.connector.Capabilities().Reactions {
			continue
		}
		err = x.connector.React(ctx, connector.Reaction{
			ConversationID: p.ConversationExternalID, ExternalID: value(p.ExternalID), Emoji: r.Emoji, Remove: r.Remove,
		})
		if err != nil {
			return precondition("%s refused the reaction: %w", core.Label(p.Network), err)
		}
		done = p.Network
	}
	if done == "" {
		return precondition("this network has no reactions")
	}
	return h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		_, err := h.storeReaction(ctx, q, done, r.MessageId, nil, r.Emoji, r.Remove)
		return err
	})
}
