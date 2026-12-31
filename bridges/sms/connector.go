package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"slices"
	"strings"
	"sync"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/util"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

const (
	maxChats    = 25  // Chats that Tutti reads at the start.
	longChats   = 200 // The same, when the user wants older messages.
	maxMessages = 50  // Messages of each one.
)

// sendWait is how long the phone has to send a message.
var sendWait = time.Minute

// phone is the part of the library that the connector uses. A test replaces it.
type phone interface {
	SetEventHandler(h libgm.EventHandler)
	Connect(ctx context.Context) error
	Disconnect()
	ListConversations(ctx context.Context, r *gmproto.ListConversationsRequest) (*gmproto.ListConversationsResponse, error)
	GetConversation(ctx context.Context, id string) (*gmproto.Conversation, error)
	GetOrCreateConversation(ctx context.Context, r *gmproto.GetOrCreateConversationRequest) (*gmproto.GetOrCreateConversationResponse, error)
	FetchMessages(ctx context.Context, id string, count int64, cursor *gmproto.Cursor) (*gmproto.ListMessagesResponse, error)
	SendMessage(ctx context.Context, r *gmproto.SendMessageRequest) (*gmproto.SendMessageResponse, error)
	SendReaction(ctx context.Context, r *gmproto.SendReactionRequest) (*gmproto.SendReactionResponse, error)
	MarkRead(ctx context.Context, conversation, message string) error
	SetTyping(ctx context.Context, conversation string, typing bool, sim *gmproto.SIMPayload) error
	UploadMedia(ctx context.Context, data []byte, name, mediaType string) (*gmproto.MediaContent, error)
	DownloadMedia(ctx context.Context, id string, key []byte) (io.ReadCloser, error)
	GetParticipantThumbnail(ctx context.Context, ids ...string) (*gmproto.GetThumbnailResponse, error)
}

// result is the end of one send.
type result struct {
	id  string
	err error
}

// known is what the hub knows about a message.
type known struct {
	reactions              map[string]bool // The person and the emoji.
	unnamed                bool            // The phone does not know a person of the reactions.
	arrived, read, deleted bool
}

type sms struct {
	connector.Period

	phone phone
	save  func() error
	// saveEvery is the time between two copies of the login.
	saveEvery time.Duration

	reading sync.Mutex // Held while one message changes its known state.

	mu       sync.Mutex
	chats    map[string]*gmproto.Conversation
	messages map[string]*known
	waiting  map[string]chan result // By the temporary ID.
	unread   map[string]bool

	// connected is closed when the first connection is ready.
	connected   chan struct{}
	online      sync.Once
	connectWait time.Duration
}

var (
	_ connector.Connector = (*sms)(nil)
	_ connector.Historian = (*sms)(nil)
)

func newConnector(p phone) *sms {
	return &sms{
		phone: p, save: func() error { return nil }, chats: map[string]*gmproto.Conversation{},
		saveEvery: saveEvery, messages: map[string]*known{}, waiting: map[string]chan result{}, unread: map[string]bool{},
		connected: make(chan struct{}), connectWait: 10 * time.Second,
	}
}

// ready waits a short time for the first connection. The hub can give a
// message to the bridge before the phone answered.
func (s *sms) ready(ctx context.Context) error {
	select {
	case <-s.connected:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(s.connectWait):
		return errors.New("the phone is not connected: the message did not leave")
	}
}

func (*sms) Network() string { return "sms" }

// Capabilities are the same as in bridge.Known.
func (*sms) Capabilities() connector.Capabilities { return bridge.Capabilities("sms") }

func (*sms) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }
func (*sms) AnswerCall(context.Context, string) error        { return connector.ErrUnsupported }
func (*sms) EndCall(context.Context, string) error           { return connector.ErrUnsupported }

func (s *sms) chat(ctx context.Context, id string) (*gmproto.Conversation, error) {
	s.mu.Lock()
	c := s.chats[id]
	s.mu.Unlock()
	if c != nil {
		return c, nil
	}
	c, err := s.phone.GetConversation(ctx, id)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, errors.New("the phone does not have this conversation")
	}
	s.keep(c)
	return c, nil
}

func (s *sms) keep(c *gmproto.Conversation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chats[c.GetConversationID()] = c
}

func sim(c *gmproto.Conversation) *gmproto.SIMPayload {
	return c.GetSimCard().GetSIMData().GetSIMPayload()
}

