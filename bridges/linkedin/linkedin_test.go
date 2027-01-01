package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/mautrix-linkedin/pkg/linkedingo"
	"go.mau.fi/util/jsontime"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

func TestMain(m *testing.M) {
	readWait = time.Millisecond
	// A closed port, so that no test speaks to LinkedIn.
	_ = os.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	os.Exit(m.Run())
}

type (
	page  = linkedingo.CollectionResponse[linkedingo.MessageMetadata, linkedingo.Message]
	chats = linkedingo.CollectionResponse[linkedingo.ConversationSyncMetadata, linkedingo.Conversation]
)

// fakeSite is a LinkedIn that shows each message that it gets.
type fakeSite struct {
	changes  []string // Of the groups.
	mu       sync.Mutex
	handlers linkedingo.Handlers
	n        int
	list     []linkedingo.Conversation
	messages []linkedingo.Message
	older    bool // LinkedIn gives only the messages before the time.
	lost     bool // LinkedIn accepts a message, but gives no ID.
	state    linkedingo.ConversationState
	files    map[string][]byte
	kinds    []linkedingo.MediaUploadType
	reads    int
	running  chan struct{}
	once     sync.Once
	link     error // The problem of the connection.
	err      error
	blocked  []linkedingo.URN
	name     string // The name of the last blocked person.
	reactors []linkedingo.MessagingParticipant
	asked    int // The requests for the people of a reaction.
}

func direct() linkedingo.Conversation {
	return linkedingo.Conversation{
		EntityURN: linkedingo.NewURN("urn:li:msg_conversation:(urn:li:fsd_profile:ME,1)"), ConversationParticipants: []linkedingo.MessagingParticipant{member("ME", "Me"), member("ALICE", "Alice")},
		State: linkedingo.ConversationStatePending, LastActivityAt: jsontime.UnixMilli{Time: time.Now()},
	}
}

func member(id, name string) linkedingo.MessagingParticipant {
	return linkedingo.MessagingParticipant{EntityURN: linkedingo.NewURN("urn:li:msg_messagingParticipant:urn:li:fsd_profile:" + id), ParticipantType: linkedingo.ParticipantType{
		Member: &linkedingo.MemberParticipantInfo{FirstName: words(name)},
	}}
}

func words(s string) linkedingo.AttributedText { return linkedingo.AttributedText{Text: s} }

func message(id, from, body string) linkedingo.Message {
	return linkedingo.Message{
		EntityURN: linkedingo.NewURN("urn:li:msg_message:" + id), Sender: member(from, strings.ToLower(from)), Body: words(body), Conversation: direct(), DeliveredAt: jsontime.UnixMilli{Time: time.Now()},
	}
}

func start(change func(*fakeSite)) (*linkedIn, *fakeSite) {
	s := &fakeSite{running: make(chan struct{}), files: map[string][]byte{}, list: []linkedingo.Conversation{direct()}}
	if change != nil {
		change(s)
	}
	return newConnector("ME", func(h linkedingo.Handlers) site { s.handlers = h; return s }), s
}

func (s *fakeSite) emit(topic string, d linkedingo.DecoratedEventData) {
	<-s.running // Run sets the handlers.
	s.handlers.DecoratedEvent(context.Background(), &linkedingo.DecoratedEvent{Topic: linkedingo.NewURN("urn:li-realtime:" + topic + ":x"), Payload: linkedingo.DecoratedEventPayload{Data: d}})
}

func (s *fakeSite) RealtimeConnect(ctx context.Context) error {
	s.once.Do(func() { close(s.running) })
	go func() {
		if s.link != nil {
			s.handlers.TransientDisconnect(ctx, s.link)
			return
		}
		s.handlers.ClientConnection(ctx, nil)
		s.handlers.TransientDisconnect(ctx, errors.New("a short problem"))
	}()
	return nil
}
func (*fakeSite) RealtimeDisconnect() {}
func (s *fakeSite) GetCurrentUserProfile(context.Context) (*linkedingo.UserProfile, error) {
	p := &linkedingo.UserProfile{}
	if !s.lost {
		p.MiniProfile = linkedingo.MiniProfile{FirstName: "Ada", LastName: "Byron", EntityURN: linkedingo.NewURN("urn:li:fs_miniProfile:ME")}
	}
	return p, s.err
}

func (s *fakeSite) GetConversationsBySyncToken(context.Context) (*chats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	return &chats{Elements: s.list}, s.err
}

func (s *fakeSite) GetMessagesBefore(_ context.Context, _ linkedingo.URN, before time.Time, _ int) (*page, error) {
	if s.older {
		out := &page{}
		for _, m := range s.messages {
			if m.DeliveredAt.Before(before) {
				out.Elements = append(out.Elements, m)
			}
		}
		return out, s.err
	}
	if s.messages == nil {
		return nil, s.link
	}
	return &page{Elements: s.messages}, nil
}

