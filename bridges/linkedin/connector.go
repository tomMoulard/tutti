package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-linkedin/pkg/linkedingo"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

const (
	maxMessages = 20   // Messages of each chat that Tutti reads at the start.
	maxAsks     = 1024 // Messages that wait for the people of their reactions.
	maxFile     = 100 << 20
)

// readWait is the shortest time between two reads of old messages. A person
// does not open twenty chats in one second.
var readWait = 2 * time.Second

// site is the part of the library that the connector uses. A test replaces it.
type site interface {
	RealtimeConnect(ctx context.Context) error
	RealtimeDisconnect()
	GetCurrentUserProfile(ctx context.Context) (*linkedingo.UserProfile, error)
	GetConversationsBySyncToken(ctx context.Context) (*linkedingo.CollectionResponse[linkedingo.ConversationSyncMetadata, linkedingo.Conversation], error)
	GetMessagesBefore(ctx context.Context, chat linkedingo.URN, before time.Time, count int) (*linkedingo.CollectionResponse[linkedingo.MessageMetadata, linkedingo.Message], error)
	SendMessage(ctx context.Context, chat linkedingo.URN, body linkedingo.SendMessageBody, content []linkedingo.SendRenderContent, id string, state linkedingo.ConversationState) (*linkedingo.MessageSentResponse, error)
	EditMessage(ctx context.Context, message linkedingo.URN, body linkedingo.SendMessageBody) error
	RecallMessage(ctx context.Context, message linkedingo.URN) error
	SendReaction(ctx context.Context, message linkedingo.URN, emoji string) error
	RemoveReaction(ctx context.Context, message linkedingo.URN, emoji string) error
	GetReactors(ctx context.Context, message linkedingo.URN, emoji string) (*linkedingo.CollectionResponse[any, linkedingo.MessagingParticipant], error)
	MarkConversationRead(ctx context.Context, chats ...linkedingo.URN) (*linkedingo.MarkThreadReadResponse, error)
	RenameConversation(ctx context.Context, chat linkedingo.URN, title string) error
	AddParticipants(ctx context.Context, chat linkedingo.URN, people []linkedingo.URN) error
	RemoveParticipants(ctx context.Context, chat linkedingo.URN, people []linkedingo.URN) error
	StartTyping(ctx context.Context, chat linkedingo.URN) error
	UploadMedia(ctx context.Context, kind linkedingo.MediaUploadType, name, mediaType string, size int, r io.Reader) (linkedingo.URN, error)
	Download(ctx context.Context, w io.Writer, url string) error
	BlockUser(ctx context.Context, person linkedingo.URN, name string) error
	GetBlockedUsers(ctx context.Context) ([]linkedingo.URN, error)
}

type linkedIn struct {
	connector.Period

	me   string
	site site
	save func() error

	mu       sync.Mutex
	handlers linkedingo.Handlers
	chats    map[string]linkedingo.Conversation
	people   map[string]string // The direct chat of each person.
	of       map[string]string // The chat of each message.
	last     map[string]string // The last message of each chat.
	unread   map[string]bool
	photos   sync.Map                // The address of the photo of each person. It has its own lock.
	counted  sync.Map                // The numbers of the reactions of each message whose people the hub has.
	asks     chan linkedingo.Message // The messages of groups with reactions of unknown people.
	ready    chan struct{}           // Closed when the list of the chats is here.
	once     sync.Once
}

var (
	_ connector.Connector = (*linkedIn)(nil)
	_ connector.Historian = (*linkedIn)(nil)
)