func contact(p *gmproto.Participant) connector.Contact {
	number := p.GetID().GetNumber()
	c := connector.Contact{Address: cmp.Or(number, p.GetID().GetParticipantID()), Name: cmp.Or(p.GetFullName(), p.GetFirstName(), p.GetFormattedNumber(), number, "Unknown")}
	if strings.HasPrefix(number, "+") {
		c.Phone = number
	}
	return c
}

func conversation(c *gmproto.Conversation) connector.Conversation {
	out := connector.Conversation{ID: c.GetConversationID()}
	for _, p := range c.GetParticipants() {
		if !p.GetIsMe() {
			out.Members = append(out.Members, contact(p))
		}
	}
	if !c.GetIsGroupChat() && len(out.Members) > 0 {
		out.Peer, out.Members = &out.Members[0], nil
	} else {
		out.Title = cmp.Or(c.GetName(), "SMS group")
	}
	return out
}

func (s *sms) open(ctx context.Context, title string, addresses []string) (string, error) {
	r := &gmproto.GetOrCreateConversationRequest{}
	for _, a := range addresses {
		// 7 is what the app sends for a number that the user typed.
		r.Numbers = append(r.Numbers, &gmproto.ContactNumber{MysteriousInt: 7, Number: a, Number2: a})
	}
	res, err := s.phone.GetOrCreateConversation(ctx, r)
	if err == nil && res.GetStatus() == gmproto.GetOrCreateConversationResponse_CREATE_RCS {
		yes := true
		r.RCSGroupName, r.CreateRCSGroup = &title, &yes
		res, err = s.phone.GetOrCreateConversation(ctx, r)
	}
	if err != nil {
		return "", err
	}
	if res.GetConversation() == nil {
		return "", errors.New("the phone did not open the conversation")
	}
	s.keep(res.GetConversation())
	return res.GetConversation().GetConversationID(), nil
}

func (s *sms) OpenDirect(ctx context.Context, address string) (string, error) {
	return s.open(ctx, "", []string{address})
}

// FindNumber implements connector.Finder. Each number can get an SMS.
func (*sms) FindNumber(_ context.Context, phone string) (connector.Contact, error) { //nolint:unparam // The interface has the error.
	return connector.Contact{Address: phone, Phone: phone}, nil
}

func (s *sms) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	return s.open(ctx, title, addresses)
}

// Send waits until the phone sent the message. The answer to the request tells
// only that the phone accepted it.
func (s *sms) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	if err := s.ready(ctx); err != nil {
		return "", err
	}
	c, err := s.chat(ctx, m.ConversationID)
	if err != nil {
		return "", err
	}
	info := &gmproto.MessageInfo{Data: &gmproto.MessageInfo_MessageContent{MessageContent: &gmproto.MessageContent{Content: m.Body}}}
	if len(m.Files) > 0 {
		f := m.Files[0]
		media, err := s.phone.UploadMedia(ctx, f.Data, f.Name, f.MediaType)
		if err != nil {
			return "", err
		}
		info.Data = &gmproto.MessageInfo_MediaContent{MediaContent: media}
	}
	id := util.GenerateTmpID()
	end := make(chan result, 1)
	s.mu.Lock()
	s.waiting[id] = end
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.waiting, id)
		s.mu.Unlock()
	}()
	res, err := s.phone.SendMessage(ctx, &gmproto.SendMessageRequest{
		ConversationID: m.ConversationID, SIMPayload: sim(c), TmpID: id,
		MessagePayload: &gmproto.MessagePayload{
			TmpID: id, TmpID2: id, ConversationID: m.ConversationID, ParticipantID: c.GetDefaultOutgoingID(), MessageInfo: []*gmproto.MessageInfo{info},
		},
	})
	if err != nil {
		return "", err
	}
	if res.GetStatus() != gmproto.SendMessageResponse_SUCCESS {
		return "", fmt.Errorf("the phone refused the message: %s", res.GetStatus())
	}
	select {
	case r := <-end:
		return r.id, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(sendWait):
		return "", errors.New("the phone does not tell if the message left: look at the phone before you send it again")
	}
}