func (s *fakeSite) SendMessage(_ context.Context, chat linkedingo.URN, body linkedingo.SendMessageBody, content []linkedingo.SendRenderContent, _ string, state linkedingo.ConversationState) (*linkedingo.MessageSentResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	s.state = state
	if s.err != nil || s.lost {
		return &linkedingo.MessageSentResponse{}, s.err
	}
	m := message(fmt.Sprint(s.n), "ME", body.Text)
	m.Conversation.EntityURN, m.Conversation.ConversationParticipants = chat, nil
	for _, c := range content {
		if c.File != nil {
			m.RenderContent = append(m.RenderContent, linkedingo.RenderContent{File: &linkedingo.FileAttachment{Name: c.File.Name, URL: "https://x/" + c.File.AssetURN.ID()}})
		}
	}
	go s.emit("messagesTopic", linkedingo.DecoratedEventData{DecoratedMessage: &linkedingo.DecoratedMessage{Result: m}})
	return &linkedingo.MessageSentResponse{Data: m}, nil
}

func (s *fakeSite) react(id linkedingo.URN, emoji string, added bool) error {
	go s.emit("messageReactionSummariesTopic", reaction(id, "ME", emoji, added))
	return nil
}

func reaction(id linkedingo.URN, from, emoji string, added bool) linkedingo.DecoratedEventData {
	return linkedingo.DecoratedEventData{DecoratedReactionSummary: &linkedingo.DecoratedReactionSummary{Result: linkedingo.RealtimeReactionSummary{
		ReactionAdded: added, Actor: member(from, "Alice"), Message: linkedingo.Message{EntityURN: id}, ReactionSummary: linkedingo.ReactionSummary{Emoji: emoji},
	}}}
}

// change shows a message in a new state.
func (s *fakeSite) change(id linkedingo.URN, body string, state linkedingo.MessageBodyRenderFormat) error {
	m := message("", "ME", body)
	m.EntityURN, m.MessageBodyRenderFormat = id, state
	go s.emit("messagesTopic", linkedingo.DecoratedEventData{DecoratedMessage: &linkedingo.DecoratedMessage{Result: m}})
	return s.err
}

func (s *fakeSite) EditMessage(_ context.Context, id linkedingo.URN, body linkedingo.SendMessageBody) error {
	return s.change(id, body.Text, linkedingo.MessageBodyRenderFormatEdited)
}

func (s *fakeSite) RecallMessage(_ context.Context, id linkedingo.URN) error {
	return s.change(id, "", linkedingo.MessageBodyRenderFormatRecalled)
}

func (s *fakeSite) SendReaction(_ context.Context, id linkedingo.URN, emoji string) error {
	return s.react(id, emoji, true)
}

func (s *fakeSite) RemoveReaction(_ context.Context, id linkedingo.URN, emoji string) error {
	return s.react(id, emoji, false)
}

func (s *fakeSite) GetReactors(context.Context, linkedingo.URN, string) (*linkedingo.CollectionResponse[any, linkedingo.MessagingParticipant], error) {
	s.asked++
	if s.reactors == nil {
		return nil, errors.New("too many requests")
	}
	return &linkedingo.CollectionResponse[any, linkedingo.MessagingParticipant]{Elements: s.reactors}, nil
}

func (s *fakeSite) MarkConversationRead(context.Context, ...linkedingo.URN) (*linkedingo.MarkThreadReadResponse, error) {
	return nil, s.err
}

func (s *fakeSite) RenameConversation(_ context.Context, chat linkedingo.URN, title string) error {
	s.changes = append(s.changes, chat.String()+" is "+title)
	return s.err
}

func (s *fakeSite) AddParticipants(_ context.Context, _ linkedingo.URN, people []linkedingo.URN) error {
	s.changes = append(s.changes, "add "+people[0].ID())
	return s.err
}

func (s *fakeSite) RemoveParticipants(_ context.Context, _ linkedingo.URN, people []linkedingo.URN) error {
	s.changes = append(s.changes, "remove "+people[0].ID())
	return s.err
}

func (*fakeSite) StartTyping(context.Context, linkedingo.URN) error { return nil }

