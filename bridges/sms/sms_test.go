package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

// A closed port, so that no test speaks to Google.
func TestMain(m *testing.M) {
	var err error
	if settings, err = settings.WithProxy("http://127.0.0.1:1"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// fakePhone is a phone that shows each message that it sends.
type fakePhone struct {
	mu        sync.Mutex
	handler   libgm.EventHandler
	n         int
	chats     map[string]*gmproto.Conversation
	messages  map[string]*gmproto.Message
	files     map[string][]byte
	history   []*gmproto.Message
	status    gmproto.MessageStatusType // Of the next message. 0 means that it leaves.
	answer    gmproto.SendMessageResponse_Status
	refuse    bool
	read      string
	reactions []gmproto.SendReactionRequest_Action
	err, link error
}

func newPhone() *fakePhone {
	return &fakePhone{
		chats: map[string]*gmproto.Conversation{"g": groupChat()}, messages: map[string]*gmproto.Message{}, files: map[string][]byte{},
		answer: gmproto.SendMessageResponse_SUCCESS,
	}
}

func person(id, number, name string, me bool) *gmproto.Participant {
	return &gmproto.Participant{ID: &gmproto.SmallInfo{Number: number, ParticipantID: id}, FullName: name, IsMe: me}
}

func groupChat() *gmproto.Conversation {
	return &gmproto.Conversation{ConversationID: "g", IsGroupChat: true, Participants: []*gmproto.Participant{
		person("1", "+33700000000", "Me", true), person("2", "+33600000001", "Alice", false), person("3", "36000", "", false),
	}}
}

func (p *fakePhone) SetEventHandler(h libgm.EventHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.handler = h
}
func (p *fakePhone) Connect(context.Context) error { return p.link }
func (*fakePhone) Disconnect()                     {}

func (p *fakePhone) GetParticipantThumbnail(_ context.Context, ids ...string) (*gmproto.GetThumbnailResponse, error) {
	res := &gmproto.GetThumbnailResponse{}
	if ids[0] == "2" { // Alice.
		res.Thumbnail = []*gmproto.GetThumbnailResponse_Thumbnail{{Identifier: "2", Data: &gmproto.ThumbnailData{ImageBuffer: []byte("jpeg")}}}
	}
	return res, p.problem()
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	p := newPhone()
	s := newConnector(p)
	s.keep(groupChat())
	for address, want := range map[string]string{"+33600000001": "jpeg", "36000": "", "": ""} {
		got, err := s.Photo(t.Context(), connector.PhotoRequest{Address: address})
		if err != nil || string(got.Data) != want {
			t.Errorf("%s: %+v, %v", address, got, err)
		}
	}
	// The hub must keep the photo of a person that the phone did not show yet.
	if _, err := s.Photo(t.Context(), connector.PhotoRequest{Address: "+33999999999"}); err == nil {
		t.Error("no error for a person that is not known")
	}
	p.fail(errors.New("no phone"))
	if _, err := s.Photo(t.Context(), connector.PhotoRequest{Address: "36000"}); err == nil {
		t.Error("no error")
	}
}

func (p *fakePhone) fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

func (p *fakePhone) problem() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

func (p *fakePhone) emit(e any) {
	for range 1000 { // Run sets the handler, maybe after the first request.
		p.mu.Lock()
		h := p.handler
		p.mu.Unlock()
		if h != nil {
			h(e)
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (p *fakePhone) ListConversations(context.Context, *gmproto.ListConversationsRequest) (*gmproto.ListConversationsResponse, error) {
	if err := p.problem(); err != nil {
		return nil, err
	}
	if p.history == nil {
		return &gmproto.ListConversationsResponse{}, nil
	}
	now, before := groupChat(), groupChat()
	now.Unread, now.LastMessageTimestamp = true, time.Now().UnixMicro()
	before.ConversationID = "old"
	return &gmproto.ListConversationsResponse{Conversations: []*gmproto.Conversation{now, before}}, nil
}

func (p *fakePhone) GetConversation(_ context.Context, id string) (*gmproto.Conversation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.chats[id], p.err
}

func (p *fakePhone) GetOrCreateConversation(_ context.Context, r *gmproto.GetOrCreateConversationRequest) (*gmproto.GetOrCreateConversationResponse, error) {
	if err := p.problem(); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(r.GetNumbers()) > 1 && !r.GetCreateRCSGroup() {
		return &gmproto.GetOrCreateConversationResponse{Status: gmproto.GetOrCreateConversationResponse_CREATE_RCS}, nil
	}
	number := r.GetNumbers()[0].GetNumber()
	if number == "nobody" {
		return &gmproto.GetOrCreateConversationResponse{}, nil
	}
	c := &gmproto.Conversation{ConversationID: "c" + number, Name: r.GetRCSGroupName(), IsGroupChat: r.GetCreateRCSGroup(), Participants: []*gmproto.Participant{
		person("1", "+33700000000", "Me", true), person("2", number, "Alice", false),
	}}
	p.chats[c.GetConversationID()] = c
	return &gmproto.GetOrCreateConversationResponse{Conversation: c, Status: gmproto.GetOrCreateConversationResponse_SUCCESS}, nil
}

func (p *fakePhone) FetchMessages(_ context.Context, _ string, _ int64, c *gmproto.Cursor) (*gmproto.ListMessagesResponse, error) {
	out := &gmproto.ListMessagesResponse{}
	for _, m := range p.history {
		if c == nil || m.GetTimestamp() <= c.GetLastItemTimestamp()*1000+999 {
			out.Messages = append(out.Messages, m)
		}
	}
	return out, p.problem()
}

func (p *fakePhone) SendMessage(_ context.Context, r *gmproto.SendMessageRequest) (*gmproto.SendMessageResponse, error) {
	if err := p.problem(); err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.n++
	m := &gmproto.Message{
		MessageID: fmt.Sprint("m", p.n), TmpID: r.GetTmpID(), ConversationID: r.GetConversationID(), ParticipantID: "1", Timestamp: time.Now().UnixMicro(),
		MessageInfo: r.GetMessagePayload().GetMessageInfo(), MessageStatus: status(gmproto.MessageStatusType_OUTGOING_SENDING),
	}
	p.messages[m.GetMessageID()] = m
	end := *status(gmproto.MessageStatusType_OUTGOING_COMPLETE)
	if p.status != 0 {
		end.Status = p.status
	}
	answer := p.answer
	p.mu.Unlock()
	if answer == gmproto.SendMessageResponse_SUCCESS {
		go func() {
			p.emit(&libgm.WrappedMessage{Message: m})
			p.emit(&libgm.WrappedMessage{Message: &gmproto.Message{
				MessageID: m.MessageID, TmpID: m.TmpID, ConversationID: m.ConversationID, ParticipantID: "1", Timestamp: m.Timestamp, MessageInfo: m.MessageInfo, MessageStatus: &end,
			}})
		}()
	}
	return &gmproto.SendMessageResponse{Status: answer}, nil
}

func (p *fakePhone) SendReaction(_ context.Context, r *gmproto.SendReactionRequest) (*gmproto.SendReactionResponse, error) {
	if p.refuse {
		return &gmproto.SendReactionResponse{}, nil
	}
	p.mu.Lock()
	m := p.messages[r.GetMessageID()]
	p.reactions = append(p.reactions, r.GetAction())
	p.mu.Unlock()
	changed := &gmproto.Message{
		MessageID: m.MessageID, ConversationID: m.ConversationID, ParticipantID: "1", Timestamp: m.Timestamp, MessageInfo: m.MessageInfo,
		MessageStatus: status(gmproto.MessageStatusType_OUTGOING_COMPLETE),
	}
	if r.GetAction() != gmproto.SendReactionRequest_REMOVE {
		changed.Reactions = []*gmproto.ReactionEntry{{Data: r.GetReactionData(), ParticipantIDs: []string{"1"}}}
	}
	go p.emit(&libgm.WrappedMessage{Message: changed})
	return &gmproto.SendReactionResponse{Success: true}, nil
}

func (p *fakePhone) MarkRead(_ context.Context, chat, message string) error {
	p.read = chat + " " + message
	return nil
}
func (*fakePhone) SetTyping(context.Context, string, bool, *gmproto.SIMPayload) error { return nil }

func (p *fakePhone) UploadMedia(_ context.Context, data []byte, name, mediaType string) (*gmproto.MediaContent, error) {
	if err := p.problem(); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.files[name] = data
	return &gmproto.MediaContent{MediaID: name, MediaName: name, MimeType: mediaType, Size: int64(len(data)), DecryptionKey: []byte("key")}, nil
}

func (p *fakePhone) DownloadMedia(_ context.Context, id string, key []byte) (io.ReadCloser, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if string(key) != "key" {
		return nil, errors.New("a wrong key")
	}
	return io.NopCloser(bytes.NewReader(p.files[id])), nil
}

func status(s gmproto.MessageStatusType) *gmproto.MessageStatus {
	return &gmproto.MessageStatus{Status: s}
}

func words(s string) []*gmproto.MessageInfo {
	return []*gmproto.MessageInfo{{Data: &gmproto.MessageInfo_MessageContent{MessageContent: &gmproto.MessageContent{Content: s}}}}
}

func incoming(id, body string) *gmproto.Message {
	return &gmproto.Message{
		MessageID: id, ConversationID: "g", ParticipantID: "2", Timestamp: time.Now().UnixMicro(), MessageInfo: words(body), MessageStatus: status(gmproto.MessageStatusType_INCOMING_COMPLETE),
	}
}

func TestContract(t *testing.T) {
	t.Parallel()
	contracttest.Run(t, newConnector(newPhone()), "+33600000001")
}

// get is the events of one change, in text.
func get(t *testing.T, s *sms, raw any) string {
	t.Helper()
	if m, ok := raw.(*gmproto.Message); ok {
		raw = &libgm.WrappedMessage{Message: m}
	}
	who := func(c *connector.Contact) string {
		if c == nil {
			return "me"
		}
		return c.Name
	}
	var out []string
	for _, e := range s.translate(t.Context(), raw) {
		switch e := e.(type) {
		case connector.MessageReceived:
			out = append(out, fmt.Sprintf("%s in %s: %s, %d files, answer to %q", who(e.Sender), e.Conversation.Title, e.Body, len(e.Files), e.ReplyTo))
		case connector.ReactionChanged:
			out = append(out, fmt.Sprint(who(e.From), " ", e.Emoji, " ", !e.Removed))
		case connector.MessagesArrived:
			out = append(out, fmt.Sprint("arrived ", e.ExternalID, " ", e.Only))
		case connector.MessagesRead:
			out = append(out, fmt.Sprint("read ", e.ExternalID, " ", e.ByOwner))
		case connector.MessageDeleted:
			out = append(out, "deleted "+e.ExternalID)
		case connector.Typing:
			out = append(out, e.From.Name+" types")
		}
	}
	return strings.Join(out, " | ")
}

func TestEvents(t *testing.T) {
	t.Parallel()
	s := newConnector(newPhone())
	like := func(m *gmproto.Message, who ...string) *gmproto.Message {
		m.Reactions = []*gmproto.ReactionEntry{{Data: gmproto.MakeReactionData("👍"), ParticipantIDs: who}, {Data: &gmproto.ReactionData{}}}
		return m
	}
	with := func(m *gmproto.Message, change func(m *gmproto.Message)) *gmproto.Message { change(m); return m }
	state := func(id string, to gmproto.MessageStatusType) *gmproto.Message {
		return with(incoming(id, "x"), func(m *gmproto.Message) { m.MessageStatus = status(to) })
	}
	media := func(id string, to gmproto.MessageStatusType, f *gmproto.MediaContent) *gmproto.Message {
		return with(state(id, to), func(m *gmproto.Message) {
			m.MessageInfo = []*gmproto.MessageInfo{{Data: &gmproto.MessageInfo_MediaContent{MediaContent: f}}}
		})
	}
	chat := func(unread bool) *gmproto.Conversation {
		c := groupChat()
		c.Unread, c.LatestMessageID = unread, "a"
		return c
	}
	subject := "Hello"
	for i, tt := range []struct {
		raw  any
		want string
	}{
		{with(incoming("a", "hi"), func(m *gmproto.Message) { m.ReplyMessage = &gmproto.ReplyMessage{MessageID: "q"} }), `Alice in SMS group: hi, 0 files, answer to "q"`},
		{incoming("a", "hi"), ""},
		{like(incoming("a", "hi"), "2", "1", "9"), "Alice 👍 true | me 👍 true"},
		{like(incoming("a", "hi"), "2"), "me 👍 false"},
		{with(incoming("b", ""), func(m *gmproto.Message) { m.Subject, m.ParticipantID = &subject, "3" }), `36000 in SMS group: Hello, 0 files, answer to ""`},
		{incoming("c", ""), `Alice in SMS group: [This message is only on the phone], 0 files, answer to ""`},
		// The phone downloads the picture, so the first event has no file.
		{media("d", gmproto.MessageStatusType_INCOMING_AUTO_DOWNLOADING, &gmproto.MediaContent{}), ""},
		{media("d", gmproto.MessageStatusType_INCOMING_COMPLETE, &gmproto.MediaContent{MediaID: "f", MimeType: "image/png"}), `Alice in SMS group: , 1 files, answer to ""`},
		{media("e", gmproto.MessageStatusType_INCOMING_DOWNLOAD_FAILED, &gmproto.MediaContent{}), `Alice in SMS group: [A file that is only on the phone], 0 files, answer to ""`},
		{state("a", gmproto.MessageStatusType_MESSAGE_DELETED), "deleted a"},
		{state("a", gmproto.MessageStatusType_MESSAGE_DELETED), ""},
		{state("none", gmproto.MessageStatusType_MESSAGE_DELETED), ""},
		{state("f", gmproto.MessageStatusType_TOMBSTONE_PARTICIPANT_JOINED), ""},
		// A message that the owner wrote on the phone.
		{state("g", gmproto.MessageStatusType_OUTGOING_SENDING), ""},
		{state("g", gmproto.MessageStatusType_OUTGOING_FAILED_GENERIC), ""},
		{state("g", gmproto.MessageStatusType_OUTGOING_DELIVERED), `me in SMS group: x, 0 files, answer to "" | arrived g true`},
		{state("g", gmproto.MessageStatusType_OUTGOING_DELIVERED), ""},
		{state("g", gmproto.MessageStatusType_OUTGOING_DISPLAYED), "read g false"},
		{state("g", gmproto.MessageStatusType_OUTGOING_DISPLAYED), ""},
		{with(incoming("h", "x"), func(m *gmproto.Message) { m.ParticipantID = "9" }), ""},
		{with(incoming("i", "x"), func(m *gmproto.Message) { m.ConversationID = "none" }), ""},
		{chat(true), ""},
		{chat(false), "read a true"},
		{chat(false), ""},
		{&gmproto.TypingData{ConversationID: "g", Type: gmproto.TypingTypes_STARTED_TYPING, User: &gmproto.User{Number: "+33600000001"}}, "Alice types"},
		{&gmproto.TypingData{ConversationID: "g", Type: gmproto.TypingTypes_STARTED_TYPING}, ""},
		{&gmproto.TypingData{ConversationID: "none", Type: gmproto.TypingTypes_STARTED_TYPING}, ""},
		{&gmproto.TypingData{ConversationID: "g"}, ""},
	} {
		if got := get(t, s, tt.raw); got != tt.want {
			t.Errorf("%d = %q, want %q", i, got, tt.want)
		}
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	p := newPhone()
	for i, age := range []time.Duration{time.Minute, time.Hour, 60 * 24 * time.Hour} {
		m := incoming(fmt.Sprint(i), "x")
		m.Timestamp = time.Now().Add(-age).UnixMicro()
		p.history = append(p.history, m)
	}
	s := newConnector(p)
	saved := 0
	s.save = func() error { saved++; return errors.New("no disk") }
	var got []string
	err := s.Run(t.Context(), func(_ context.Context, e connector.Event) error {
		if m, ok := e.(connector.MessageReceived); ok {
			if got = append(got, fmt.Sprint(m.ExternalID, " ", m.Seen)); len(got) == 2 {
				go p.emit(&events.AuthTokenRefreshed{})
			}
		}
		return nil
	})
	if strings.Join(got, "|") != "1 true|0 false" || saved != 1 || err == nil || err.Error() != "no disk" {
		t.Errorf("history = %q, saved %d times, %v", got, saved, err)
	}
}

func TestSendProblems(t *testing.T) { //nolint:paralleltest // It changes sendWait.
	old := sendWait
	sendWait = 50 * time.Millisecond
	defer func() { sendWait = old }()
	p := newPhone()
	s := newConnector(p)
	go func() { _ = s.Run(t.Context(), func(context.Context, connector.Event) error { return nil }) }()
	send := func(files ...connector.File) string {
		_, err := s.Send(t.Context(), connector.Outgoing{ConversationID: "g", Body: "x", Files: files})
		return fmt.Sprint(err)
	}
	p.emit(nil) // It waits for Run.
	p.status = gmproto.MessageStatusType_OUTGOING_FAILED_GENERIC
	if err := send(); !strings.Contains(err, "did not send the message: OUTGOING_FAILED_GENERIC") {
		t.Errorf("failure = %s", err)
	}
	p.status = gmproto.MessageStatusType_OUTGOING_SENDING
	if err := send(); !strings.Contains(err, "look at the phone") {
		t.Errorf("no answer = %s", err)
	}
	p.answer = gmproto.SendMessageResponse_FAILURE_4
	if err := send(); !strings.Contains(err, "FAILURE_4") {
		t.Errorf("refused = %s", err)
	}
	p.refuse = true
	if err := s.React(t.Context(), connector.Reaction{ConversationID: "g", ExternalID: "m1", Remove: true}); err == nil {
		t.Error("a refused reaction works")
	}
	if err := s.MarkRead(t.Context(), "g", "m1"); err != nil || p.read != "g m1" {
		t.Errorf("read = %q, %v", p.read, err)
	}
	p.fail(errors.New("offline"))
	for name, err := range map[string]error{
		"text": errors.New(send()), "file": errors.New(send(connector.File{Name: "a"})),
		"unknown chat": s.Typing(t.Context(), "none"), "unknown chat 2": s.React(t.Context(), connector.Reaction{ConversationID: "none"}),
		"unknown chat 3": second(s.Send(t.Context(), connector.Outgoing{ConversationID: "none"})), "new chat": second(s.OpenDirect(t.Context(), "+1")),
	} {
		if err == nil || err.Error() != "offline" {
			t.Errorf("%s = %v", name, err)
		}
	}
	p.fail(nil)
	for name, err := range map[string]error{
		"nobody": second(s.OpenDirect(t.Context(), "nobody")), "unknown": s.Typing(t.Context(), "none"),
		"file": second(s.Download(t.Context(), "a %")), "file 2": second(s.Download(t.Context(), "a")),
	} {
		if err == nil {
			t.Errorf("%s works", name)
		}
	}
	if id, err := s.CreateGroup(t.Context(), "Climbing", []string{"+1", "+2"}); err != nil || s.chats[id].GetName() != "Climbing" {
		t.Errorf("group = %q, %v", id, err)
	}
}

func second[T any](_ T, err error) error { return err }

// The hub can give a message to the bridge before the phone answered.
func TestSendWaitsForTheConnection(t *testing.T) {
	t.Parallel()
	p := newPhone()
	s := newConnector(p)
	sent := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.n
	}
	done := make(chan error, 1)
	go func() { done <- second(s.Send(t.Context(), connector.Outgoing{ConversationID: "g", Body: "early"})) }()
	select {
	case err := <-done:
		t.Fatalf("the send did not wait: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if sent() != 0 {
		t.Fatal("a message left without a connection")
	}
	go func() { _ = s.Run(t.Context(), func(context.Context, connector.Event) error { return nil }) }()
	select {
	case err := <-done:
		if err != nil || sent() != 1 {
			t.Errorf("send = %v, %d messages left", err, sent())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the send did not continue after the connection")
	}

	// Without a connection, the message fails and nothing leaves.
	p = newPhone()
	s = newConnector(p)
	s.connectWait = 20 * time.Millisecond
	if _, err := s.Send(t.Context(), connector.Outgoing{ConversationID: "g", Body: "never"}); err == nil || !strings.Contains(err.Error(), "not connected") || sent() != 0 {
		t.Errorf("send without a connection = %v, %d messages left", err, sent())
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := s.Send(stopped, connector.Outgoing{ConversationID: "g", Body: "never"}); !errors.Is(err, context.Canceled) {
		t.Errorf("send after the end = %v", err)
	}
}

// The hub refuses an event of a chat while a send runs there, and the bridge
// repeats the event. The end of the send must not wait behind this event.
func TestSendWhileTheHubRefusesAnEvent(t *testing.T) {
	t.Parallel()
	p := newPhone()
	s := newConnector(p)
	var sending atomic.Bool
	refused := make(chan struct{}, 1)
	arrived := make(chan string, 10)
	go func() {
		_ = s.Run(t.Context(), func(_ context.Context, e connector.Event) error {
			m, ok := e.(connector.MessageReceived)
			if !ok {
				return nil
			}
			if sending.Load() {
				select {
				case refused <- struct{}{}:
				default:
				}
				return errors.New("a send is in progress in this conversation")
			}
			arrived <- m.ExternalID
			return nil
		})
	}()
	p.emit(nil) // It waits for Run.
	sending.Store(true)
	p.emit(&libgm.WrappedMessage{Message: incoming("in", "hi")})
	<-refused
	type end struct {
		id  string
		err error
	}
	done := make(chan end, 1)
	go func() {
		id, err := s.Send(t.Context(), connector.Outgoing{ConversationID: "g", Body: "x"})
		done <- end{id, err}
	}()
	select {
	case r := <-done:
		if r.err != nil || r.id != "m1" {
			t.Errorf("send = %q, %v", r.id, r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the send waits for the loop, and the loop waits for the send")
	}
	sending.Store(false)
	// The events that waited arrive after the send, each one time.
	for _, want := range []string{"in", "m1"} {
		select {
		case got := <-arrived:
			if got != want {
				t.Errorf("event %q, want %q", got, want)
			}
		case <-time.After(15 * time.Second):
			t.Fatalf("the event %q did not arrive", want)
		}
	}
}

func TestEnds(t *testing.T) {
	t.Parallel()
	other := errors.New("other")
	for i, tt := range []struct {
		raw   any
		link  error
		login bool
	}{
		{&gmproto.RevokePairData{}, nil, true},
		{&events.GaiaLoggedOut{}, nil, true},
		{&events.ListenFatalError{Error: events.ErrInvalidCredentials}, nil, true},
		{&events.ListenFatalError{Error: other}, nil, false},
		{&events.PingFailed{Error: events.ErrRequestedEntityNotFound}, nil, true},
		{nil, events.ErrInvalidCredentials, true},
		{nil, other, false},
	} {
		p := newPhone()
		p.link = tt.link
		err := newConnector(p).Run(t.Context(), func(context.Context, connector.Event) error {
			go func() {
				p.emit(&events.PingFailed{Error: other}) // One failure is not the end.
				p.emit(tt.raw)
			}()
			return nil
		})
		if err == nil || errors.Is(err, connector.ErrLogin) != tt.login {
			t.Errorf("%d = %v", i, err)
		}
	}
	p := newPhone()
	p.err = other
	if err := newConnector(p).Run(t.Context(), func(context.Context, connector.Event) error { return nil }); !errors.Is(err, other) {
		t.Errorf("no history = %v", err)
	}
}

func TestOpen(t *testing.T) {
	t.Parallel()
	text, err := json.Marshal(libgm.NewAuthData())
	if err != nil {
		t.Fatal(err)
	}
	var saved json.RawMessage
	c, err := driver{}.Open(text, func(m json.RawMessage) error { saved = m; return nil })
	if err != nil || c.Network() != "sms" || (driver{}).Network() != "sms" || (driver{}).Form().Action != "" {
		t.Fatalf("connector = %v, %v", c, err)
	}
	if err := c.(*sms).save(); err != nil || saved != nil {
		t.Errorf("save without a change = %v, %s", err, saved)
	}
	c.(*sms).phone.(*libgm.Client).AuthData.SetCookies(map[string]string{"SID": "new"})
	if err := c.(*sms).save(); err != nil || !bytes.Contains(saved, []byte(`"SID":"new"`)) {
		t.Errorf("save = %v, %s", err, saved)
	}
	if _, err := (driver{}).Open(json.RawMessage("["), nil); err == nil {
		t.Error("a wrong login opens")
	}
}

// Without a network, each login must end and tell the reason.
func TestLoginWithoutANetwork(t *testing.T) {
	t.Parallel()
	start := func() (*connector.Pending, error) {
		return driver{}.Start(t.Context(), map[string]string{"request": copied})
	}
	renew := func() (*connector.Pending, error) {
		return driver{}.Renew(t.Context(), json.RawMessage(`{"cookies": {"SID": "a"}}`))
	}
	for name, login := range map[string]func() (*connector.Pending, error){"start": start, "renew": renew} {
		p, err := login()
		if err != nil {
			t.Fatalf("%s = %v", name, err)
		}
		if step, err := p.Next(t.Context(), connector.Step{}); err == nil {
			t.Errorf("%s = %+v", name, step)
		}
		p.Close()
	}
}

func TestRenewNeedsASessionOfGoogle(t *testing.T) {
	t.Parallel()
	if _, err := (driver{}).Renew(t.Context(), json.RawMessage("[")); err == nil {
		t.Error("a broken login works")
	}
	if _, err := (driver{}).Renew(t.Context(), json.RawMessage("{}")); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a login with a QR code = %v", err)
	}
	if err := reason(events.ErrInvalidCredentials); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a session that Google ended = %v", err)
	}
}

const copied = `curl 'https://messages.google.com/web/config' -b 'SID=a; HSID=b; SSID=c; OSID=d; APISID=e; SAPISID=f/g; NID=h' --compressed`

func TestCookies(t *testing.T) {
	t.Parallel()
	got, err := cookiesOf(copied)
	if err != nil || len(got) != 7 || got["SAPISID"] != "f/g" {
		t.Errorf("cookies = %v, %v", got, err)
	}
	for name, command := range map[string]string{
		"no command": "SID=a", "a different site": strings.Replace(copied, "messages.", "mail.", 1), "no session": strings.Replace(copied, "OSID=d; ", "", 1),
	} {
		if _, err := (driver{}).Start(t.Context(), map[string]string{"request": command}); err == nil {
			t.Errorf("%s works", name)
		}
	}
}

// fakeGoogle fails at one step of the pairing.
type fakeGoogle struct {
	auth                  *libgm.AuthData
	config, start, finish error
	ended                 bool
}

func (g *fakeGoogle) FetchConfig(context.Context) error { return g.config }
func (g *fakeGoogle) StartGaiaPairing(context.Context, context.Context, *libgm.BotGuardToken) (string, *libgm.PairingSession, error) {
	return "🦊", nil, g.start
}

func (g *fakeGoogle) FinishGaiaPairing(context.Context, *libgm.PairingSession) (string, error) {
	g.auth.Mobile = &gmproto.Device{SourceID: "ada@example.com"}
	return "", g.finish
}
func (g *fakeGoogle) Disconnect() { g.ended = true }

func TestPairWithGoogle(t *testing.T) {
	t.Parallel()
	pairWith := func(g *fakeGoogle) (connector.Step, []connector.Step, error) {
		g.auth = libgm.NewAuthData()
		g.auth.SetCookies(map[string]string{"SID": "a"})
		var shown []connector.Step
		step, err := pairGoogle(t.Context(), g, g.auth, func(s connector.Step) { shown = append(shown, s) })
		if !g.ended {
			t.Error("the connection stays open")
		}
		return step, shown, err
	}
	step, shown, err := pairWith(&fakeGoogle{})
	if err != nil || step.Kind != connector.StepDone || step.Address != "ada@example.com" || !strings.Contains(string(step.Login), `"SID":"a"`) {
		t.Errorf("step = %+v, %v", step, err)
	}
	if len(shown) != 1 || shown[0].Kind != connector.StepConfirm || shown[0].Text != "🦊" {
		t.Errorf("shown = %+v", shown)
	}
	for want, g := range map[string]*fakeGoogle{
		"offline":           {config: errors.New("offline")},
		"knows no phone":    {start: libgm.ErrNoDevicesFound},
		"does not answer":   {start: fmt.Errorf("x: %w", libgm.ErrPairingInitTimeout)},
		"security check":    {start: events.ErrAttestationRequired},
		"a different emoji": {finish: libgm.ErrIncorrectEmoji},
	} {
		if _, _, err := pairWith(g); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v", want, err)
		}
	}
}

func TestSaveOften(t *testing.T) {
	t.Parallel()
	s := newConnector(newPhone())
	s.saveEvery = time.Millisecond
	full := errors.New("the disk is full")
	n := 0
	s.save = func() error {
		if n++; n > 2 {
			return full
		}
		return nil
	}
	if err := s.Run(t.Context(), func(context.Context, connector.Event) error { return nil }); !errors.Is(err, full) {
		t.Errorf("run = %v", err)
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	p := newPhone()
	for i, age := range []time.Duration{40, 50, 1} {
		m := incoming(fmt.Sprint(i), "x")
		m.Timestamp = time.Now().Add(-age * 24 * time.Hour).UnixMicro()
		p.history = append(p.history, m)
	}
	s := newConnector(p)
	first, err := s.Older(t.Context(), "g", connector.Place{At: time.Now().Add(-30 * 24 * time.Hour)})
	if err != nil || len(first.Events) != 2 || first.Events[0].(connector.MessageReceived).ExternalID != "1" || first.Next == nil || first.Next.ID != "1" {
		t.Fatalf("page = %+v, %v", first, err)
	}
	if page, err := s.Older(t.Context(), "g", *first.Next); err != nil || len(page.Events) != 0 || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	p.fail(errors.New("no phone"))
	if _, err := s.Older(t.Context(), "g", connector.Place{}); err == nil {
		t.Error("a problem of the phone is not an error")
	}
}

// The hub can lose a page, for example when the user closes the app. The next
// request gives the same messages and reactions again.
func TestOlderAgain(t *testing.T) {
	t.Parallel()
	p := newPhone()
	m := incoming("1", "x")
	m.Timestamp = time.Now().Add(-40 * 24 * time.Hour).UnixMicro()
	m.Reactions = []*gmproto.ReactionEntry{{Data: gmproto.MakeReactionData("👍"), ParticipantIDs: []string{"3"}}}
	p.history = append(p.history, m)
	s := newConnector(p)
	for range 2 {
		page, err := s.Older(t.Context(), "g", connector.Place{At: time.Now()})
		if err != nil || len(page.Events) != 2 || page.Events[0].(connector.MessageReceived).ExternalID != "1" || page.Events[1].(connector.ReactionChanged).Emoji != "👍" {
			t.Errorf("page = %+v, %v", page, err)
		}
	}
}

// The phone does not tell when a person reacted. In the history, the reaction
// is as old as its message.
func TestOldReaction(t *testing.T) {
	t.Parallel()
	p := newPhone()
	m := incoming("1", "x")
	m.Timestamp = time.Now().Add(-60 * 24 * time.Hour).UnixMicro()
	m.Reactions = []*gmproto.ReactionEntry{{Data: gmproto.MakeReactionData("👍"), ParticipantIDs: []string{"3"}}}
	p.history = append(p.history, m)
	s := newConnector(p)
	s.ReadBack(90 * 24 * time.Hour)
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	var at time.Time
	_ = s.Run(ctx, func(_ context.Context, e connector.Event) error {
		if r, ok := e.(connector.ReactionChanged); ok {
			at = r.At
			stop()
		}
		return nil
	})
	if !at.Equal(time.UnixMicro(m.GetTimestamp())) {
		t.Errorf("the reaction is from %s", at)
	}
}

// A person has one reaction, so a new one replaces the last one.
func TestNewReaction(t *testing.T) {
	t.Parallel()
	p := newPhone()
	s := newConnector(p)
	m := incoming("1", "x")
	p.messages["1"] = m
	read := func(emoji string) string {
		m.Reactions = []*gmproto.ReactionEntry{{Data: gmproto.MakeReactionData(emoji), ParticipantIDs: []string{"1", "3"}}}
		return get(t, s, m)
	}
	react := func() {
		if err := s.React(t.Context(), connector.Reaction{ConversationID: "g", ExternalID: "1", Emoji: "🎉"}); err != nil {
			t.Fatal(err)
		}
	}
	react()
	read("👍")
	react()
	if want := []gmproto.SendReactionRequest_Action{gmproto.SendReactionRequest_ADD, gmproto.SendReactionRequest_SWITCH}; !slices.Equal(p.reactions, want) {
		t.Errorf("actions = %v", p.reactions)
	}
	got := strings.Split(read("🎉"), " | ")
	if len(got) != 4 || !strings.HasSuffix(got[0], "👍 false") || !strings.HasSuffix(got[1], "👍 false") {
		t.Errorf("the last reactions do not end first: %q", got)
	}
}

// The phone gives only the number of a person who left the group.
func TestReactionOfAnUnknownPerson(t *testing.T) {
	t.Parallel()
	p := newPhone()
	m := incoming("1", "x")
	m.Reactions = []*gmproto.ReactionEntry{{Data: gmproto.MakeReactionData("👍"), ParticipantIDs: []string{"3", "gone"}}}
	p.history = append(p.history, m)
	s := newConnector(p)
	read := func() connector.Event {
		page, err := s.Older(t.Context(), "g", connector.Place{At: time.Now()})
		if err != nil || len(page.Events) != 3 {
			t.Fatalf("page = %+v, %v", page, err)
		}
		return page.Events[2]
	}
	if e, ok := read().(connector.ReactionsCounted); !ok || e.ExternalID != "1" || e.Counts["👍"] != 2 {
		t.Errorf("counts = %+v", e)
	}
	m.Reactions[0].ParticipantIDs = []string{"3"}
	if e, ok := read().(connector.ReactionsCounted); !ok || e.Counts["👍"] != 1 {
		t.Errorf("counts after the removal = %+v", e)
	}
}
