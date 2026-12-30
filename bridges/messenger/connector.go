package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/util/variationselector"
	"go.mau.fi/whatsmeow"
	watypes "go.mau.fi/whatsmeow/types"

	"github.com/tomMoulard/tutti/bridges/internal/meta"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

const (
	maxChats        = 50  // Chats that Tutti reads at the start.
	longChats       = 200 // The same, when the user wants older messages.
	enough          = 10  // Tutti reads no more of a chat that has these messages.
	maxText         = 20000
	maxUpload       = 25_000_000
	maxSecretUpload = 100_000_000
)

// The tests change these times.
var (
	// readWait is the shortest time between two reads of old messages. A person
	// does not open twenty chats in one second.
	readWait = 2 * time.Second
	// answerWait is the time for an answer that arrives apart from its question.
	answerWait = 15 * time.Second
	// secretWait is the time for the connection to the encrypted chats.
	secretWait = time.Minute
	// lateWait is the time for the second copy of a message that the keys did
	// not open.
	lateWait = time.Minute
)

// chat is one conversation. A chat can move to encryption, and it stays the
// same chat. Its key never changes: it is the ID of the other person for a
// direct chat, and the first ID that Tutti saw for a group.
type chat struct {
	key    int64
	group  bool
	open   int64       // The thread without encryption, or zero.
	secret bool        // New messages have encryption. It never becomes false.
	jid    watypes.JID // The encrypted chat. Empty when Tutti does not know it.
	hybrid int64       // The thread of the encrypted chat on the website.
	saved  bool        // It is in the store.

	kind     table.ThreadType
	pending  bool // A request from a person that the owner does not know.
	accepted bool // The owner answered it.
	spam     bool
	left     bool
	title    string
	photo    string
	members  []int64 // Without the owner.
	activity time.Time
	seen     time.Time // The owner read the messages up to this time.
	shown    int       // The messages without encryption of this Run.
	oldest   connector.Place
}

type person struct {
	name, photo string
}

// job is an event that waits for its translation.
type job struct {
	event any
	done  chan bool // Nil when nobody waits for the end.
}

type messenger struct {
	connector.Period

	me    int64
	site  site
	store *store
	save  func() error
	queue chan job

	mu        sync.Mutex
	ctx       context.Context //nolint:containedctx // The current Run.
	stop      context.CancelCauseFunc
	connected chan struct{}
	secret    secret
	secretUp  chan struct{}
	linked    context.Context //nolint:containedctx // It ends when the encrypted connection ends.
	unlink    context.CancelFunc
	chats     map[int64]*chat
	alias     map[int64]int64 // The key of a chat for its other IDs.
	people    map[int64]person
	reactions map[string]string             // The emoji, for "message sender".
	sent      map[string]string             // The Ref of each message, for the ID that Tutti gave it.
	asked     map[int64]bool                // The chats and persons that Tutti asked for.
	waiting   map[int64]chan *table.LSTable // The questions about a chat.
	edits     map[string]chan string        // The edits that wait for an answer.
	ready     chan struct{}                 // Closed when the first chats are here.
	once      sync.Once
}

var (
	_ connector.Connector    = (*messenger)(nil)
	_ connector.Historian    = (*messenger)(nil)
	_ connector.Editor       = (*messenger)(nil)
	_ connector.Photographer = (*messenger)(nil)
	_ connector.GroupEditor  = (*messenger)(nil)
)

func newConnector(ctx context.Context, me int64, s *store, open func(handler) site) (*messenger, error) {
	chats, alias, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	g := &messenger{
		me: me, store: s, save: func() error { return nil }, queue: make(chan job, 4096), ctx: context.Background(), stop: func(error) {},
		connected: make(chan struct{}), secretUp: make(chan struct{}), chats: chats, alias: alias, people: map[int64]person{}, reactions: map[string]string{},
		sent: map[string]string{}, asked: map[int64]bool{}, waiting: map[int64]chan *table.LSTable{}, edits: map[string]chan string{}, ready: make(chan struct{}),
	}
	g.linked, g.unlink = context.WithCancel(context.Background())
	g.site = open(g.handle)
	return g, nil
}

func (*messenger) Network() string { return "messenger" }

// Capabilities are the same as in bridge.Known.
func (*messenger) Capabilities() connector.Capabilities { return bridge.Capabilities("messenger") }

func (*messenger) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