func (s *fakeSite) UploadMedia(_ context.Context, kind linkedingo.MediaUploadType, _, _ string, _ int, r io.Reader) (linkedingo.URN, error) {
	data, err := io.ReadAll(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	s.files[fmt.Sprint("https://x/f", s.n)] = data
	s.kinds = append(s.kinds, kind)
	return linkedingo.NewURN(fmt.Sprint("urn:li:asset:f", s.n)), errors.Join(err, s.err)
}

func (s *fakeSite) Download(_ context.Context, w io.Writer, url string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files[url] == nil {
		return errors.New("404")
	}
	_, err := w.Write(s.files[url])
	return err
}

func TestContract(t *testing.T) {
	t.Parallel()
	l, s := start(nil)
	contracttest.Run(t, l, "ALICE")
	if s.state != linkedingo.ConversationStateAccepted {
		t.Errorf("state = %q", s.state)
	}
}

// text is the events in one line.
func text(all []connector.Event) string {
	who := func(c *connector.Contact) string {
		if c == nil {
			return "me"
		}
		return c.Name
	}
	var out []string
	for _, e := range all {
		switch e := e.(type) {
		case connector.MessageReceived:
			title := e.Conversation.Title
			if e.Conversation.Peer != nil {
				title = e.Conversation.Peer.Name
			}
			if e.Conversation.Partial {
				title += " and others"
			}
			out = append(out, fmt.Sprintf("%s to %s: %s %t", who(e.Sender), title, e.Body, e.Seen))
		case connector.MessageEdited:
			out = append(out, "edited "+e.Body)
		case connector.MessageDeleted:
			out = append(out, "deleted "+e.ExternalID)
		case connector.ReactionChanged:
			out = append(out, fmt.Sprint(who(e.From), " ", e.Emoji, " ", !e.Removed))
		case connector.ReactionsCounted:
			out = append(out, fmt.Sprint(e.Counts))
		case connector.MessagesRead:
			reader := "me"
			if e.From != nil {
				reader = e.From.Name
			}
			out = append(out, fmt.Sprint("read ", e.ExternalID, " by ", reader, " ", e.ByOwner))
		case connector.Typing:
			out = append(out, e.From.Name+" types")
		}
	}
	return strings.Join(out, " | ")
}

func TestEvents(t *testing.T) {
	t.Parallel()
	l, _ := start(nil)
	received := func(m linkedingo.Message, change func(*linkedingo.Message)) linkedingo.DecoratedEventData {
		if change != nil {
			change(&m)
		}
		return linkedingo.DecoratedEventData{DecoratedMessage: &linkedingo.DecoratedMessage{Result: m}}
	}
	as := func(f linkedingo.MessageBodyRenderFormat) func(*linkedingo.Message) {
		return func(m *linkedingo.Message) { m.MessageBodyRenderFormat = f }
	}
	chat := func(read bool) linkedingo.DecoratedEventData {
		c := direct()
		c.Read = read
		return linkedingo.DecoratedEventData{DecoratedConversation: &linkedingo.DecoratedConversation{Result: c}}
	}
	types := func(who string) linkedingo.DecoratedEventData {
		return linkedingo.DecoratedEventData{DecoratedTypingIndicator: &linkedingo.DecoratedTypingIndicator{Result: linkedingo.RealtimeTypingIndicator{TypingParticipant: member(who, who), Conversation: direct()}}}
	}
	seen := func(id, who string) linkedingo.DecoratedEventData {
		return linkedingo.DecoratedEventData{DecoratedSeenReceipt: &linkedingo.DecoratedSeenReceipt{Result: linkedingo.SeenReceipt{Message: message(id, "ME", ""), SeenByParticipant: member(who, who)}}}
	}
	first := message("a", "ALICE", "").EntityURN
	for i, tt := range []struct {
		data linkedingo.DecoratedEventData
		want string
	}{
		{chat(false), ""},
		{chat(true), ""}, // Tutti has no message of this chat.
		{received(message("a", "ALICE", "hi"), nil), "alice to Alice: hi false"},
		{received(message("b", "ME", "yes"), nil), "me to Alice: yes false"},
		{received(message("a", "ALICE", "hello"), as(linkedingo.MessageBodyRenderFormatEdited)), "alice to Alice: hello false | edited hello"},
		{received(message("a", "ALICE", ""), as(linkedingo.MessageBodyRenderFormatRecalled)), "deleted urn:li:msg_message:a"},
		{received(message("c", "ALICE", "joined"), as(linkedingo.MessageBodyRenderFormatSystem)), ""},
		{received(message("d", "ALICE", "x"), func(m *linkedingo.Message) { m.Conversation = linkedingo.Conversation{} }), ""},
		{received(message("e", "BOB", "x"), func(m *linkedingo.Message) {
			m.Conversation = linkedingo.Conversation{GroupChat: true, EntityURN: linkedingo.NewURN("urn:li:msg_conversation:g")}
		}), "bob to LinkedIn group and others: x false"},
		{chat(false), ""},
		{chat(true), "read urn:li:msg_message:a by me true"},
		{types("ALICE"), "ALICE types"},
		{types("ME"), ""},
		{seen("b", "ALICE"), "read urn:li:msg_message:b by ALICE false"},
		{seen("b", "ME"), "read urn:li:msg_message:b by ME true"},
		{seen("none", "ALICE"), ""},
		{reaction(first, "ALICE", "👍", true), "Alice 👍 true"},
		{reaction(first, "ME", "👍", false), "me 👍 false"},
		{reaction(linkedingo.NewURN("urn:li:msg_message:none"), "ALICE", "👍", true), ""},
		{linkedingo.DecoratedEventData{}, ""},
	} {
		if got := text(l.translate(tt.data)); got != tt.want {
			t.Errorf("%d = %q, want %q", i, got, tt.want)
		}
	}
	for want, p := range map[string]linkedingo.ParticipantType{
		"Acme":            {Organization: &linkedingo.OrganizationParticipantInfo{Name: words("Acme")}},
		"Someone":         {Custom: &linkedingo.CustomParticipantInfo{Name: words("Someone")}},
		"Robot":           {Agent: &linkedingo.AgentParticipantInfo{Name: words("Robot")}},
		"LinkedIn member": {},
	} {
		if got := l.contact(linkedingo.MessagingParticipant{ParticipantType: p}).Name; got != want {
			t.Errorf("name = %q, want %q", got, want)
		}
	}
}

func TestContent(t *testing.T) {
	t.Parallel()
	vector := &linkedingo.VectorImage{RootURL: "https://x/", Artifacts: []linkedingo.VectorArtifact{{Height: 1, FileIdentifyingURLPathSegment: "small"}, {Height: 2, FileIdentifyingURLPathSegment: "large"}}}
	stream := func(url string, size int) linkedingo.ProgressiveDownloadMetadata {
		return linkedingo.ProgressiveDownloadMetadata{Size: size, StreamingLocations: []linkedingo.StreamingLocation{{URL: url}}}
	}
	for i, tt := range []struct {
		content linkedingo.RenderContent
		want    string
	}{
		{linkedingo.RenderContent{File: &linkedingo.FileAttachment{URL: "https://x/a", ByteSize: 3}}, "file application/octet-stream https://x/a 3"},
		{linkedingo.RenderContent{File: &linkedingo.FileAttachment{}}, "[A file that is only on LinkedIn]"},
		{linkedingo.RenderContent{VectorImage: vector}, "picture.jpg image/jpeg https://x/large 0"},
		{linkedingo.RenderContent{Audio: &linkedingo.AudioMetadata{URL: "https://x/s"}}, "sound.m4a audio/mp4 https://x/s 0"},
		{linkedingo.RenderContent{ExternalMedia: &linkedingo.ExternalMedia{Media: linkedingo.ExternalProxyImage{URL: "https://x/g"}}}, "animation.gif image/gif https://x/g 0"},
		{linkedingo.RenderContent{Video: &linkedingo.VideoPlayMetadata{ProgressiveStreams: []linkedingo.ProgressiveDownloadMetadata{stream("https://x/1", 9), stream("https://x/2", 5)}}}, "video.mp4 video/mp4 https://x/1 9"},
		{linkedingo.RenderContent{ForwardedMessage: &linkedingo.ForwardedMessage{ForwardedBody: words("old")}}, "old"},
		{linkedingo.RenderContent{HostURNData: &linkedingo.HostURNData{HostURN: linkedingo.NewURN("urn:li:activity:7")}}, "https://www.linkedin.com/feed/update/urn:li:activity:7"},
		{linkedingo.RenderContent{RepliedMessageContent: &linkedingo.RepliedMessage{OriginalMessage: message("q", "ME", "")}}, "[This message is only on LinkedIn] answers urn:li:msg_message:q"},
		{linkedingo.RenderContent{}, "[This message is only on LinkedIn]"},
	} {
		got, files, question := content(linkedingo.Message{RenderContent: []linkedingo.RenderContent{tt.content}})
		for _, f := range files {
			got += fmt.Sprint(f.Name, " ", f.MediaType, " ", f.Remote, " ", f.Size)
		}
		if question != "" {
			got += " answers " + question
		}
		if got != tt.want {
			t.Errorf("%d = %q, want %q", i, got, tt.want)
		}
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	l, s := start(func(s *fakeSite) {
		c := direct()
		c.LastReadAt.Time = time.Now().Add(-time.Hour)
		old := direct()
		old.LastActivityAt.Time = time.Now().Add(-60 * 24 * time.Hour)
		s.list = []linkedingo.Conversation{c, old}
		for i, age := range []time.Duration{time.Minute, 2 * time.Hour, 60 * 24 * time.Hour} {
			m := message(fmt.Sprint(i), "ALICE", fmt.Sprint(i))
			m.DeliveredAt.Time = time.Now().Add(-age)
			s.messages = append(s.messages, m)
		}
	})
	saved := 0
	l.save = func() error {
		if saved++; saved == 2 {
			return errors.New("no disk")
		}
		return nil
	}
	var got []connector.Event
	err := l.Run(t.Context(), func(_ context.Context, e connector.Event) error {
		if _, ok := e.(connector.MessageReceived); ok {
			if got = append(got, e); len(got) == 2 {
				go s.emit(linkedingo.RealtimeEventTopicConversations, linkedingo.DecoratedEventData{}) // It asks for the changes.
			}
		}
		return nil
	})
	if text(got) != "alice to Alice: 1 true | alice to Alice: 0 false" || s.reads != 2 || err == nil || err.Error() != "no disk" {
		t.Errorf("history = %q after %d reads, %v", text(got), s.reads, err)
	}
}

func TestProblems(t *testing.T) {
	t.Parallel()
	problem := errors.New("problem")
	nothing := func(context.Context, connector.Event) error { return nil }
	l, _ := start(func(s *fakeSite) { s.link = problem })
	if err := l.Run(t.Context(), nothing); !errors.Is(err, problem) || errors.Is(err, connector.ErrLogin) {
		t.Errorf("no connection = %v", err)
	}
	l, _ = start(func(s *fakeSite) { s.err = problem })
	if err := l.Run(t.Context(), nothing); !errors.Is(err, problem) {
		t.Errorf("no chats = %v", err)
	}
	l, s := start(nil)
	if err := l.Run(t.Context(), func(ctx context.Context, _ connector.Event) error {
		go s.handlers.BadCredentials(ctx, problem)
		return nil
	}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a closed session = %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	l, s = start(nil)
	if _, err := l.OpenDirect(ctx, "ALICE"); !errors.Is(err, context.Canceled) {
		t.Errorf("no list = %v", err)
	}
	close(l.ready)
	if _, err := l.OpenDirect(t.Context(), "BOB"); err == nil || !strings.Contains(err.Error(), "on LinkedIn first") {
		t.Errorf("no chat = %v", err)
	}
	for _, f := range []connector.File{{MediaType: "image/png"}, {MediaType: "audio/mp4", Voice: true}, {MediaType: "audio/ogg", Voice: true}} {
		if _, err := l.Send(t.Context(), connector.Outgoing{ConversationID: "c", Files: []connector.File{f}}); err != nil {
			t.Error(err)
		}
	}
	if fmt.Sprint(s.kinds) != "[MESSAGING_PHOTO_ATTACHMENT VOICE_MESSAGE MESSAGING_FILE_ATTACHMENT]" || s.state != "" {
		t.Errorf("kinds = %v, state %q", s.kinds, s.state)
	}
	s.lost = true
	if _, err := l.Send(t.Context(), connector.Outgoing{ConversationID: "c"}); err == nil || !strings.Contains(err.Error(), "look at LinkedIn") {
		t.Errorf("no ID = %v", err)
	}
	if err := l.React(t.Context(), connector.Reaction{Remove: true}); err != nil {
		t.Error(err)
	}
	s.err = problem
	for name, err := range map[string]error{
		"send": second(l.Send(t.Context(), connector.Outgoing{})), "file": second(l.Send(t.Context(), connector.Outgoing{Files: []connector.File{{}}})), "read": l.MarkRead(t.Context(), "c", ""),
		"edit": l.Edit(t.Context(), connector.Edit{ExternalID: "m"}), "delete": l.Delete(t.Context(), "c", "m"),
	} {
		if !errors.Is(err, problem) {
			t.Errorf("%s = %v", name, err)
		}
	}
	for _, address := range []string{"http://x/f1", "file:///etc/passwd", "https://x/none", "%"} {
		if _, err := l.Download(t.Context(), address); err == nil {
			t.Errorf("%s works", address)
		}
	}
	if _, err := (&limited{left: 1}).Write([]byte("ab")); err == nil {
		t.Error("a large file works")
	}
}

func second[T any](_ T, err error) error { return err }

func TestLogin(t *testing.T) {
	t.Parallel()
	if (driver{}).Network() != "linkedin" || (driver{}).Form().Action != "" {
		t.Error("driver")
	}
	if _, err := (driver{}).Start(t.Context(), nil); err == nil {
		t.Error("a login without a password works")
	}
	now, err := readSession(copied)
	if err != nil {
		t.Fatal(err)
	}
	_, s := start(nil)
	step, err := connect(t.Context(), now, s)
	if err != nil || step.Address != "Ada Byron" {
		t.Fatalf("step = %+v, %v", step, err)
	}
	s.lost = true
	if _, err := connect(t.Context(), now, s); err == nil {
		t.Error("a login without a person works")
	}
	s.err = errors.New("401")
	if _, err := connect(t.Context(), now, s); err == nil {
		t.Error("wrong cookies work")
	}

	saved := 0
	c, err := driver{}.Open(step.Login, func(json.RawMessage) error { saved++; return nil })
	if err != nil || c.Network() != "linkedin" {
		t.Fatal(err)
	}
	var again login
	if err := json.Unmarshal(step.Login, &again); err != nil || again.Page != now.Page || again.Track != now.Track || again.Browser.Get("User-Agent") != "Mozilla/5.0 (Macintosh)" || again.Cookies.GetCookie("bcookie") != "v=2&1" {
		t.Errorf("the saved login = %+v, %v", again, err)
	}
	l := c.(*linkedIn)
	if err := l.save(); err != nil || saved != 0 {
		t.Errorf("save = %v, %d times without a change", err, saved)
	}
	for _, wrong := range []string{"[", "{}"} {
		if _, err := (driver{}).Open(json.RawMessage(wrong), nil); err == nil {
			t.Errorf("%s opens", wrong)
		}
	}
}

// Without a network, the login must end and tell the reason.
func TestLoginWithoutANetwork(t *testing.T) {
	t.Parallel()
	p, err := driver{}.Start(t.Context(), map[string]string{"request": copied})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	// The library tries again for a minute, so the user stops the login.
	short, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	for range 2 {
		if step, err := p.Next(short, connector.Step{}); err == nil {
			t.Errorf("step = %+v", step)
		}
		p.Close()
		short = t.Context()
	}
}

// copied is a request as Chrome copies it.
const copied = `curl 'https://www.linkedin.com/voyager/api/voyagerMessagingGraphQL/graphql?queryId=a&variables=(b:c)' \
  -H 'accept: application/graphql' \
  -b 'bcookie="v=2&1"; li_at=AQE; JSESSIONID="ajax:123"' \
  -H 'sec-ch-ua: "Chromium";v="143"' \
  -H 'user-agent: Mozilla/5.0 (Macintosh)' \
  -H 'x-li-page-instance: urn:li:page:d_flagship3_messaging;a==' \
  -H 'x-li-track: {"mpName":"voyager-web","mpVersion":"1.2"}' --compressed`

func TestReadSession(t *testing.T) {
	t.Parallel()
	firefox := strings.NewReplacer("-b '", "-H 'Cookie: ").Replace(copied)
	for name, command := range map[string]string{
		"Chrome": copied, "Firefox": firefox, "one line": strings.ReplaceAll(copied, "\n", ""),
	} {
		s, err := readSession(command)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if s.Cookies.GetCookie("li_at") != "AQE" || s.Cookies.GetCookie("JSESSIONID") != "ajax:123" || s.Page != "urn:li:page:d_flagship3_messaging;a==" ||
			s.Track != `{"mpName":"voyager-web","mpVersion":"1.2"}` || s.Browser.Get("Sec-Ch-Ua") != `"Chromium";v="143"` {
			t.Errorf("%s = %+v", name, s)
		}
	}
	for name, command := range map[string]string{
		"no command":       "li_at=AQE",
		"a different site": strings.Replace(copied, "www.linkedin.com", "example.com", 1),
		"no session":       strings.Replace(copied, "li_at=AQE; ", "", 1),
		"no value":         "curl 'https://www.linkedin.com/' -b",
	} {
		if s, err := readSession(command); err == nil {
			t.Errorf("%s = %+v", name, s)
		}
	}
}

// The window of an app gives no header of the page of LinkedIn.
func TestReadSessionOfAWindow(t *testing.T) {
	t.Parallel()
	s, err := readSession("Cookie: li_at=AQE; JSESSIONID=\"ajax:123\"\nUser-Agent: Mozilla/5.0 (Linux; wv)")
	if err != nil || s.Cookies.GetCookie("JSESSIONID") != "ajax:123" || s.Page != "" || s.Track != "" || s.Browser.Get("User-Agent") != "Mozilla/5.0 (Linux; wv)" {
		t.Errorf("session = %+v, %v", s, err)
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	l, s := start(func(s *fakeSite) {
		s.older = true
		for i, age := range []time.Duration{40, 50, 1} {
			m := message(fmt.Sprint(i), "ALICE", fmt.Sprint(i))
			m.DeliveredAt.Time = time.Now().Add(-age * 24 * time.Hour)
			s.messages = append(s.messages, m)
		}
	})
	c := direct()
	id := c.EntityURN.String()
	l.keep(c)
	l.remember(id, "the last one")
	page, err := l.Older(t.Context(), id, connector.Place{At: time.Now().Add(-30 * 24 * time.Hour)})
	if err != nil || text(page.Events) != "alice to Alice: 1 true | alice to Alice: 0 true" || page.Next == nil || l.last[id] != "the last one" {
		t.Fatalf("page = %q, %v, %v", text(page.Events), page.Next, err)
	}
	if page, err := l.Older(t.Context(), id, *page.Next); err != nil || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	if _, err := l.Older(t.Context(), "unknown", connector.Place{}); err == nil {
		t.Error("an unknown chat is not an error")
	}
	s.err = errors.New("no network")
	if _, err := l.Older(t.Context(), id, connector.Place{At: time.Now()}); err == nil {
		t.Error("a problem of LinkedIn is not an error")
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	l, s := start(nil)
	const root, end = "https://media.licdn.com/alice", "/800.jpg?time=1"
	s.files[root+end] = []byte("jpeg")
	photo := func(r connector.PhotoRequest) connector.Photo {
		t.Helper()
		p, err := l.Photo(t.Context(), r)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	who := connector.PhotoRequest{Address: "ALICE"}
	if _, err := l.Photo(t.Context(), who); err == nil {
		t.Error("no error for a person that is not known")
	}
	l.contact(member("ALICE", "Alice"))
	if p := photo(who); p.Version != "" {
		t.Errorf("no photo = %+v", p)
	}
	with := func(root string) {
		m := member("ALICE", "Alice")
		m.ParticipantType.Member.ProfilePicture = &linkedingo.VectorImage{RootURL: root, Artifacts: []linkedingo.VectorArtifact{{Height: 800, FileIdentifyingURLPathSegment: end}}}
		l.contact(m)
	}
	with(root)
	p := photo(who)
	if string(p.Data) != "jpeg" || p.Version != "/alice/800.jpg" {
		t.Errorf("photo = %+v", p)
	}
	if again := photo(connector.PhotoRequest{Address: "ALICE", Version: p.Version}); again.Data != nil || again.Version != p.Version {
		t.Errorf("the same photo = %+v", again)
	}
	if p := photo(connector.PhotoRequest{ConversationID: "x"}); p.Version != "" {
		t.Errorf("photo of a group = %+v", p)
	}
	with("https://photos.example/alice") // The session of the user goes to LinkedIn only.
	if p := photo(who); p.Version != "" {
		t.Errorf("a photo at a different place = %+v", p)
	}
	with(root + "/gone")
	if _, err := l.Photo(t.Context(), who); err == nil {
		t.Error("no error without a file")
	}
}

func TestChangeGroup(t *testing.T) {
	t.Parallel()
	l, s := start(nil)
	for _, g := range []connector.GroupChange{{Rename: "Trip"}, {Add: "BOB"}, {Remove: "ALICE"}} {
		g.ConversationID = "urn:li:msg_conversation:(urn:li:fsd_profile:ME,2)"
		if err := l.ChangeGroup(t.Context(), g); err != nil {
			t.Error(err)
		}
	}
	if got := strings.Join(s.changes, "|"); got != "urn:li:msg_conversation:(urn:li:fsd_profile:ME,2) is Trip|add BOB|remove ALICE" {
		t.Errorf("changes = %q", got)
	}
	if err := l.ChangeGroup(t.Context(), connector.GroupChange{Leave: true}); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("leave = %v", err)
	}
}

func (s *fakeSite) BlockUser(_ context.Context, person linkedingo.URN, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocked, s.name = append(s.blocked, person), name
	return s.err
}

func (s *fakeSite) GetBlockedUsers(context.Context) ([]linkedingo.URN, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blocked, s.err
}

func TestBlock(t *testing.T) {
	t.Parallel()
	l, s := start(nil)
	l.chats["1"] = direct()
	if err := l.SetBlocked(t.Context(), "ALICE", true); err != nil || s.name != "Alice" || s.blocked[0] != linkedingo.NewURN("ALICE").AsFsdProfile() {
		t.Errorf("block = %v %q, %v", s.blocked, s.name, err)
	}
	s.blocked = append(s.blocked, linkedingo.NewURN("BOB").AsFsdProfile())
	people, err := l.Blocked(t.Context())
	if err != nil || len(people) != 2 || people[0].Address != "ALICE" || people[0].Name != "Alice" || people[1].Address != "BOB" || people[1].Name != "LinkedIn member" {
		t.Errorf("blocked = %+v, %v", people, err)
	}
	s.err = errors.New("boom")
	if _, err := l.Blocked(t.Context()); !errors.Is(err, s.err) {
		t.Errorf("error = %v", err)
	}
}

// A message of the history has only the number of its reactions.
func TestOldReactions(t *testing.T) {
	t.Parallel()
	alice, bob := member("ALICE", "Alice"), member("BOB", "Bob")
	summary := func(count int, mine bool) []linkedingo.ReactionSummary {
		return []linkedingo.ReactionSummary{{Emoji: "👍", Count: count, ViewerReacted: mine}}
	}
	for _, tt := range []struct {
		name      string
		group     bool
		reactions []linkedingo.ReactionSummary
		reactors  []linkedingo.MessagingParticipant
		want      string
	}{
		{"none", false, nil, nil, ""},
		{"the owner", false, summary(1, true), nil, " | me 👍 true | map[👍:1]"},
		{"the two people of a direct chat", false, summary(2, true), nil, " | me 👍 true | Alice 👍 true | map[👍:2]"},
		{"the owner in a group", true, summary(1, true), nil, " | me 👍 true | map[👍:1]"},
		{"a group", true, summary(3, true), []linkedingo.MessagingParticipant{member("ME", "Me"), alice, bob}, " | me 👍 true | map[👍:3] | Alice 👍 true | Bob 👍 true | map[👍:3]"},
		{"a group without an answer", true, summary(3, false), nil, " | map[👍:3]"},
	} {
		l, s := start(func(s *fakeSite) { s.older, s.reactors = true, tt.reactors })
		m := message("1", "ALICE", "hi")
		m.DeliveredAt.Time, m.ReactionSummaries = time.Now().Add(-time.Hour), tt.reactions
		s.messages = []linkedingo.Message{m}
		c := direct()
		if tt.group {
			c.ConversationParticipants, c.GroupChat = append(c.ConversationParticipants, bob), true
		}
		l.keep(c)
		page, err := l.Older(t.Context(), c.EntityURN.String(), connector.Place{At: time.Now()})
		all := slices.Concat(page.Events, answers(t, l))
		_, got, _ := strings.Cut(text(all), "hi true")
		if err != nil || got != tt.want {
			t.Errorf("%s: %q, %v, want %q", tt.name, got, err, tt.want)
		}
	}
}

// answers gives the people of the reactions that wait for a request.
func answers(t *testing.T, l *linkedIn) (all []connector.Event) {
	t.Helper()
	out := make(chan []connector.Event, 1)
	for len(l.asks) > 0 {
		if err := l.askWhoReacted(t.Context(), <-l.asks, out); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-out:
			all = append(all, got...)
		default:
		}
	}
	return all
}

// Too many requests can close the session, so Tutti asks only for what changed.
func TestFewRequestsForReactions(t *testing.T) {
	t.Parallel()
	l, s := start(func(s *fakeSite) { s.reactors = []linkedingo.MessagingParticipant{member("ALICE", "Alice")} })
	m := message("1", "ALICE", "hi")
	m.Conversation.GroupChat = true
	read := func(count int) {
		m.ReactionSummaries = []linkedingo.ReactionSummary{{Emoji: "👍", Count: count}, {Emoji: "🎉", Count: 1}}
		l.oldReactions(m)
	}
	for i, tt := range []struct{ count, asked int }{{1, 2}, {1, 2}, {2, 4}} {
		read(tt.count)
		if answers(t, l); s.asked != tt.asked {
			t.Errorf("read %d: %d requests, want %d", i, s.asked, tt.asked)
		}
	}
	s.reactors = nil
	read(3)
	read(4)
	if answers(t, l); s.asked != 5 {
		t.Errorf("%d requests, but LinkedIn refused the first one of the new ones", s.asked)
	}
}

// The messages do not wait for the people of their reactions.
func TestHistoryAsksWhoReacted(t *testing.T) {
	t.Parallel()
	l, _ := start(func(s *fakeSite) {
		c := direct()
		c.GroupChat, c.LastReadAt.Time = true, time.Now()
		s.list = []linkedingo.Conversation{c}
		s.reactors = []linkedingo.MessagingParticipant{member("ALICE", "Alice")}
		for _, id := range []string{"1", "2"} {
			m := message(id, "ALICE", id)
			m.ReactionSummaries = []linkedingo.ReactionSummary{{Emoji: "👍", Count: 1}}
			s.messages = append(s.messages, m)
		}
	})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var got []string
	_ = l.Run(ctx, func(_ context.Context, e connector.Event) error {
		switch e := e.(type) {
		case connector.MessageReceived:
			got = append(got, e.Body)
		case connector.ReactionChanged:
			if got = append(got, e.From.Name); len(got) == 4 {
				stop()
			}
		}
		return nil
	})
	if want := []string{"1", "2", "Alice", "Alice"}; !slices.Equal(got, want) {
		t.Errorf("events = %q", got)
	}
}