func newConnector(me string, open func(linkedingo.Handlers) site) *linkedIn {
	l := &linkedIn{
		me: me, save: func() error { return nil }, chats: map[string]linkedingo.Conversation{}, people: map[string]string{},
		of: map[string]string{}, last: map[string]string{}, unread: map[string]bool{}, ready: make(chan struct{}),
		asks: make(chan linkedingo.Message, maxAsks),
	}
	current := func() linkedingo.Handlers {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.handlers
	}
	// The library takes the handlers before Run exists, so they look for the ones of Run.
	l.site = open(linkedingo.Handlers{
		ClientConnection:    func(ctx context.Context, c *linkedingo.ClientConnection) { current().ClientConnection(ctx, c) },
		TransientDisconnect: func(ctx context.Context, err error) { current().TransientDisconnect(ctx, err) },
		BadCredentials:      func(ctx context.Context, err error) { current().BadCredentials(ctx, err) },
		DecoratedEvent:      func(ctx context.Context, e *linkedingo.DecoratedEvent) { current().DecoratedEvent(ctx, e) },
	})
	return l
}

func (*linkedIn) Network() string { return "linkedin" }

// Capabilities are the same as in bridge.Known.
func (*linkedIn) Capabilities() connector.Capabilities { return bridge.Capabilities("linkedin") }

func (*linkedIn) CreateGroup(context.Context, string, []string) (string, error) {
	return "", connector.ErrUnsupported
}

// ChangeGroup implements connector.GroupEditor. The library cannot leave a
// group.
func (l *linkedIn) ChangeGroup(ctx context.Context, g connector.GroupChange) error {
	chat := linkedingo.NewURN(g.ConversationID)
	switch {
	case g.Rename != "":
		return l.site.RenameConversation(ctx, chat, g.Rename)
	case g.Add != "":
		return l.site.AddParticipants(ctx, chat, []linkedingo.URN{linkedingo.NewURN(g.Add)})
	case g.Remove != "":
		return l.site.RemoveParticipants(ctx, chat, []linkedingo.URN{linkedingo.NewURN(g.Remove)})
	}
	return connector.ErrUnsupported
}

func (*linkedIn) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

func (*linkedIn) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

func (*linkedIn) EndCall(context.Context, string) error { return connector.ErrUnsupported }

// OpenDirect finds a chat that exists. LinkedIn creates a chat only together
// with a message, and Tutti does not send a message that the user did not write.
func (l *linkedIn) OpenDirect(ctx context.Context, address string) (string, error) {
	select {
	case <-l.ready:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if id := l.people[address]; id != "" {
		return id, nil
	}
	return "", errors.New("start this chat on LinkedIn first, because Tutti continues only a chat that exists")
}

func (l *linkedIn) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	var files []linkedingo.SendRenderContent
	for _, f := range m.Files {
		kind := linkedingo.MediaUploadTypeFileAttachment
		switch {
		case strings.HasPrefix(f.MediaType, "image/"):
			kind = linkedingo.MediaUploadTypePhotoAttachment
		case f.Voice && f.MediaType == "audio/mp4": // The only format that LinkedIn plays.
			kind = linkedingo.MediaUploadTypeVoiceMessage
		}
		id, err := l.site.UploadMedia(ctx, kind, f.Name, f.MediaType, len(f.Data), bytes.NewReader(f.Data))
		if err != nil {
			return "", err
		}
		if kind == linkedingo.MediaUploadTypeVoiceMessage {
			files = append(files, linkedingo.SendRenderContent{Audio: &linkedingo.SendAudio{AssetURN: id, ByteSize: len(f.Data)}})
		} else {
			files = append(files, linkedingo.SendRenderContent{File: &linkedingo.SendFile{AssetURN: id, ByteSize: len(f.Data), MediaType: f.MediaType, Name: f.Name}})
		}
	}
	l.mu.Lock()
	state := l.chats[m.ConversationID].State
	l.mu.Unlock()
	if state == linkedingo.ConversationStatePending {
		state = linkedingo.ConversationStateAccepted // An answer accepts the request.
	} else {
		state = ""
	}
	res, err := l.site.SendMessage(ctx, linkedingo.NewURN(m.ConversationID), linkedingo.SendMessageBody{Text: m.Body}, files, uuid.NewString(), state)
	if err != nil {
		return "", err
	}
	id := res.Data.EntityURN
	if id.IsEmpty() {
		return "", errors.New("LinkedIn does not tell if the message left: look at LinkedIn before you send it again")
	}
	l.remember(m.ConversationID, id.String())
	return id.String(), nil
}