func (*messenger) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

func (*messenger) EndCall(context.Context, string) error { return connector.ErrUnsupported }

// explain also removes the address of a request, because it can have a key.
func explain(err error) error {
	var u *url.Error
	if known := meta.Explain("Messenger", err); !errors.Is(known, err) || !errors.As(err, &u) {
		return known
	}
	return fmt.Errorf("no connection to Messenger: %w", u.Err)
}

// inSecret tells that a message has encryption. The IDs of the two kinds are
// different, and a chat can have the two kinds.
func inSecret(id string) bool { return !strings.HasPrefix(id, "mid.") }

// find returns a copy of a chat. It asks Messenger for a chat that is not in
// the first list, and shows nothing to the other person.
func (g *messenger) find(ctx context.Context, conversationID string) (chat, error) {
	id, err := strconv.ParseInt(conversationID, 10, 64)
	if err != nil || id == 0 {
		return chat{}, errors.New("this chat is not from Messenger")
	}
	select {
	case <-g.ready:
	case <-ctx.Done():
		return chat{}, ctx.Err()
	}
	if c, ok := g.copy(id); ok {
		return c, nil
	}
	t, err := g.site.ExecuteTasks(ctx, &socket.CreateThreadTask{ThreadFBID: id, SyncGroup: 1}, &socket.GetContactsFullTask{ContactID: id})
	if err != nil {
		return chat{}, explain(err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.learn(ctx, t); err != nil {
		return chat{}, err
	}
	c := g.chats[g.key(id)]
	if c != nil && c.reachable() && (c.group || !c.activity.IsZero()) {
		return *c, nil
	}
	if _, known := g.people[id]; !known {
		return chat{}, errors.New("this person or this group is not on Messenger")
	}
	// Each new direct chat has encryption.
	if c == nil {
		c = &chat{key: id}
		g.chats[id] = c
	}
	return *c, g.encrypt(ctx, c, id)
}

func (c *chat) reachable() bool { return !c.jid.IsEmpty() || !c.secret && c.open != 0 }

func (g *messenger) copy(id int64) (chat, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if c := g.chats[g.key(id)]; c != nil && c.reachable() {
		return *c, true
	}
	return chat{}, false
}

// OpenDirect implements connector.Connector. The first message creates the
// chat for the other person.
func (g *messenger) OpenDirect(ctx context.Context, address string) (string, error) {
	c, err := g.find(ctx, address)
	return number(c.key), err
}

// errRefused tells that Messenger answered, and does not do what Tutti asked.
var errRefused = errors.New("Messenger refused this") //nolint:staticcheck // Messenger is a name.

// execute does a change, and reads the refusal of Messenger.
func (g *messenger) execute(ctx context.Context, tasks ...socket.Task) (*table.LSTable, error) {
	t, err := g.site.ExecuteTasks(ctx, tasks...)
	if err != nil {
		return nil, explain(err)
	}
	if t == nil {
		return &table.LSTable{}, nil
	}
	for _, e := range t.LSIssueNewError {
		return nil, fmt.Errorf("%w: %s", errRefused, cmp.Or(e.ErrorMessage, e.ErrorTitle, "it gave no reason"))
	}
	return t, nil
}

func (g *messenger) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	for i := range m.Files {
		m.Files[i].MediaType, _, _ = strings.Cut(m.Files[i].MediaType, ";") // For example "audio/mp4;codecs=opus".
	}
	switch {
	case len(m.Files) > 1 || len(m.Files) > 0 && m.Body != "":
		return "", errors.New("a message on Messenger has one file or one text")
	case len([]rune(m.Body)) > maxText:
		return "", fmt.Errorf("a message on Messenger has %d characters at most", maxText)
	}
	c, err := g.find(ctx, m.ConversationID)
	if err != nil {
		return "", err
	}
	if c.left {
		return "", errors.New("you are not in this group now")
	}
	limit := maxUpload
	if c.secret {
		limit = maxSecretUpload
	}
	if len(m.Files) > 0 && len(m.Files[0].Data) > limit {
		return "", fmt.Errorf("a file in this chat has %d MB at most", limit/1_000_000)
	}
	if err := g.accept(ctx, c); err != nil {
		return "", err
	}
	// The kind of the chat is final here. Another try on the other kind can
	// send the message two times.
	otid := methods.GenerateEpochID()
	if c.secret {
		return g.sendSecret(ctx, c, m, secretID(otid))
	}
	return g.sendOpen(ctx, c, m, otid)
}

// accept accepts the request of a person that the owner answers.
func (g *messenger) accept(ctx context.Context, c chat) error {
	thread, group := c.open, int64(1)
	if c.secret && c.hybrid != 0 {
		thread, group = c.hybrid, 95
	}
	if !c.pending || thread == 0 {
		return nil
	}
	if _, err := g.execute(ctx, &socket.AcceptMessageRequestTask{ThreadKey: thread, SyncGroup: group}); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.get(c.key)
	x.pending, x.accepted = false, true
	return nil
}

func (g *messenger) sendOpen(ctx context.Context, c chat, m connector.Outgoing, otid int64) (string, error) {
	task := &socket.SendMessageTask{
		ThreadId: c.open, Otid: otid, Source: table.MESSENGER_INBOX_IN_THREAD, InitiatingSource: table.FACEBOOK_INBOX, SendType: table.TEXT, SyncGroup: 1,
		Text: m.Body, MentionData: writeMentions(c.open, m.Mentions),
	}
	if m.ReplyTo != "" && !inSecret(m.ReplyTo) {
		task.ReplyMetaData = &socket.ReplyMetaData{ReplyMessageId: m.ReplyTo, ReplySourceType: 1}
	}
	if len(m.Files) > 0 {
		id, err := g.site.Upload(ctx, c.open, m.Files[0])
		if err != nil {
			return "", explain(err)
		}
		task.SendType, task.AttachmentFBIds = table.MEDIA, []int64{id}
	}
	if err := g.site.WaitUntilCanSendMessages(ctx, answerWait); err != nil {
		return "", fmt.Errorf("the message did not leave: %w", explain(err))
	}
	g.expect(number(otid), m.Ref)
	t, err := g.site.ExecuteTasks(ctx, task)
	if err != nil {
		return "", meta.Unknown("Messenger", err)
	}
	if t == nil {
		return "", meta.Lost("Messenger")
	}
	for _, x := range t.LSReplaceOptimsiticMessage {
		if x.OfflineThreadingId == number(otid) && x.MessageId != "" {
			return x.MessageId, g.store.add(ctx, entry{x.MessageId, c.key, g.me, time.Now()}, true)
		}
	}
	for _, x := range t.LSMarkOptimisticMessageFailed {
		return "", fmt.Errorf("Messenger refused the message: %s", cmp.Or(x.Message, "it gave no reason")) //nolint:staticcheck // Messenger is a name.
	}
	return "", meta.Lost("Messenger")
}

// expect stores the Ref of a message, because its echo can arrive when the
// answer is lost.
func (g *messenger) expect(id, ref string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sent[id] = ref
}

// target returns the chat and the message of a change.
func (g *messenger) target(ctx context.Context, conversationID, externalID string) (chat, entry, error) {
	if strings.HasPrefix(externalID, noticePrefix) {
		return chat{}, entry{}, errors.New("this text is from Tutti, and it is not on Messenger")
	}
	c, err := g.find(ctx, conversationID)
	if err != nil {
		return c, entry{}, err
	}
	e, err := g.store.get(ctx, externalID)
	if err != nil && !inSecret(externalID) {
		return c, entry{id: externalID, chat: c.key}, nil // An older message.
	}
	return c, e, err
}

func (g *messenger) React(ctx context.Context, r connector.Reaction) error {
	c, e, err := g.target(ctx, r.ConversationID, r.ExternalID)
	if err != nil {
		return err
	}
	emoji := variationselector.Remove(r.Emoji)
	if r.Remove {
		emoji = ""
	}
	if inSecret(e.id) {
		return g.change(ctx, c, reactionTo(messageKey(c, e, g.me), emoji))
	}
	_, err = g.execute(ctx, &socket.SendReactionTask{
		ThreadKey: c.open, TimestampMs: time.Now().UnixMilli(), MessageID: e.id, ActorID: g.me, Reaction: emoji, SyncGroup: 1, SendAttribution: table.MESSENGER_INBOX_IN_THREAD,
	})
	return err
}

// Edit implements connector.Editor. In a chat without encryption, the names in
// the new text are plain text, because Messenger takes no mention there.
func (g *messenger) Edit(ctx context.Context, x connector.Edit) error {
	if len([]rune(x.Body)) > maxText {
		return fmt.Errorf("a message on Messenger has %d characters at most", maxText)
	}
	c, e, err := g.target(ctx, x.ConversationID, x.ExternalID)
	if err != nil {
		return err
	}
	if inSecret(e.id) {
		return g.change(ctx, c, editOf(messageKey(c, e, g.me), writeText(x.Body, x.Mentions)))
	}
	news := make(chan string, 8)
	g.mu.Lock()
	g.edits[e.id] = news
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		delete(g.edits, e.id)
		g.mu.Unlock()
	}()
	t, err := g.execute(ctx, &socket.EditMessageTask{MessageID: e.id, Text: x.Body})
	if err != nil {
		return err
	}
	if len(t.LSEditMessage) == 0 || t.LSEditMessage[0].MessageID != e.id || t.LSEditMessage[0].Text == x.Body {
		return nil
	}
	// The first answer can be the old text, and the correct one follows.
	for wait := time.After(answerWait / 3); ; {
		select {
		case text := <-news:
			if text == x.Body {
				return nil
			}
		case <-wait:
			return errors.New("Messenger refused the new text") //nolint:staticcheck // Messenger is a name.
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Delete implements connector.Editor.
func (g *messenger) Delete(ctx context.Context, conversationID, externalID string) error {
	c, e, err := g.target(ctx, conversationID, externalID)
	if err != nil {
		return err
	}
	if inSecret(e.id) {
		return g.change(ctx, c, removalOf(messageKey(c, e, g.me)))
	}
	_, err = g.execute(ctx, &socket.DeleteMessageTask{MessageId: e.id})
	return err
}

func (g *messenger) MarkRead(ctx context.Context, conversationID, externalID string) error {
	c, e, err := g.target(ctx, conversationID, externalID)
	if err != nil {
		return err
	}
	if e.at.IsZero() {
		ms, err := methods.ParseMessageID(e.id)
		if err != nil {
			return errUnknown
		}
		e.at = time.UnixMilli(ms)
	}
	all, err := g.store.unseen(ctx, c.key, e.at)
	if err != nil {
		return err
	}
	open, senders := false, map[int64][]string{}
	for _, x := range all {
		if inSecret(x.id) {
			senders[x.sender] = append(senders[x.sender], x.id)
		} else {
			open = true
		}
	}
	read := func(thread, group int64) error {
		_, err := g.execute(ctx, &socket.ThreadMarkReadTask{ThreadId: thread, LastReadWatermarkTs: e.at.UnixMilli(), SyncGroup: group})
		return err
	}
	if open && c.open != 0 {
		if err := read(c.open, 1); err != nil {
			return err
		}
	}
	if len(senders) > 0 {
		if err := g.readSecret(ctx, c, senders); err != nil {
			return err
		}
		if c.hybrid != 0 {
			if err := read(c.hybrid, 95); err != nil {
				return err
			}
		}
	}
	return g.store.markSeen(ctx, c.key, e.at)
}

func (g *messenger) Typing(ctx context.Context, conversationID string) error {
	c, err := g.find(ctx, conversationID)
	if err != nil {
		return err
	}
	if c.secret {
		s, err := g.connection(ctx)
		if err != nil {
			return err
		}
		return s.SendChatPresence(ctx, c.jid, watypes.ChatPresenceComposing, watypes.ChatPresenceMediaText)
	}
	group := int64(0)
	if c.group {
		group = 1
	}
	return explain(g.site.ExecuteStatelessTask(ctx, &socket.UpdatePresenceTask{ThreadKey: c.open, IsGroupThread: group, IsTyping: 1, SyncGroup: 1, ThreadType: int64(c.kind)}))
}

func (g *messenger) Download(ctx context.Context, remote string) ([]byte, error) {
	if strings.HasPrefix(remote, secretFile) {
		return g.downloadSecret(ctx, remote)
	}
	if id, ok := strings.CutPrefix(remote, stickerFile); ok {
		x, err := g.site.FetchReceiverFetchMedia(ctx, id)
		if err != nil {
			return nil, explain(err)
		}
		remote = x.URL
	}
	return meta.Download(ctx, remote, g.site.Download)
}

// Photo implements connector.Photographer. A group has a picture only when a
// member gave it one.
func (g *messenger) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	id, err := strconv.ParseInt(cmp.Or(r.Address, r.ConversationID), 10, 64)
	if err != nil {
		return connector.Photo{}, err
	}
	g.mu.Lock()
	who, known := g.people[id]
	address := who.photo
	if r.Address == "" {
		c := g.chats[g.key(id)]
		if known = c != nil && c.kind != 0; known {
			address = c.photo
		}
	}
	g.mu.Unlock()
	if !known {
		return connector.Photo{}, errors.New("Messenger did not show this person or this group since the start") //nolint:staticcheck // Messenger is a name.
	}
	return meta.Photo(ctx, address, r.Version, g.site.Download)
}

// ChangeGroup implements connector.GroupEditor.
func (g *messenger) ChangeGroup(ctx context.Context, x connector.GroupChange) error {
	c, err := g.find(ctx, x.ConversationID)
	if err != nil {
		return err
	}
	if !c.group {
		return errors.New("this chat is not a group")
	}
	who := g.me
	if address := x.Add + x.Remove; address != "" {
		if who, err = strconv.ParseInt(address, 10, 64); err != nil {
			return errors.New("this person is not on Messenger")
		}
	}
	thread := c.open
	if c.secret {
		thread, _ = strconv.ParseInt(c.jid.User, 10, 64)
	}
	switch {
	case x.Rename != "":
		_, err = g.execute(ctx, &socket.RenameThreadTask{ThreadKey: thread, ThreadName: x.Rename, SyncGroup: 1})
	case c.secret:
		err = g.changeMembers(ctx, c, x, who)
	case x.Add != "":
		_, err = g.execute(ctx, &socket.AddParticipantsTask{ThreadKey: thread, ContactIDs: []int64{who}, SyncGroup: 1})
	default: // The removal of the owner is the exit.
		_, err = g.execute(ctx, &socket.RemoveParticipantTask{ThreadID: thread, ContactID: who, SyncGroup: 1})
	}
	return err
}

func (g *messenger) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	var members []int64
	for _, a := range addresses {
		id, err := strconv.ParseInt(a, 10, 64)
		if err != nil {
			return "", errors.New("this person is not on Messenger")
		}
		members = append(members, id)
	}
	before := methods.GenerateEpochID()
	t, err := g.execute(ctx, &socket.CreateGroupTask{
		Participants: members, SendPayload: socket.CreateGroupPayload{ThreadID: before, OTID: meta.NewID(), SendType: 8},
	})
	if err != nil {
		return "", err
	}
	id := int64(0)
	for _, x := range t.LSReplaceOptimisticThread {
		if x.ThreadKey1 == before {
			id = x.ThreadKey2
		}
	}
	if id == 0 {
		return "", errors.New("no answer tells if the group exists: look at Messenger before you try again")
	}
	g.mu.Lock()
	c := g.chats[id]
	if c == nil {
		c = &chat{key: id, group: true, open: id, kind: table.GROUP_THREAD, title: title, members: members}
		g.chats[id] = c
	}
	err = g.store.saveChat(ctx, c)
	g.mu.Unlock()
	if title != "" {
		// The group exists, so an error here must not make the user create a second one.
		if _, err := g.execute(ctx, &socket.RenameThreadTask{ThreadKey: id, ThreadName: title, SyncGroup: 1}); err != nil {
			fmt.Fprintln(os.Stderr, "messenger: the new group has no name:", err)
		}
	}
	return number(id), err
}

// handle gets the events of the website. The library must not wait for the
// hub, so the events wait in a queue.
func (g *messenger) handle(_ context.Context, e any) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch e := e.(type) {
	case *messagix.ConnectedEvent, *messagix.ReconnectedEvent:
		up(g.connected)
	case *messagix.TransientDisconnectEvent:
		select {
		case <-g.connected:
			if e.ConnectionAttempts < 5 {
				return // The library connects again, and gets the missing events.
			}
		default:
		}
		g.stop(fmt.Errorf("no connection to Messenger: %w", explain(e.Err)))
	case *messagix.PermanentErrorEvent:
		g.stop(explain(e.Err)) // The next page tells if the session ended.
	case *table.LSTable:
		for id, c := range g.waiting {
			if hasThread(e, id) {
				select {
				case c <- e:
				default:
				}
			}
		}
		for _, x := range e.LSEditMessage {
			select {
			case g.edits[x.MessageID] <- x.Text:
			default: // No edit waits.
			}
		}
		g.push(job{event: e})
	}
}