func (s *sms) React(ctx context.Context, r connector.Reaction) error {
	c, err := s.chat(ctx, r.ConversationID)
	if err != nil {
		return err
	}
	action := gmproto.SendReactionRequest_ADD
	switch {
	case r.Remove:
		action = gmproto.SendReactionRequest_REMOVE
	case s.reacted(c, r.ExternalID):
		action = gmproto.SendReactionRequest_SWITCH
	}
	res, err := s.phone.SendReaction(ctx, &gmproto.SendReactionRequest{
		MessageID: r.ExternalID, ReactionData: gmproto.MakeReactionData(r.Emoji), Action: action, SIMPayload: sim(c),
	})
	if err == nil && !res.GetSuccess() {
		return errors.New("the phone refused the reaction")
	}
	return err
}

// reacted tells if the owner has a reaction on a message.
func (s *sms) reacted(c *gmproto.Conversation, messageID string) bool {
	s.reading.Lock()
	defer s.reading.Unlock()
	s.mu.Lock()
	k := s.messages[messageID]
	s.mu.Unlock()
	if k == nil {
		return false
	}
	for key := range k.reactions {
		who, _, _ := strings.Cut(key, " ")
		if slices.ContainsFunc(c.GetParticipants(), func(p *gmproto.Participant) bool {
			return p.GetIsMe() && p.GetID().GetParticipantID() == who
		}) {
			return true
		}
	}
	return false
}

func (s *sms) MarkRead(ctx context.Context, conversationID, externalID string) error {
	s.mu.Lock()
	delete(s.unread, conversationID)
	s.mu.Unlock()
	return s.phone.MarkRead(ctx, conversationID, externalID)
}

func (s *sms) Typing(ctx context.Context, conversationID string) error {
	c, err := s.chat(ctx, conversationID)
	if err != nil {
		return err
	}
	return s.phone.SetTyping(ctx, conversationID, true, sim(c))
}

func (s *sms) Download(ctx context.Context, remote string) ([]byte, error) {
	id, key, _ := strings.Cut(remote, " ")
	secret, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil {
		return nil, err
	}
	r, err := s.phone.DownloadMedia(ctx, id, secret)
	if err != nil {
		return nil, err
	}
	defer r.Close() //nolint:errcheck // Nothing is left to read.
	var b bytes.Buffer
	_, err = io.Copy(&b, io.LimitReader(r, 100<<20))
	return b.Bytes(), err
}

// Photo implements connector.Photographer. It is the photo that the address book
// of the phone has.
func (s *sms) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	id := ""
	s.mu.Lock()
	for _, c := range s.chats {
		for _, p := range c.GetParticipants() {
			if r.Address != "" && contact(p).Address == r.Address {
				id = p.GetID().GetParticipantID()
			}
		}
	}
	s.mu.Unlock()
	switch {
	case r.Address == "": // A group has no photo.
		return connector.Photo{}, nil
	case id == "": // The list of the chats is not here yet, or the chat is old.
		return connector.Photo{}, errors.New("the phone did not show this person since the start")
	}
	res, err := s.phone.GetParticipantThumbnail(ctx, id)
	if err != nil {
		return connector.Photo{}, err
	}
	for _, x := range res.GetThumbnail() {
		if x.GetIdentifier() == id {
			return connector.NewPhoto(x.GetData().GetImageBuffer(), r), nil
		}
	}
	return connector.Photo{}, nil
}

// Run implements connector.Connector. The library must not wait for the hub, so
// the events wait in a queue.
func (s *sms) Run(ctx context.Context, sink connector.Sink) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	queue := make(chan any, 4096)
	s.phone.SetEventHandler(func(e any) {
		if err := problem(e); err != nil {
			stop(err)
			return
		}
		// The loop below can wait for the hub, and the hub can wait for this
		// send. So the end of a send does not wait in the queue.
		if m, ok := e.(*libgm.WrappedMessage); ok {
			_, _ = s.finish(m.Message) // The loop reads the result when it shows the message.
		}
		select {
		case queue <- e:
		default:
			stop(errors.New("too many events wait: connect again"))
		}
	})
	if err := s.phone.Connect(ctx); err != nil {
		if errors.Is(err, events.ErrInvalidCredentials) || errors.Is(err, events.ErrRequestedEntityNotFound) {
			return fmt.Errorf("%w: pair the phone again", connector.ErrLogin)
		}
		return err
	}
	defer s.phone.Disconnect()
	s.online.Do(func() { close(s.connected) })
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	give := func(all []connector.Event) {
		for _, e := range all {
			_ = connector.Deliver(ctx, sink, e)
		}
	}
	history := make(chan page)
	go s.old(ctx, history, stop)
	tick := time.NewTicker(s.saveEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if err := s.save(); err != nil {
				return err
			}
		case <-ctx.Done():
			return context.Cause(ctx)
		case p := <-history:
			for i, m := range p.messages {
				// The phone tells only that the chat has new messages, not how many.
				give(s.message(ctx, m, from{history: true, seen: !p.unread || i < len(p.messages)-1}))
			}
		case raw := <-queue:
			if _, ok := raw.(*events.AuthTokenRefreshed); ok {
				if err := s.save(); err != nil {
					return err
				}
				continue
			}
			give(s.translate(ctx, raw))
		}
	}
}