func (l *linkedIn) React(ctx context.Context, r connector.Reaction) error {
	if r.Remove {
		return l.site.RemoveReaction(ctx, linkedingo.NewURN(r.ExternalID), r.Emoji)
	}
	return l.site.SendReaction(ctx, linkedingo.NewURN(r.ExternalID), r.Emoji)
}

// Edit implements connector.Editor.
func (l *linkedIn) Edit(ctx context.Context, e connector.Edit) error {
	return l.site.EditMessage(ctx, linkedingo.NewURN(e.ExternalID), linkedingo.SendMessageBody{Text: e.Body})
}

// Delete implements connector.Editor.
func (l *linkedIn) Delete(ctx context.Context, _, externalID string) error {
	return l.site.RecallMessage(ctx, linkedingo.NewURN(externalID))
}

func (l *linkedIn) MarkRead(ctx context.Context, conversationID, _ string) error {
	l.mu.Lock()
	delete(l.unread, conversationID)
	l.mu.Unlock()
	_, err := l.site.MarkConversationRead(ctx, linkedingo.NewURN(conversationID))
	return err
}

func (l *linkedIn) Typing(ctx context.Context, conversationID string) error {
	return l.site.StartTyping(ctx, linkedingo.NewURN(conversationID))
}

func (l *linkedIn) Download(ctx context.Context, remote string) ([]byte, error) {
	if u, err := url.Parse(remote); err != nil || u.Scheme != "https" {
		return nil, errors.New("this file has no safe address")
	}
	b := limited{left: maxFile}
	if err := l.site.Download(ctx, &b, remote); err != nil {
		return nil, fmt.Errorf("LinkedIn does not give the file, maybe because its link is too old: %w", err)
	}
	return b.Bytes(), nil
}

// maxPhoto is more than the size of a photo of LinkedIn.
const maxPhoto = 2 << 20

// Photo implements connector.Photographer. The end of the address changes with
// the time, so the start of it is the version.
func (l *linkedIn) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	found, known := l.photos.Load(r.Address)
	address, _ := found.(string)
	if !known && r.Address != "" {
		return connector.Photo{}, errors.New("LinkedIn did not show this person since the start")
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Host, ".licdn.com") {
		return connector.Photo{}, nil
	}
	p := connector.Photo{Version: u.Path}
	if p.Version == r.Version {
		return p, nil
	}
	b := limited{left: maxPhoto}
	if err := l.site.Download(ctx, &b, address); err != nil {
		return connector.Photo{}, fmt.Errorf("LinkedIn does not give the photo: %w", err)
	}
	p.Data = b.Bytes()
	return p, nil
}

// limited is a buffer that refuses a file that is too large.
type limited struct {
	bytes.Buffer

	left int
}

func (b *limited) Write(p []byte) (int, error) {
	if b.left -= len(p); b.left < 0 {
		return 0, errors.New("the file is too large")
	}
	return b.Buffer.Write(p)
}

