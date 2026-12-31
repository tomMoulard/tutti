package main

import (
	"cmp"
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow"
	pb "github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/proto"
	"go.mau.fi/util/variationselector"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	maxChats   = 200 // Chats that Tutti looks at after each connection.
	maxTopics  = 20  // Topics of each chat that Tutti reads then.
	maxReplies = 20  // Messages of each topic.
)

// readWait is the shortest time between two reads of old messages. A person
// does not open twenty chats in one second.
var readWait = 2 * time.Second

// batch is what is new in one chat.
type batch struct {
	chat   string
	upTo   int64 // The time of its last change.
	events []connector.Event
}

// Run implements connector.Connector. The connection must not wait for the hub,
// so the events wait in a queue.
func (g *googleChat) Run(ctx context.Context, sink connector.Sink) error {
	ctx, stop := context.WithCancelCause(ctx)
	var jobs sync.WaitGroup
	defer jobs.Wait()
	defer stop(nil)
	events := make(chan *pb.Event, 4096)
	opened := make(chan struct{}, 1)
	jobs.Go(func() {
		stop(g.listen(ctx, func() {
			select {
			case opened <- struct{}{}:
			default:
			}
		}, func(e *pb.Event) {
			select {
			case events <- e:
			default:
				stop(errors.New("too many events wait: connect again"))
			}
		}))
	})
	select {
	case <-opened:
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	old := make(chan batch)
	jobs.Go(func() { stop(g.history(ctx, opened, old)) })
	for {
		var b batch
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case b = <-old:
		case e := <-events:
			var err error
			if b.events, err = g.translate(ctx, e); err != nil {
				return err // The next connection reads this chat again.
			}
		}
		for _, e := range b.events {
			if err := connector.Deliver(ctx, sink, e); err != nil {
				return context.Cause(ctx)
			}
		}
		if b.chat != "" {
			g.arrived.Store(b.chat, b.upTo)
		}
	}
}