func problem(raw any) error {
	switch e := raw.(type) {
	case *gmproto.RevokePairData, *events.GaiaLoggedOut:
		return fmt.Errorf("%w: the phone removed this device, so pair it again", connector.ErrLogin)
	case *events.ListenFatalError:
		if errors.Is(e.Error, events.ErrInvalidCredentials) || errors.Is(e.Error, events.ErrRequestedEntityNotFound) {
			return fmt.Errorf("%w: pair the phone again", connector.ErrLogin)
		}
		return e.Error
	case *events.PingFailed:
		if errors.Is(e.Error, events.ErrRequestedEntityNotFound) {
			return fmt.Errorf("%w: the phone removed this device, so pair it again", connector.ErrLogin)
		}
	}
	return nil
}

// page is the last messages of one chat, the oldest first.
type page struct {
	messages []*gmproto.Message
	unread   bool
}

// old reads the last messages of the last chats. The hub ignores a message that
// it has.
func (s *sms) old(ctx context.Context, out chan<- page, stop context.CancelCauseFunc) {
	list, err := s.phone.ListConversations(ctx, &gmproto.ListConversationsRequest{Count: int64(s.Limit(maxChats, longChats)), Folder: gmproto.ListConversationsRequest_INBOX})
	if err != nil {
		stop(err)
		return
	}
	for _, c := range list.GetConversations() {
		s.keep(c)
		s.readState(c)
		if s.Before(time.UnixMicro(c.GetLastMessageTimestamp())) {
			continue
		}
		res, err := s.phone.FetchMessages(ctx, c.GetConversationID(), maxMessages, nil)
		if err != nil {
			stop(err)
			return
		}
		all := slices.DeleteFunc(res.GetMessages(), func(m *gmproto.Message) bool { return s.Before(time.UnixMicro(m.GetTimestamp())) })
		oldestFirst(all)
		select {
		case out <- page{all, c.GetUnread()}:
		case <-ctx.Done():
			return
		}
	}
}

func oldestFirst(all []*gmproto.Message) {
	slices.SortFunc(all, func(a, b *gmproto.Message) int { return cmp.Compare(a.GetTimestamp(), b.GetTimestamp()) })
}

// Older implements connector.Historian.
func (s *sms) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	var cursor *gmproto.Cursor
	if before.ID != "" {
		cursor = &gmproto.Cursor{LastItemID: before.ID, LastItemTimestamp: before.At.UnixMilli()}
	}
	res, err := s.phone.FetchMessages(ctx, conversationID, maxMessages, cursor)
	if err != nil {
		return out, err
	}
	// The phone can give the message of the cursor again.
	all := slices.DeleteFunc(res.GetMessages(), func(m *gmproto.Message) bool {
		return m.GetMessageID() == before.ID || time.UnixMicro(m.GetTimestamp()).After(before.At)
	})
	if len(all) == 0 {
		return out, nil
	}
	oldestFirst(all)
	for _, m := range all {
		out.Events = append(out.Events, s.message(ctx, m, from{history: true, seen: true, again: true})...)
	}
	out.Next = &connector.Place{ID: all[0].GetMessageID(), At: time.UnixMicro(all[0].GetTimestamp())}
	return out, nil
}

// readState stores if a chat has new messages, and tells if the owner read them now.
func (s *sms) readState(c *gmproto.Conversation) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.unread[c.GetConversationID()]
	s.unread[c.GetConversationID()] = c.GetUnread()
	return was && !c.GetUnread()
}