// Run implements connector.Connector. The library must not wait for the hub, so
// the events wait in a queue.
func (l *linkedIn) Run(ctx context.Context, sink connector.Sink) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	queue := make(chan linkedingo.DecoratedEventData, 4096)
	reload := make(chan struct{}, 1)
	again := func() {
		select {
		case reload <- struct{}{}:
		default:
		}
	}
	connected := make(chan struct{})
	var first sync.Once
	l.mu.Lock()
	l.handlers = linkedingo.Handlers{
		ClientConnection: func(context.Context, *linkedingo.ClientConnection) {
			first.Do(func() { close(connected) })
			again() // Some messages can arrive while the connection is closed.
		},
		TransientDisconnect: func(_ context.Context, err error) {
			select {
			case <-connected: // The library connects again.
			default:
				stop(fmt.Errorf("LinkedIn does not answer: %w", err))
			}
		},
		BadCredentials: func(_ context.Context, err error) {
			stop(fmt.Errorf("%w: LinkedIn closed the session, so connect it again (%w)", connector.ErrLogin, err))
		},
		DecoratedEvent: func(_ context.Context, e *linkedingo.DecoratedEvent) {
			data := e.Payload.Data
			if e.Topic.NthPrefixPart(2) == linkedingo.RealtimeEventTopicConversations && data.DecoratedConversation == nil {
				again()
				return
			}
			select {
			case queue <- data:
			default:
				stop(errors.New("too many events wait: connect again"))
			}
		},
	}
	l.mu.Unlock()
	if err := l.site.RealtimeConnect(ctx); err != nil {
		return err
	}
	defer l.site.RealtimeDisconnect()
	select {
	case <-connected:
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	old := make(chan []connector.Event)
	go l.history(ctx, reload, old, stop)
	for {
		var all []connector.Event
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case all = <-old:
			if err := l.save(); err != nil {
				return err
			}
		case data := <-queue:
			all = l.translate(data)
		}
		for _, e := range all {
			_ = connector.Deliver(ctx, sink, e)
		}
	}
}

// history reads the chats that changed and asks who reacted, with one request
// after the other.
func (l *linkedIn) history(ctx context.Context, reload <-chan struct{}, out chan<- []connector.Event, stop context.CancelCauseFunc) {
	for {
		var err error
		select {
		case <-reload:
			err = l.readChats(ctx, out)
		case m := <-l.asks:
			err = l.askWhoReacted(ctx, m, out)
		case <-ctx.Done():
			return
		}
		if err != nil {
			stop(err)
			return
		}
	}
}

// readChats reads the chats that changed. The hub ignores a message that it has.
func (l *linkedIn) readChats(ctx context.Context, out chan<- []connector.Event) error {
	list, err := l.site.GetConversationsBySyncToken(ctx)
	if err != nil {
		return err
	}
	for _, c := range list.Elements {
		l.keep(c)
	}
	l.once.Do(func() { close(l.ready) })
	for _, c := range list.Elements {
		if l.Before(c.LastActivityAt.Time) {
			continue
		}
		page, err := l.site.GetMessagesBefore(ctx, c.EntityURN, time.Now(), maxMessages)
		if err != nil {
			return err
		}
		var got []connector.Event
		if page != nil {
			all := page.Elements
			slices.SortStableFunc(all, func(a, b linkedingo.Message) int { return a.DeliveredAt.Compare(b.DeliveredAt.Time) })
			for _, m := range all {
				if m.Conversation = c; !l.Before(m.DeliveredAt.Time) {
					got = append(got, l.message(m, c.Read || !m.DeliveredAt.After(c.LastReadAt.Time))...)
					got = append(got, l.oldReactions(m)...)
				}
			}
		}
		if err := give(ctx, out, got); err != nil {
			return err
		}
		if err := pause(ctx); err != nil {
			return err
		}
	}
	return nil
}