// push needs the lock.
func (g *messenger) push(j job) {
	select {
	case g.queue <- j:
	default:
		g.stop(errors.New("too many events wait: connect again"))
	}
}

// up closes a channel one time.
func up(c chan struct{}) {
	select {
	case <-c:
	default:
		close(c)
	}
}

// Run implements connector.Connector.
func (g *messenger) Run(ctx context.Context, sink connector.Sink) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	connected, secretUp := make(chan struct{}), make(chan struct{})
	g.mu.Lock()
	g.ctx, g.stop, g.connected, g.secretUp = ctx, stop, connected, secretUp
	clear(g.asked)
	g.mu.Unlock()
	_, first, err := g.site.LoadMessagesPage(ctx)
	if err != nil {
		return explain(err)
	}
	news, err := g.table(ctx, first, false)
	if err != nil {
		return err
	}
	g.once.Do(func() { close(g.ready) })
	defer g.site.Disconnect()
	if err := g.site.Connect(ctx); err != nil {
		return explain(err)
	}
	select {
	case <-connected:
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	s, since, err := g.openSecret(ctx)
	if err != nil {
		return err
	}
	var reading sync.WaitGroup
	defer reading.Wait()
	defer func() {
		stop(nil) // First, because an event can wait for the end of the Run.
		s.Disconnect()
	}()
	select {
	case <-secretUp:
	case <-time.After(secretWait):
		return errors.New("no connection to the encrypted chats of Messenger")
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	// The hub waits longer after each problem, until it gets Connected. Thus the
	// two connections must work before.
	for _, e := range append([]connector.Event{connector.Connected{}}, news...) {
		if err := connector.Deliver(ctx, sink, e); err != nil {
			return context.Cause(ctx)
		}
	}
	old := make(chan []connector.Event)
	reading.Go(func() { g.history(ctx, since, old, stop) })
	for {
		var all []connector.Event
		var j job
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case all = <-old:
		case j = <-g.queue:
			if all, err = g.translate(ctx, j.event); err != nil {
				return explain(err)
			}
		}
		for _, e := range all {
			if connector.Deliver(ctx, sink, e) != nil {
				return context.Cause(ctx)
			}
		}
		if j.done != nil {
			j.done <- true
		}
		if err := g.save(); err != nil {
			return err
		}
	}
}