func (s *sms) translate(ctx context.Context, raw any) []connector.Event {
	switch e := raw.(type) {
	case *libgm.WrappedMessage:
		return s.message(ctx, e.Message, from{})
	case *gmproto.Conversation:
		s.keep(e)
		if s.readState(e) {
			return []connector.Event{connector.MessagesRead{ConversationID: e.GetConversationID(), ExternalID: e.GetLatestMessageID(), ByOwner: true, At: time.Now()}}
		}
	case *gmproto.TypingData:
		if e.GetType() != gmproto.TypingTypes_STARTED_TYPING {
			return nil
		}
		c, err := s.chat(ctx, e.GetConversationID())
		if err != nil {
			return nil
		}
		for _, p := range c.GetParticipants() {
			if p.GetID().GetNumber() == e.GetUser().GetNumber() {
				return []connector.Event{connector.Typing{ConversationID: e.GetConversationID(), From: contact(p)}}
			}
		}
	}
	return nil
}

// outcome tells if a message left the phone, or why not.
func outcome(m *gmproto.Message) (ended bool, err error) {
	status := m.GetMessageStatus()
	name := status.GetStatus().String()
	switch {
	case strings.Contains(name, "FAILED") || status.GetStatus() == gmproto.MessageStatusType_OUTGOING_CANCELED || status.GetStatus() == gmproto.MessageStatusType_OUTGOING_RESTRICTED:
		return true, fmt.Errorf("the phone did not send the message: %s", cmp.Or(status.GetErrMsg(), status.GetStatusText(), name))
	case status.GetStatus() == gmproto.MessageStatusType_OUTGOING_COMPLETE, status.GetStatus() == gmproto.MessageStatusType_OUTGOING_DELIVERED,
		status.GetStatus() == gmproto.MessageStatusType_OUTGOING_DISPLAYED, status.GetStatus() == gmproto.MessageStatusType_OUTGOING_NOT_DELIVERED_YET:
		return true, nil
	}
	return false, nil
}

// finish gives the end of a send to the Send that waits for it. It tells if
// the message left the phone, or why not.
func (s *sms) finish(m *gmproto.Message) (ended bool, err error) {
	s.mu.Lock()
	wait := s.waiting[m.GetTmpID()]
	s.mu.Unlock()
	ended, err = outcome(m)
	if wait != nil && ended {
		select {
		case wait <- result{m.GetMessageID(), err}:
		default:
		}
	}
	return ended, err
}

// from tells where a message comes from.
type from struct {
	history, seen bool
	// again gives also what the hub has. The hub can lose a page of old
	// messages, and then it asks for the same page again.
	again bool
}

func (s *sms) message(ctx context.Context, m *gmproto.Message, f from) []connector.Event {
	// Older and Run can read the same message at the same time.
	s.reading.Lock()
	defer s.reading.Unlock()
	status := m.GetMessageStatus().GetStatus()
	mine := status > 0 && status < 100
	s.mu.Lock()
	k := s.messages[m.GetMessageID()]
	s.mu.Unlock()
	var out []connector.Event
	conv, id := m.GetConversationID(), m.GetMessageID()
	if mine {
		ended, err := s.finish(m)
		if !ended || err != nil {
			return nil // The hub shows its own message until then.
		}
	}
	if status == gmproto.MessageStatusType_MESSAGE_DELETED || status == gmproto.MessageStatusType_INCOMING_DELETED {
		if k == nil || k.deleted {
			return nil
		}
		k.deleted = true
		return []connector.Event{connector.MessageDeleted{ConversationID: conv, ExternalID: id, At: time.Now()}}
	}
	if !mine && (status < 100 || status >= 200) {
		return nil // For example "Alice joined the group".
	}
	c, err := s.chat(ctx, conv)
	if err != nil {
		return nil
	}
	people := map[string]*gmproto.Participant{}
	for _, p := range c.GetParticipants() {
		people[p.GetID().GetParticipantID()] = p
	}
	if k == nil || f.again {
		e := connector.MessageReceived{Conversation: conversation(c), ExternalID: id, At: time.UnixMicro(m.GetTimestamp()), Seen: f.seen, ReplyTo: m.GetReplyMessage().GetMessageID()}
		var complete bool
		e.Body, e.Files, complete = content(m)
		if !complete {
			return nil // An event with the file comes later.
		}
		if !mine {
			p := cmp.Or(m.GetSenderParticipant(), people[m.GetParticipantID()])
			if p == nil && e.Conversation.Peer == nil {
				return nil
			}
			from := e.Conversation.Peer
			if p != nil {
				x := contact(p)
				from = &x
			}
			e.Sender = from
		}
		if k == nil {
			k = &known{reactions: map[string]bool{}}
			s.mu.Lock()
			s.messages[id] = k
			s.mu.Unlock()
		}
		out = append(out, e)
	}
	// The phone does not tell the time, so an old message has no arrival.
	if status == gmproto.MessageStatusType_OUTGOING_DELIVERED && !f.history && !k.arrived {
		k.arrived = true
		out = append(out, connector.MessagesArrived{ConversationID: conv, ExternalID: id, Only: true, At: time.Now()})
	}
	if mine && status == gmproto.MessageStatusType_OUTGOING_DISPLAYED && !k.read {
		k.read = true
		out = append(out, connector.MessagesRead{ConversationID: conv, ExternalID: id, At: time.Now()})
	}
	return append(out, k.changes(m, people, f)...)
}