func give(ctx context.Context, out chan<- []connector.Event, all []connector.Event) error {
	select {
	case out <- all:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// pause waits as a person does between two reads.
func pause(ctx context.Context) error {
	select {
	case <-time.After(readWait + rand.N(readWait+1)): //nolint:gosec // This is not a secret.
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *linkedIn) remember(chat, message string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.of[message], l.last[chat] = chat, message
}

// Older implements connector.Historian.
func (l *linkedIn) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	l.mu.Lock()
	c, ok := l.chats[conversationID]
	last := l.last[conversationID]
	l.mu.Unlock()
	if !ok {
		return out, errors.New("this chat is not in the last chats of LinkedIn")
	}
	page, err := l.site.GetMessagesBefore(ctx, c.EntityURN, before.At, maxMessages)
	if err != nil || page == nil || len(page.Elements) == 0 {
		return out, err
	}
	all := page.Elements
	slices.SortStableFunc(all, func(a, b linkedingo.Message) int { return a.DeliveredAt.Compare(b.DeliveredAt.Time) })
	for _, m := range all {
		m.Conversation = c
		out.Events = append(out.Events, l.message(m, true)...)
		out.Events = append(out.Events, l.oldReactions(m)...)
	}
	if last != "" { // An old message is not the last one of the chat.
		l.remember(conversationID, last)
	}
	out.Next = &connector.Place{ID: all[0].EntityURN.String(), At: all[0].DeliveredAt.Time}
	return out, nil
}

// keep stores a chat, and tells if the owner read it now in a different app.
func (l *linkedIn) keep(c linkedingo.Conversation) bool {
	id := c.EntityURN.String()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(c.ConversationParticipants) > 0 {
		l.chats[id] = c
		if conv := l.conversation(c); conv.Peer != nil {
			l.people[conv.Peer.Address] = id
		}
	}
	was := l.unread[id]
	l.unread[id] = !c.Read
	return was && c.Read
}

func (l *linkedIn) contact(p linkedingo.MessagingParticipant) connector.Contact {
	t, name := p.ParticipantType, ""
	switch {
	case t.Member != nil:
		name = strings.TrimSpace(t.Member.FirstName.Text + " " + t.Member.LastName.Text)
		photo := ""
		if v := t.Member.ProfilePicture; v != nil {
			photo = v.GetLargestArtifactURL()
		}
		l.photos.Store(p.EntityURN.ID(), photo)
	case t.Organization != nil:
		name = t.Organization.Name.Text
	case t.Custom != nil:
		name = t.Custom.Name.Text
	case t.Agent != nil:
		name = t.Agent.Name.Text
	}
	return connector.Contact{Address: p.EntityURN.ID(), Name: cmp.Or(name, "LinkedIn member")}
}

func (l *linkedIn) conversation(c linkedingo.Conversation) connector.Conversation {
	out := connector.Conversation{ID: c.EntityURN.String()}
	for _, p := range c.ConversationParticipants {
		if p.EntityURN.ID() != l.me {
			out.Members = append(out.Members, l.contact(p))
		}
	}
	if !c.GroupChat && len(out.Members) > 0 {
		out.Peer, out.Members = &out.Members[0], nil
	} else {
		out.Title = cmp.Or(c.Title, "LinkedIn group")
	}
	return out
}

func (l *linkedIn) translate(d linkedingo.DecoratedEventData) []connector.Event {
	chatOf := func(m linkedingo.Message) string {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.of[m.EntityURN.String()]
	}
	switch {
	case d.DecoratedMessage != nil:
		return l.message(d.DecoratedMessage.Result, false)
	case d.DecoratedConversation != nil:
		c := d.DecoratedConversation.Result
		if !l.keep(c) {
			return nil
		}
		l.mu.Lock()
		last := l.last[c.EntityURN.String()]
		l.mu.Unlock()
		if last != "" {
			return []connector.Event{connector.MessagesRead{ConversationID: c.EntityURN.String(), ExternalID: last, ByOwner: true, At: time.Now()}}
		}
	case d.DecoratedTypingIndicator != nil:
		if r := d.DecoratedTypingIndicator.Result; r.TypingParticipant.EntityURN.ID() != l.me {
			return []connector.Event{connector.Typing{ConversationID: r.Conversation.EntityURN.String(), From: l.contact(r.TypingParticipant)}}
		}
	case d.DecoratedSeenReceipt != nil:
		r := d.DecoratedSeenReceipt.Result
		if chat := chatOf(r.Message); chat != "" {
			from := l.contact(r.SeenByParticipant)
			return []connector.Event{connector.MessagesRead{
				ConversationID: chat, ExternalID: r.Message.EntityURN.String(), From: &from, ByOwner: r.SeenByParticipant.EntityURN.ID() == l.me, At: r.SeenAt.Time,
			}}
		}
	case d.DecoratedReactionSummary != nil:
		r := d.DecoratedReactionSummary.Result
		if chat := chatOf(r.Message); chat != "" {
			e := connector.ReactionChanged{ConversationID: chat, ExternalID: r.Message.EntityURN.String(), Emoji: r.ReactionSummary.Emoji, Removed: !r.ReactionAdded, At: time.Now()}
			if r.Actor.EntityURN.ID() != l.me {
				from := l.contact(r.Actor)
				e.From = &from
			}
			return []connector.Event{e}
		}
	}
	return nil
}

// oldReactions gives the reactions that a message has already. LinkedIn gives
// their number, which is enough in a chat of two people. In a group, history
// asks for the people later.
func (l *linkedIn) oldReactions(m linkedingo.Message) []connector.Event {
	if len(m.ReactionSummaries) == 0 {
		return nil
	}
	peer := l.conversation(m.Conversation).Peer
	var out []connector.Event
	for _, r := range m.ReactionSummaries {
		if r.ViewerReacted {
			out = append(out, oldReaction(m, r, nil))
		}
		if peer != nil && others(r) > 0 {
			out = append(out, oldReaction(m, r, peer))
		}
	}
	if peer == nil {
		select {
		case l.asks <- m:
		default: // The next read of the chat asks again.
		}
	}
	return append(out, reactionsCounted(m))
}

// askWhoReacted gives the people of the reactions in a group, if their numbers
// changed since the last answer. After a problem, the hub has only the numbers,
// and Tutti asks nothing more until the next read of the chats.
func (l *linkedIn) askWhoReacted(ctx context.Context, m linkedingo.Message, out chan<- []connector.Event) error {
	counted := reactionsCounted(m)
	if last, ok := l.counted.Load(counted.ExternalID); ok && maps.Equal(last.(map[string]int), counted.Counts) {
		return nil
	}
	var got []connector.Event
	for _, r := range m.ReactionSummaries {
		if others(r) == 0 {
			continue
		}
		people, err := l.site.GetReactors(ctx, m.EntityURN, r.Emoji)
		if err != nil {
			l.forgetAsks()
			return nil
		}
		for _, p := range people.Elements {
			if p.EntityURN.ID() != l.me {
				from := l.contact(p)
				got = append(got, oldReaction(m, r, &from))
			}
		}
		if err := pause(ctx); err != nil {
			return err
		}
	}
	if len(got) == 0 {
		return nil
	}
	l.counted.Store(counted.ExternalID, counted.Counts)
	return give(ctx, out, append(got, counted))
}

func (l *linkedIn) forgetAsks() {
	for {
		select {
		case <-l.asks:
		default:
			return
		}
	}
}

// others is the number of people of a reaction without the owner.
func others(r linkedingo.ReactionSummary) int {
	if r.ViewerReacted {
		return r.Count - 1
	}
	return r.Count
}

func oldReaction(m linkedingo.Message, r linkedingo.ReactionSummary, from *connector.Contact) connector.ReactionChanged {
	return connector.ReactionChanged{
		ConversationID: m.Conversation.EntityURN.String(), ExternalID: m.EntityURN.String(), From: from, Emoji: r.Emoji, At: time.UnixMilli(r.FirstReactedAt),
	}
}

func reactionsCounted(m linkedingo.Message) connector.ReactionsCounted {
	counts := map[string]int{}
	for _, r := range m.ReactionSummaries {
		counts[r.Emoji] = r.Count
	}
	return connector.ReactionsCounted{ConversationID: m.Conversation.EntityURN.String(), ExternalID: m.EntityURN.String(), Counts: counts}
}

func (l *linkedIn) message(m linkedingo.Message, seen bool) []connector.Event {
	c := m.Conversation
	id, chat := m.EntityURN.String(), c.EntityURN.String()
	if m.EntityURN.IsEmpty() || c.EntityURN.IsEmpty() {
		return nil
	}
	l.mu.Lock()
	if known, ok := l.chats[chat]; ok && len(c.ConversationParticipants) == 0 {
		c = known
	}
	l.mu.Unlock()
	body, files, question := content(m)
	switch m.MessageBodyRenderFormat {
	case linkedingo.MessageBodyRenderFormatSystem: // For example "Alice left the group".
		return nil
	case linkedingo.MessageBodyRenderFormatRecalled:
		return []connector.Event{connector.MessageDeleted{ConversationID: chat, ExternalID: id, At: time.Now()}}
	}
	l.remember(chat, id)
	e := connector.MessageReceived{
		Conversation: l.conversation(c), ExternalID: id, Body: body, Files: files, ReplyTo: question, At: m.DeliveredAt.Time, Seen: seen,
	}
	if m.Sender.EntityURN.ID() != l.me {
		from := l.contact(m.Sender)
		e.Sender = &from
		if e.Conversation.Peer == nil && len(e.Conversation.Members) == 0 {
			e.Conversation.Members, e.Conversation.Partial = []connector.Contact{from}, true
		}
	}
	out := []connector.Event{e}
	if m.MessageBodyRenderFormat == linkedingo.MessageBodyRenderFormatEdited {
		// The hub ignores the first event if it has the message.
		out = append(out, connector.MessageEdited{ConversationID: chat, ExternalID: id, Body: body, At: time.Now()})
	}
	return out
}

func content(m linkedingo.Message) (text string, files []connector.File, question string) {
	var lines []string
	line := func(s string) {
		if s != "" {
			lines = append(lines, s)
		}
	}
	line(m.Subject)
	line(m.Body.Text)
	file := func(f connector.File) {
		if f.Remote == "" {
			line("[A file that is only on LinkedIn]")
			return
		}
		files = append(files, f)
	}
	for _, r := range m.RenderContent {
		switch {
		case r.RepliedMessageContent != nil:
			question = r.RepliedMessageContent.OriginalMessage.EntityURN.String()
		case r.File != nil:
			file(connector.File{
				Name: cmp.Or(r.File.Name, "file"), MediaType: cmp.Or(r.File.MediaType, "application/octet-stream"), Size: int64(r.File.ByteSize), Remote: r.File.URL,
			})
		case r.VectorImage != nil:
			file(connector.File{Name: "picture.jpg", MediaType: "image/jpeg", Remote: r.VectorImage.GetLargestArtifactURL()})
		case r.Audio != nil:
			file(connector.File{Name: "sound.m4a", MediaType: "audio/mp4", Voice: true, Duration: r.Audio.Duration.Duration, Remote: r.Audio.URL})
		case r.ExternalMedia != nil:
			file(connector.File{Name: "animation.gif", MediaType: "image/gif", Remote: r.ExternalMedia.Media.URL})
		case r.Video != nil:
			f := connector.File{Name: "video.mp4", MediaType: "video/mp4", Duration: r.Video.Duration.Duration}
			for _, s := range r.Video.ProgressiveStreams {
				if len(s.StreamingLocations) > 0 && int64(s.Size) >= f.Size {
					f.Remote, f.Size, f.MediaType = s.StreamingLocations[0].URL, int64(s.Size), cmp.Or(s.MediaType, f.MediaType)
				}
			}
			file(f)
		case r.ForwardedMessage != nil:
			line(r.ForwardedMessage.ForwardedBody.Text)
		case r.HostURNData != nil && !r.HostURNData.HostURN.IsEmpty():
			line("https://www.linkedin.com/feed/update/" + r.HostURNData.HostURN.String())
		}
	}
	text = strings.Join(lines, "\n")
	if text == "" && len(files) == 0 {
		text = "[This message is only on LinkedIn]"
	}
	return text, files, question
}