func (g *messenger) translate(ctx context.Context, e any) ([]connector.Event, error) {
	t, ok := e.(*table.LSTable)
	if !ok {
		return g.secretEvent(ctx, e)
	}
	all, err := g.table(ctx, t, true)
	if err == nil {
		g.site.PostHandlePublishResponse(t)
	}
	return all, err
}

// recent returns the chats that changed in the period of the user, the last
// one first.
func (g *messenger) recent(done map[int64]bool) []chat {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []chat
	for _, c := range g.chats {
		if !done[c.key] && !c.spam && !c.activity.IsZero() && !g.Before(c.activity) {
			out = append(out, *c)
		}
	}
	slices.SortFunc(out, func(a, b chat) int { return cmp.Or(b.activity.Compare(a.activity), cmp.Compare(a.key, b.key)) })
	return out
}

// history reads the chats that changed, one after the other. The hub ignores a
// message that it has. since is the time when this device got its keys.
func (g *messenger) history(ctx context.Context, since time.Time, out chan<- []connector.Event, stop context.CancelCauseFunc) {
	give := func(all []connector.Event) bool {
		select {
		case out <- all:
			return true
		case <-ctx.Done():
			return false
		}
	}
	pause := func() bool {
		select {
		case <-time.After(readWait + rand.N(readWait+1)): //nolint:gosec // This is not a secret.
			return true
		case <-ctx.Done():
			return false
		}
	}
	limit := g.Limit(maxChats, longChats)
	for done := map[int64]bool{}; ; {
		all := g.recent(done)
		for _, c := range all {
			if len(done) == limit {
				return
			}
			done[c.key] = true
			if c.secret && !c.activity.After(since) && !give([]connector.Event{g.notice(c, since)}) {
				return
			}
			if c.open == 0 || c.shown >= enough || c.shown > 0 && c.oldest.ID == "" {
				continue
			}
			t, err := g.page(ctx, c.open, c.oldest)
			if errors.Is(err, errRefused) { // Only this chat has a problem.
				if !pause() {
					return
				}
				continue
			}
			if err != nil {
				stop(err)
				return
			}
			events, err := g.table(ctx, t, true)
			if err != nil {
				stop(explain(err))
				return
			}
			if !give(events) || !pause() {
				return
			}
		}
		if len(all) == 0 || len(done) == limit {
			return
		}
		_, t, err := g.site.FetchMoreThreads(ctx, 1)
		if err != nil {
			stop(explain(err))
			return
		}
		if t == nil {
			return
		}
		events, err := g.table(ctx, t, true)
		if err != nil {
			stop(explain(err))
			return
		}
		if !give(events) || !pause() {
			return
		}
	}
}