// history reads the chats that changed after each new connection, one after the
// other.
func (g *googleChat) history(ctx context.Context, opened <-chan struct{}, out chan<- batch) error {
	for {
		if err := g.catchUp(ctx, out); err != nil {
			return err
		}
		select {
		case <-opened:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (g *googleChat) catchUp(ctx context.Context, out chan<- batch) error {
	var world pb.PaginatedWorldResponse
	err := g.call(ctx, "paginated_world", &pb.PaginatedWorldRequest{
		FetchFromUserSpaces:  proto.Bool(true),
		FetchOptions:         []pb.PaginatedWorldRequest_FetchOptions{pb.PaginatedWorldRequest_EXCLUDE_GROUP_LITE},
		WorldSectionRequests: []*pb.WorldSectionRequest{{PageSize: proto.Int32(maxChats)}},
	}, &world)
	if err != nil {
		return err
	}
	items := world.GetWorldItems()
	slices.SortStableFunc(items, func(a, b *pb.WorldItemLite) int { return cmp.Compare(b.GetSortTimestamp(), a.GetSortTimestamp()) })
	for _, x := range items {
		chat, state := chatID(x.GetGroupId()), x.GetReadState()
		last, _ := g.arrived.Load(chat)
		if chat == "" || last == x.GetSortTimestamp() || g.Before(gchatmeow.MicrosToTime(x.GetSortTimestamp())) ||
			state.GetBlocked() || state.GetHideTimestamp() > 0 || state.GetMembershipState() != pb.MembershipState_MEMBER_JOINED {
			continue
		}
		events, err := g.recent(ctx, chat, state.GetLastReadTime())
		if err != nil {
			return err
		}
		select {
		case out <- batch{chat, x.GetSortTimestamp(), events}:
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case <-time.After(readWait + rand.N(readWait+1)): //nolint:gosec // This is not a secret.
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// newest returns the last messages of a chat, the oldest first, and remembers
// their places.
func (g *googleChat) newest(ctx context.Context, chat string) ([]*pb.Message, error) {
	var res pb.ListTopicsResponse
	err := g.call(ctx, "list_topics", &pb.ListTopicsRequest{
		GroupId: groupID(chat), PageSizeForTopics: proto.Int32(maxTopics), PageSizeForReplies: proto.Int32(maxReplies),
	}, &res)
	if err != nil {
		return nil, gone(err)
	}
	var all []*pb.Message
	for _, t := range res.GetTopics() {
		all = append(all, t.GetReplies()...)
	}
	for _, m := range all {
		g.known(m.GetId(), m.GetCreateTime())
	}
	slices.SortStableFunc(all, func(a, b *pb.Message) int { return cmp.Compare(a.GetCreateTime(), b.GetCreateTime()) })
	return all, nil
}

// recent returns the events of the last messages of a chat.
func (g *googleChat) recent(ctx context.Context, chat string, read int64) ([]connector.Event, error) {
	all, err := g.newest(ctx, chat)
	if err != nil {
		return nil, err
	}
	var out []connector.Event
	for _, m := range all {
		if g.Before(gchatmeow.MicrosToTime(m.GetCreateTime())) {
			continue
		}
		events, err := g.message(ctx, chat, m, m.GetCreateTime() <= read)
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
	}
	return out, nil
}

// gone ignores the error of a chat or a person that the owner cannot see now.
// The next try has the same answer.
func gone(err error) error {
	if is(err, http.StatusBadRequest) || is(err, http.StatusForbidden) || is(err, http.StatusNotFound) {
		return nil
	}
	return err
}

func (g *googleChat) translate(ctx context.Context, e *pb.Event) ([]connector.Event, error) {
	chat, body := chatID(e.GetGroupId()), e.GetBody()
	switch {
	case body.GetMessagePosted() != nil:
		return g.message(ctx, chat, body.GetMessagePosted().GetMessage(), false)
	case body.GetMessageDeleted() != nil:
		x := body.GetMessageDeleted()
		id, err := g.changed(ctx, chat, x.GetMessageId())
		return []connector.Event{connector.MessageDeleted{ConversationID: chat, ExternalID: id, At: gchatmeow.MicrosToTime(x.GetTimestamp())}}, err
	case body.GetMessageReaction() != nil:
		return g.reaction(ctx, chat, body.GetMessageReaction())
	case body.GetReadReceiptChanged() != nil:
		return g.reads(ctx, chat, body.GetReadReceiptChanged().GetReadReceiptSet().GetReadReceipts())
	case body.GetGroupViewed() != nil:
		at := gchatmeow.MicrosToTime(body.GetGroupViewed().GetViewTime())
		return []connector.Event{connector.MessagesRead{ConversationID: chat, SentAt: at, At: at, ByOwner: true}}, nil
	case body.GetTypingStateChanged() != nil:
		return g.typing(ctx, body.GetTypingStateChanged())
	case body.GetGroupUpdated() != nil, body.GetMembershipChanged() != nil:
		g.chats.Delete(chat)
	}
	return nil, nil
}

// reads tells until which time the other people read a chat.
func (g *googleChat) reads(ctx context.Context, chat string, receipts []*pb.ReadReceipt) ([]connector.Event, error) {
	var out []connector.Event
	for _, r := range receipts {
		from, err := g.other(ctx, r.GetUser().GetUserId())
		if err != nil {
			return nil, err
		}
		if from != nil {
			at := gchatmeow.MicrosToTime(r.GetReadTimeMicros())
			out = append(out, connector.MessagesRead{ConversationID: chat, SentAt: at, From: from, At: at})
		}
	}
	return out, nil
}

func (g *googleChat) reaction(ctx context.Context, chat string, x *pb.MessageReactionEvent) ([]connector.Event, error) {
	emoji := x.GetEmoji().GetUnicode()
	if emoji == "" { // A picture that a company added.
		return nil, nil
	}
	id, err := g.changed(ctx, chat, x.GetMessageId())
	if err != nil {
		return nil, err
	}
	from, err := g.other(ctx, x.GetUserId())
	return []connector.Event{connector.ReactionChanged{
		ConversationID: chat, ExternalID: id, From: from, Emoji: variationselector.FullyQualify(emoji),
		Removed: x.GetType() == pb.MessageReactionEvent_REMOVE, At: gchatmeow.MicrosToTime(x.GetTimestamp()),
	}}, err
}

// oldReactions gives the reactions that a message has already. Google Chat
// counts them, and names only the owner.
func oldReactions(chat, id string, m *pb.Message) []connector.Event {
	var out []connector.Event
	counts := map[string]int{}
	for _, r := range m.GetReactions() {
		emoji := variationselector.FullyQualify(r.GetEmoji().GetUnicode())
		if emoji == "" { // A picture that a company added.
			continue
		}
		counts[emoji] = int(r.GetCount())
		if r.GetCurrentUserParticipated() {
			out = append(out, connector.ReactionChanged{ConversationID: chat, ExternalID: id, Emoji: emoji, At: gchatmeow.MicrosToTime(r.GetCreateTimestamp())})
		}
	}
	if len(counts) == 0 {
		return nil
	}
	return append(out, connector.ReactionsCounted{ConversationID: chat, ExternalID: id, Counts: counts})
}

func (g *googleChat) typing(ctx context.Context, x *pb.TypingStateChangedEvent) ([]connector.Event, error) {
	in := x.GetContext()
	from, err := g.other(ctx, x.GetUserId())
	if err != nil || from == nil || x.GetState() != pb.TypingState_TYPING {
		return nil, err
	}
	return []connector.Event{connector.Typing{ConversationID: cmp.Or(chatID(in.GetGroupId()), chatID(in.GetTopicId().GetGroupId())), From: *from}}, nil
}

// other returns a person, or nil for the owner.
func (g *googleChat) other(ctx context.Context, id *pb.UserId) (*connector.Contact, error) {
	if id.GetId() == g.me {
		return nil, nil
	}
	return g.contact(ctx, id.GetId())
}

func (g *googleChat) message(ctx context.Context, chat string, m *pb.Message, seen bool) ([]connector.Event, error) {
	if m.GetMessageType() == pb.Message_SYSTEM_MESSAGE { // For example "Alice joined".
		g.chats.Delete(chat)
		return nil, nil
	}
	id := g.known(m.GetId(), m.GetCreateTime())
	if m.GetDeleteTime() > 0 {
		return []connector.Event{connector.MessageDeleted{ConversationID: chat, ExternalID: id, At: gchatmeow.MicrosToTime(m.GetDeleteTime())}}, nil
	}
	conv, err := g.conversation(ctx, chat)
	if err != nil {
		return nil, gone(err)
	}
	from, err := g.other(ctx, m.GetCreator().GetUserId())
	if err != nil {
		return nil, err
	}
	e := connector.MessageReceived{
		Conversation: conv, Sender: from, ExternalID: id, ReplyTo: g.question(m), Files: readFiles(m), At: gchatmeow.MicrosToTime(m.GetCreateTime()), Seen: seen,
	}
	e.Body, e.Mentions = readText(m, g.me)
	if e.Body == "" && len(e.Files) == 0 {
		e.Body = onlyThere
	}
	e.Mentioned = connector.ForOwner(e.Mentions) || m.GetReplyTo().GetSenderId().GetId() == g.me
	if ref, ok := strings.CutPrefix(m.GetLocalId(), refPrefix); ok && from == nil {
		e.Ref = ref
	}
	out := []connector.Event{e}
	if m.GetLastEditTime() > 0 {
		// The hub ignores the first event if it has the message.
		out = append(out, connector.MessageEdited{ConversationID: chat, ExternalID: id, Body: e.Body, Mentions: e.Mentions, At: gchatmeow.MicrosToTime(m.GetLastEditTime())})
	}
	return append(out, oldReactions(chat, id, m)...), nil
}

// question returns the message that this one answers: the one in its quote, or
// the first one of its thread.
func (g *googleChat) question(m *pb.Message) string {
	if q := m.GetReplyTo().GetId(); q != nil {
		return g.known(q, m.GetReplyTo().GetCreateTime())
	}
	topic := topicOf(m.GetId())
	if topic == "" || topic == m.GetId().GetMessageId() {
		return ""
	}
	return topic + "/" + topic
}