// changes compares the reactions of a message with the ones that the hub has.
func (k *known) changes(m *gmproto.Message, people map[string]*gmproto.Participant, f from) []connector.Event {
	var out []connector.Event
	at := time.Now()
	if f.history { // The phone does not tell the time of a reaction.
		at = time.UnixMicro(m.GetTimestamp())
	}
	now := map[string]bool{}
	give := func(key string, removed bool) {
		who, emoji, _ := strings.Cut(key, " ")
		e := connector.ReactionChanged{ConversationID: m.GetConversationID(), ExternalID: m.GetMessageID(), Emoji: emoji, Removed: removed, At: at}
		p := people[who]
		if p == nil {
			return
		}
		if !p.GetIsMe() {
			from := contact(p)
			e.From = &from
		}
		out = append(out, e)
	}
	counts, unnamed := map[string]int{}, false
	var added []string
	for _, r := range m.GetReactions() {
		emoji := cmp.Or(r.GetData().GetUnicode(), r.GetData().GetType().Unicode())
		if emoji == "" {
			continue
		}
		for _, who := range r.GetParticipantIDs() {
			counts[emoji]++
			unnamed = unnamed || people[who] == nil // For example a person who left the group.
			key := who + " " + emoji
			if now[key] = true; !k.reactions[key] || f.again {
				added = append(added, key)
			}
		}
	}
	// The end of the last reaction of a person comes before the new one.
	for key := range k.reactions {
		if !now[key] {
			give(key, true)
		}
	}
	for _, key := range added {
		give(key, false)
	}
	if unnamed || k.unnamed {
		out = append(out, connector.ReactionsCounted{ConversationID: m.GetConversationID(), ExternalID: m.GetMessageID(), Counts: counts})
	}
	k.reactions, k.unnamed = now, unnamed
	return out
}

// content returns the text and the files. It is not complete while the phone
// still downloads a file.
func content(m *gmproto.Message) (text string, files []connector.File, complete bool) {
	var lines []string
	if m.GetSubject() != "" {
		lines = append(lines, m.GetSubject())
	}
	for _, part := range m.GetMessageInfo() {
		if t := part.GetMessageContent().GetContent(); t != "" {
			lines = append(lines, t)
		}
		f := part.GetMediaContent()
		if f == nil {
			continue
		}
		if f.GetMediaID() == "" {
			if s := m.GetMessageStatus().GetStatus(); s >= gmproto.MessageStatusType_INCOMING_YET_TO_MANUAL_DOWNLOAD && s <= gmproto.MessageStatusType_INCOMING_AUTO_DOWNLOADING {
				return "", nil, false
			}
			lines = append(lines, "[A file that is only on the phone]")
			continue
		}
		files = append(files, connector.File{
			Name: cmp.Or(f.GetMediaName(), "file"+extension(f.GetMimeType())), MediaType: cmp.Or(f.GetMimeType(), "application/octet-stream"), Size: f.GetSize(),
			Remote: f.GetMediaID() + " " + base64.RawURLEncoding.EncodeToString(f.GetDecryptionKey()),
		})
	}
	text = strings.Join(lines, "\n")
	if text == "" && len(files) == 0 {
		text = "[This message is only on the phone]"
	}
	return text, files, true
}

func extension(mediaType string) string {
	all, err := mime.ExtensionsByType(mediaType)
	if err != nil || len(all) == 0 {
		return ""
	}
	return all[0]
}