func hasThread(t *table.LSTable, thread int64) bool {
	for _, x := range t.LSInsertNewMessageRange {
		if x.ThreadKey == thread {
			return true
		}
	}
	for _, x := range t.LSUpdateExistingMessageRange {
		if x.ThreadKey == thread {
			return true
		}
	}
	return false
}

// page asks for the messages before a place, or for the last ones. Messenger
// gives them in the answer, or in an event after it. The answer is empty when
// nothing arrives.
func (g *messenger) page(ctx context.Context, thread int64, before connector.Place) (*table.LSTable, error) {
	news := make(chan *table.LSTable, 1)
	g.mu.Lock()
	g.waiting[thread] = news
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		delete(g.waiting, thread)
		g.mu.Unlock()
	}()
	var task socket.Task = &socket.CreateThreadTask{ThreadFBID: thread, SyncGroup: 1}
	if before.ID != "" {
		task = &socket.FetchMessagesTask{ThreadKey: thread, ReferenceTimestampMs: before.At.UnixMilli(), ReferenceMessageId: before.ID, SyncGroup: 1, Cursor: g.site.GetCursor(1)}
	}
	t, err := g.execute(ctx, task)
	if err != nil || hasThread(t, thread) {
		return t, err
	}
	select {
	case t = <-news:
	case <-time.After(answerWait):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return t, nil
}

// Older implements connector.Historian. It reads the part without encryption.
// A device has no key for the older encrypted messages.
func (g *messenger) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	c, err := g.find(ctx, conversationID)
	if err != nil || c.open == 0 {
		return out, err
	}
	if inSecret(before.ID) {
		before.ID = ""
	}
	t, err := g.page(ctx, c.open, before)
	if err != nil {
		return out, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.learn(ctx, t); err != nil {
		return out, err
	}
	upsert, insert := t.WrapMessages()
	x := upsert[c.open]
	if x == nil {
		x = &table.UpsertMessages{Range: &table.LSInsertNewMessageRange{}}
	}
	all := x.Messages
	for _, m := range insert {
		if m.ThreadKey == c.open {
			all = append(all, m)
		}
	}
	slices.SortStableFunc(all, func(a, b *table.WrappedMessage) int { return cmp.Compare(a.TimestampMs, b.TimestampMs) })
	for _, m := range all {
		if before.ID != "" && m.MessageId == before.ID {
			continue
		}
		events, err := g.message(ctx, m)
		if err != nil {
			return out, err
		}
		for i, e := range events {
			if m, ok := e.(connector.MessageReceived); ok {
				m.Seen = true
				events[i] = m
			}
		}
		out.Events = append(out.Events, events...)
		for _, r := range m.Reactions {
			out.Events = append(out.Events, g.react(c.key, r.MessageId, r.ActorId, r.Reaction, time.UnixMilli(r.TimestampMs)))
		}
	}
	if r := x.Range; r.HasMoreBefore && r.MinMessageId != "" && r.MinMessageId != before.ID {
		out.Next = &connector.Place{ID: r.MinMessageId, At: time.UnixMilli(r.MinTimestampMs)}
	}
	return out, nil
}

// connection waits for the connection of the encrypted chats.
func (g *messenger) connection(ctx context.Context) (secret, error) {
	g.mu.Lock()
	ready := g.secretUp
	g.mu.Unlock()
	select {
	case <-ready:
	case <-time.After(answerWait):
		return nil, errors.New("the message did not leave: there is no connection to the encrypted chats of Messenger")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.secret, nil
}

// refusals are the errors when a message did certainly not leave.
var refusals = []error{whatsmeow.ErrNotConnected, whatsmeow.ErrNotLoggedIn, whatsmeow.ErrServerReturnedError}
