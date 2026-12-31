package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	pb "github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/proto"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/core"
)

func TestContract(t *testing.T) {
	t.Parallel()
	s := start(t)
	for _, c := range s.chats {
		c.hidden = true // The start of a run reads the new messages one more time.
	}
	contracttest.Run(t, s.connector(), alice)
}

const copied = `curl 'https://chat.google.com/u/0/app' -H 'User-Agent: Firefox' -H 'Cookie: SID=a; HSID=b; SSID=c; OSID=d; COMPASS=page=1; __Secure-1PSIDTS=old; COMPASS=general=2'`

func TestLogin(t *testing.T) {
	t.Parallel()
	s := start(t)
	log := func(request, key string) (connector.Step, error) {
		p, err := driver{s.web(), key}.Start(t.Context(), map[string]string{"request": request})
		if err != nil {
			return connector.Step{}, err
		}
		defer p.Close()
		return p.Next(t.Context(), connector.Step{})
	}
	for name, x := range map[string]struct{ request, key, want string }{
		"no request":  {"SID", "key", "Copy as cURL"},
		"no session":  {strings.Replace(copied, "OSID=d", "a=b", 1), "key", "no cookie OSID"},
		"no key":      {copied, "", "has no key of the page"},
		"a wrong key": {copied, "other", "refused the key"},
	} {
		if _, err := log(x.request, x.key); err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	step, err := log("Cookie: SID=a; HSID=b; SSID=c; OSID=d; COMPASS=general=2; __Secure-1PSIDTS=old\nUser-Agent: Firefox", "key")
	if err != nil || step.Address != "ada@example.com" {
		t.Fatalf("login = %+v, %v", step, err)
	}
	var l login
	if err := json.Unmarshal(step.Login, &l); err != nil || l.Me != me || l.Cookies["COMPASS"] != "general=2" {
		t.Errorf("login = %+v, %v", l, err)
	}
	s.mu.Lock()
	s.page = `<script>window.WIZ_global_data = {"qwAQke":"AccountsSignInUi"};</script>`
	s.mu.Unlock()
	if _, err := log(copied, "key"); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("an ended session = %v", err)
	}
	s.mu.Lock()
	s.page = "something else"
	s.mu.Unlock()
	if _, err := log(copied, "key"); err == nil || errors.Is(err, connector.ErrLogin) {
		t.Errorf("a new page = %v", err)
	}
}

func TestTheLibraryHasTheKey(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "key.txt")
	if out, err := exec.CommandContext(t.Context(), "../../scripts/get-googlechat-key.sh", file).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	key, err := os.ReadFile(file)
	if err != nil || len(key) != 39 {
		t.Errorf("the key has %d characters, %v", len(key), err)
	}
	if got := pageKey(); got != "" && got != string(key) {
		t.Error("the build has an old key")
	}
}

func TestTheSessionKeepsItsNewCookies(t *testing.T) {
	t.Parallel()
	s := start(t)
	data, _ := json.Marshal(login{browser(), me})
	var saved []login
	c, err := driver{s.web(), "key"}.Open(data, func(text json.RawMessage) error {
		var l login
		saved = append(saved, l)
		return json.Unmarshal(text, &saved[len(saved)-1])
	})
	if err != nil {
		t.Fatal(err)
	}
	s.set = []string{"__Secure-1PSIDTS=new; Domain=.google.com; Secure", "SID=; Max-Age=0", "SID=x; Expires=Thu, 01 Jan 1970 00:00:00 GMT"}
	for range 2 {
		if _, err := c.OpenDirect(t.Context(), alice); err != nil {
			t.Fatal(err)
		}
		if err := c.Typing(t.Context(), dm); err != nil {
			t.Fatal(err)
		}
	}
	if len(saved) != 1 || saved[0].Me != me || saved[0].Cookies["__Secure-1PSIDTS"] != "new" || saved[0].Cookies["SID"] != "a" {
		t.Errorf("saved = %+v", saved)
	}
	if s.cookies != "SID=a; __Secure-1PSIDTS=new" {
		t.Errorf("cookies = %q", s.cookies)
	}
	full := errors.New("the disk is full")
	s.set = []string{"SID=b"}
	if err := newClient(browser(), func(session) error { return full }, s.web()).signIn(t.Context()); !errors.Is(err, full) {
		t.Errorf("without a place for the cookies = %v", err)
	}
	for _, text := range []string{"{", "{}"} {
		if _, err := (driver{}).Open(json.RawMessage(text), nil); err == nil {
			t.Errorf("%s opens", text)
		}
	}
}

func TestOnlyGoogleGetsARequest(t *testing.T) {
	t.Parallel()
	c := start(t).connector()
	for _, address := range []string{"http://chat.google.com/", "https://example.com/", "https://notgoogle.com/", "https://google.com.example.com/", ":"} {
		if _, err := c.Download(t.Context(), address); err == nil {
			t.Errorf("%s gets the session", address)
		}
	}
}

func note(start, length int32, kind any) *pb.Annotation {
	a := &pb.Annotation{StartIndex: &start, Length: &length}
	switch x := kind.(type) {
	case *pb.UserMentionMetadata:
		a.Metadata = &pb.Annotation_UserMentionMetadata{UserMentionMetadata: x}
	case *pb.UrlMetadata:
		a.Metadata = &pb.Annotation_UrlMetadata{UrlMetadata: x}
	case *pb.VideoCallMetadata:
		a.Metadata = &pb.Annotation_VideoCallMetadata{VideoCallMetadata: x}
	case *pb.DriveMetadata:
		a.Metadata = &pb.Annotation_DriveMetadata{DriveMetadata: x}
	case *pb.YoutubeMetadata:
		a.Metadata = &pb.Annotation_YoutubeMetadata{YoutubeMetadata: x}
	case *pb.UploadMetadata:
		a.Metadata = &pb.Annotation_UploadMetadata{UploadMetadata: x}
	}
	return a
}

func TestReadText(t *testing.T) {
	t.Parallel()
	link := func(address string) *pb.UrlMetadata { return &pb.UrlMetadata{Url: &pb.Url{Url: &address}} }
	all := &pb.UserMentionMetadata{Type: pb.UserMentionMetadata_MENTION_ALL.Enum()}
	who := func(id string) *pb.UserMentionMetadata {
		return &pb.UserMentionMetadata{Type: pb.UserMentionMetadata_MENTION.Enum(), Id: user(id)}
	}
	at := func(start, length int, m connector.Mention) connector.Mention {
		m.Part = core.Part{Start: start, Length: length}
		return m
	}
	for name, x := range map[string]struct {
		text     string
		notes    []*pb.Annotation
		want     string
		mentions []connector.Mention
	}{
		"plain": {"Hello", nil, "Hello", nil},
		"people": {
			"🎉 @Bob and @Ada, @all",
			[]*pb.Annotation{note(12, 4, who(me)), note(3, 4, who(bob)), note(18, 4, all)},
			"🎉 @Bob and @Ada, @all",
			[]connector.Mention{at(3, 4, connector.Mention{Address: bob}), at(12, 4, connector.Mention{Address: me, Owner: true}), at(18, 4, connector.Mention{Everyone: true})},
		},
		"a wrong place": {"Hi", []*pb.Annotation{note(1, 9, who(bob))}, "Hi", nil},
		"a hidden link": {"my bank, example.com", []*pb.Annotation{note(3, 4, link("https://example.org/")), note(9, 11, link("http://example.com/"))}, "my bank (https://example.org/), http://example.com/", nil},
		"cards": {
			"",
			[]*pb.Annotation{
				note(0, 0, link("https://example.com/")),
				note(0, 0, &pb.VideoCallMetadata{MeetingSpace: &pb.MeetingSpace{MeetingUrl: proto.String("https://meet.google.com/a")}}),
				note(0, 0, &pb.DriveMetadata{Id: proto.String("d")}),
				note(0, 0, &pb.YoutubeMetadata{Id: proto.String("y")}),
				note(0, 0, &pb.UploadMetadata{ClonedDriveId: proto.String("c")}),
				note(0, 0, &pb.UrlMetadata{}),
			},
			"https://example.com/\nhttps://meet.google.com/a\nhttps://drive.google.com/open?id=d\nhttps://www.youtube.com/watch?v=y\nhttps://drive.google.com/open?id=c", nil,
		},
	} {
		text, mentions := readText(&pb.Message{TextBody: &x.text, Annotations: x.notes}, me)
		if text != x.want || !slices.Equal(mentions, x.mentions) {
			t.Errorf("%s = %q, %+v", name, text, mentions)
		}
	}
}

// received returns the next event, which is a message.
func received(t *testing.T, from <-chan connector.Event) connector.MessageReceived {
	t.Helper()
	e, ok := next(t, from).(connector.MessageReceived)
	if !ok {
		t.Fatalf("no message, but %T", e)
	}
	return e
}

func TestTheEvents(t *testing.T) {
	t.Parallel()
	s := start(t)
	events, _ := s.run(t, s.connector())
	first := s.say(space, "", bob, "Who has a rope?", nil)
	got := received(t, events)
	id := first.GetId().GetMessageId()
	if got.Conversation.Title != "Climbing" || len(got.Conversation.Members) != 2 || got.Sender.Name != "Bob" || got.ExternalID != id+"/"+id || got.ReplyTo != "" || got.Seen || got.Mentioned {
		t.Errorf("message = %+v", got)
	}
	s.say(space, id, alice, "Me", nil)
	if got := received(t, events); got.ReplyTo != id+"/"+id || !strings.HasPrefix(got.ExternalID, id+"/") {
		t.Errorf("an answer in a thread = %+v", got)
	}
	s.say(space, "", alice, "And you?", func(m *pb.Message) {
		m.ReplyTo = &pb.ReplyToMessage{Id: &pb.MessageId{MessageId: &id}, SenderId: user(me)}
	})
	if got := received(t, events); got.ReplyTo != id+"/"+id || !got.Mentioned {
		t.Errorf("an answer with a quote = %+v", got)
	}
	s.say(dm, "", me, "", nil)
	if got := received(t, events); got.Sender != nil || got.Conversation.Peer.Address != alice || got.Body != onlyThere || got.Ref != "" {
		t.Errorf("a message of the owner = %+v", got)
	}

	at := first.GetCreateTime()
	message := &pb.MessageId{MessageId: &id}
	emoji := func(from, unicode string) *pb.Event_EventBody {
		return &pb.Event_EventBody{Type: &pb.Event_EventBody_MessageReaction{MessageReaction: &pb.MessageReactionEvent{MessageId: message, UserId: user(from), Emoji: &pb.Emoji{Content: &pb.Emoji_Unicode{Unicode: unicode}}, Type: pb.MessageReactionEvent_ADD.Enum()}}}
	}
	writes := func(from string, state pb.TypingState) *pb.Event_EventBody {
		return &pb.Event_EventBody{Type: &pb.Event_EventBody_TypingStateChanged{TypingStateChanged: &pb.TypingStateChangedEvent{UserId: user(from), State: &state, Context: &pb.TypingContext{Context: &pb.TypingContext_TopicId{TopicId: &pb.TopicId{GroupId: groupID(space)}}}}}}
	}
	for _, body := range []*pb.Event_EventBody{
		emoji(bob, ""), // A picture that a company added.
		emoji(bob, "👍"),
		writes(me, pb.TypingState_TYPING),
		writes(bob, pb.TypingState_STOPPED),
		writes(bob, pb.TypingState_TYPING),
		{Type: &pb.Event_EventBody_ReadReceiptChanged{ReadReceiptChanged: &pb.ReadReceiptChangedEvent{ReadReceiptSet: &pb.ReadReceiptSet{ReadReceipts: []*pb.ReadReceipt{
			{User: &pb.User{UserId: user(me)}, ReadTimeMicros: &at}, {User: &pb.User{UserId: user(bob)}, ReadTimeMicros: &at},
		}}}}},
		{Type: &pb.Event_EventBody_GroupViewed{GroupViewed: &pb.GroupViewedEvent{ViewTime: &at}}},
		{Type: &pb.Event_EventBody_MessageDeleted{MessageDeleted: &pb.MessageDeletedEvent{MessageId: message, Timestamp: &at}}},
	} {
		s.show(space, body)
	}
	if e, ok := next(t, events).(connector.ReactionChanged); !ok || e.From.Name != "Bob" || e.Emoji != "👍" || e.ExternalID != id+"/"+id {
		t.Errorf("reaction = %+v", e)
	}
	if e, ok := next(t, events).(connector.Typing); !ok || e.ConversationID != space || e.From.Name != "Bob" {
		t.Errorf("typing = %+v", e)
	}
	if e, ok := next(t, events).(connector.MessagesRead); !ok || e.ByOwner || e.From.Name != "Bob" || e.SentAt.UnixMicro() != at {
		t.Errorf("read = %+v", e)
	}
	if e, ok := next(t, events).(connector.MessagesRead); !ok || !e.ByOwner || e.SentAt.UnixMicro() != at {
		t.Errorf("own read = %+v", e)
	}
	if e, ok := next(t, events).(connector.MessageDeleted); !ok || e.ExternalID != id+"/"+id {
		t.Errorf("deletion = %+v", e)
	}
}

// Google writes each emoji without the mark for its colored form.
func TestAReactionComesBackAsItLeft(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := s.connector()
	events, _ := s.run(t, c)
	s.say(dm, "", alice, "Hi", nil)
	id := received(t, events).ExternalID
	for _, emoji := range []string{"❤️", "❤️‍🔥", "👍"} {
		if err := c.React(t.Context(), connector.Reaction{ConversationID: dm, ExternalID: id, Emoji: emoji}); err != nil {
			t.Fatal(err)
		}
		if e, ok := next(t, events).(connector.ReactionChanged); !ok || e.Emoji != emoji || e.From != nil {
			t.Errorf("%q comes back as %+v", emoji, e)
		}
	}
}

// An event does not always tell the topic of its message.
func TestAnEventFindsAnOlderAnswer(t *testing.T) {
	t.Parallel()
	s := start(t)
	head := s.put(space, "", bob, "Who?", nil).GetId().GetMessageId()
	answer := s.put(space, head, bob, "Me", nil).GetId().GetMessageId()
	s.chats[space].hidden = true // The start of a run does not read them.
	events, _ := s.run(t, s.connector())
	remove := func(message string) {
		s.show(space, &pb.Event_EventBody{Type: &pb.Event_EventBody_MessageDeleted{MessageDeleted: &pb.MessageDeletedEvent{MessageId: &pb.MessageId{MessageId: &message}}}})
	}
	s.show(space, &pb.Event_EventBody{Type: &pb.Event_EventBody_MessageReaction{MessageReaction: &pb.MessageReactionEvent{
		MessageId: &pb.MessageId{MessageId: &answer}, UserId: user(bob), Emoji: &pb.Emoji{Content: &pb.Emoji_Unicode{Unicode: "👍"}},
	}}})
	if e, ok := next(t, events).(connector.ReactionChanged); !ok || e.ExternalID != head+"/"+answer {
		t.Errorf("reaction = %+v", e)
	}
	remove(answer)
	if e, ok := next(t, events).(connector.MessageDeleted); !ok || e.ExternalID != head+"/"+answer {
		t.Errorf("deletion = %+v", e)
	}
	if n := s.called("list_topics"); n != 1 {
		t.Errorf("Tutti read the chat %d times", n)
	}
	remove("older")
	if e, ok := next(t, events).(connector.MessageDeleted); !ok || e.ExternalID != "older/older" {
		t.Errorf("the deletion of a message that is not there = %+v", e)
	}
}

func TestARefusedNameComesLater(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := s.connector()
	s.fail("get_members", http.StatusForbidden)
	for _, want := range []string{"Google Chat user", "Alice Martin"} {
		chat, err := c.conversation(t.Context(), dm)
		if err != nil || chat.Peer.Name != want {
			t.Errorf("chat = %+v, %v", chat.Peer, err)
		}
	}
}

func TestAGroupGetsItsNewName(t *testing.T) {
	t.Parallel()
	s := start(t)
	events, _ := s.run(t, s.connector())
	title := func(want string) {
		t.Helper()
		s.say(space, "", bob, "Hi", nil)
		if got := received(t, events); got.Conversation.Title != want {
			t.Errorf("title = %q, not %q", got.Conversation.Title, want)
		}
	}
	rename := func(name string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.chats[space].group.Name = &name
	}
	title("Climbing")
	rename("Ropes")
	s.show(space, &pb.Event_EventBody{Type: &pb.Event_EventBody_GroupUpdated{GroupUpdated: &pb.GroupUpdatedEvent{}}})
	title("Ropes")
	rename("")
	s.say(space, "", bob, "", func(m *pb.Message) { m.MessageType = pb.Message_SYSTEM_MESSAGE.Enum() })
	title("Alice Martin, Bob")
}

func TestTheLastMessagesArriveAtTheStart(t *testing.T) {
	t.Parallel()
	s := start(t)
	long := time.Now().AddDate(0, 0, -40).UnixMicro()
	s.put(space, "", bob, "old", func(m *pb.Message) { m.CreateTime = &long })
	first := s.put(space, "", bob, "one", nil)
	s.put(dm, "", alice, "from a blocked person", nil)
	s.chats[dm].hidden = true
	s.put(space, first.GetId().GetMessageId(), alice, "three", func(m *pb.Message) { m.LastEditTime = m.CreateTime })
	s.put(space, "", bob, "gone", func(m *pb.Message) { m.DeleteTime = m.CreateTime })
	s.chats[space].read = first.GetCreateTime()
	events, end := s.run(t, s.connector())
	if got := received(t, events); got.Body != "one" || !got.Seen {
		t.Errorf("first = %+v", got)
	}
	if got := received(t, events); got.Body != "three" || got.Seen {
		t.Errorf("second = %+v", got)
	}
	if e, ok := next(t, events).(connector.MessageEdited); !ok || e.Body != "three" {
		t.Errorf("edit = %+v", e)
	}
	if e, ok := next(t, events).(connector.MessageDeleted); !ok {
		t.Errorf("deletion = %+v", e)
	}

	// Google closes each answer after some time, and the events continue.
	s.cut <- "end"
	s.say(space, "", bob, "four", nil)
	if got := received(t, events); got.Body != "four" {
		t.Errorf("after the end of an answer = %+v", got)
	}
	// A new session starts with what arrived between the two.
	time.Sleep(idle) // A session that ends at once is a problem.
	s.mu.Lock()
	s.put(dm, "", alice, "five", nil)
	s.chats[dm].hidden = false
	s.mu.Unlock()
	s.cut <- "forget"
	for {
		if got, ok := next(t, events).(connector.MessageReceived); ok && got.Body == "five" {
			break
		}
	}
	s.cut <- "forget"
	if err := next(t, end); !errors.Is(err, errExpired) {
		t.Errorf("two short sessions = %v", err)
	}
}

func TestAProblemOfTheConnectionEndsTheRun(t *testing.T) {
	t.Parallel()
	older := &pb.MessageId{MessageId: proto.String("older")}
	for name, x := range map[string]struct {
		before func(*server)
		after  func(*server)
		want   string
	}{
		"an ended session": {before: func(s *server) { s.page = `>window.WIZ_global_data = {"qwAQke":"AccountsSignInUi"};</script>` }, want: "log in again"},
		"no list":          {before: func(s *server) { s.status["paginated_world"] = 500 }, want: "answers 500"},
		"no messages": {before: func(s *server) {
			s.put(space, "", bob, "Hi", nil)
			s.status["list_topics"] = 500
		}, want: "answers 500"},
		"no topic of a reaction": {after: func(s *server) {
			s.fail("list_topics", 500)
			s.show(space, &pb.Event_EventBody{Type: &pb.Event_EventBody_MessageReaction{MessageReaction: &pb.MessageReactionEvent{MessageId: older, Emoji: &pb.Emoji{Content: &pb.Emoji_Unicode{Unicode: "👍"}}}}})
		}, want: "answers 500"},
		"no topic of a deletion": {after: func(s *server) {
			s.fail("list_topics", 500)
			s.show(space, &pb.Event_EventBody{Type: &pb.Event_EventBody_MessageDeleted{MessageDeleted: &pb.MessageDeletedEvent{MessageId: older}}})
		}, want: "answers 500"},
		"no events":       {before: func(s *server) { s.status["events"] = 503 }, want: "answers 503"},
		"no session":      {before: func(s *server) { s.status["register"] = 503 }, want: "answers 503"},
		"silence":         {after: func(s *server) { s.mute.Store(true) }, want: "sends nothing"},
		"a broken answer": {after: func(s *server) { s.cut <- "break" }, want: "INTERNAL_ERROR"},
		"no people": {after: func(s *server) {
			s.fail("get_group", 500)
			s.say(space, "", bob, "Hi", nil)
		}, want: "answers 500"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t)
			if x.before != nil {
				x.before(s)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err := s.connector().Run(ctx, func(_ context.Context, e connector.Event) error {
				if _, ok := e.(connector.Connected); ok && x.after != nil {
					x.after(s)
				}
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), x.want) {
				t.Errorf("Run = %v", err)
			}
		})
	}
}

func TestAChatThatIsNotThereIsNoProblem(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.put(space, "", bob, "lost", nil)
	s.status["list_topics"] = http.StatusNotFound
	events, _ := s.run(t, s.connector())
	s.fail("get_group", http.StatusForbidden)
	s.say(space, "", bob, "lost too", nil)
	s.say(space, "", "99", "Hi", nil)
	if got := received(t, events); got.Body != "Hi" || got.Sender.Name != "Google Chat user" {
		t.Errorf("message = %+v", got)
	}
}

func TestSend(t *testing.T) {
	t.Parallel()
	s := start(t)
	head := s.say(space, "", bob, "Who?", nil).GetId().GetMessageId()
	answer := s.say(space, head, bob, "Me", nil).GetId().GetMessageId()
	page := s.page
	c := s.connector() // It did not see these messages.
	last := func() *pb.Message { return s.message(&pb.MessageId{MessageId: proto.String(s.lastID())}) }
	send := func(m connector.Outgoing) error {
		t.Helper()
		m.Ref, m.ConversationID = "a", space
		id, err := c.Send(t.Context(), m)
		if err == nil && !strings.HasSuffix(id, "/"+s.lastID()) {
			t.Errorf("Send = %q, but the message is %q", id, s.lastID())
		}
		return err
	}
	if err := send(connector.Outgoing{Body: "in the thread", ReplyTo: head + "/" + answer}); err != nil {
		t.Fatal(err)
	}
	if m := last(); m.GetId().GetParentId().GetTopicId().GetTopicId() != head || m.GetReplyTo().GetId().GetMessageId() != answer || m.GetReplyTo().GetCreateTime() == 0 {
		t.Errorf("an answer in the thread = %v", m)
	}
	if err := send(connector.Outgoing{Body: "in the chat", ReplyTo: head + "/" + head}); err != nil {
		t.Fatal(err)
	}
	if m := last(); m.GetId().GetParentId().GetTopicId().GetTopicId() == head || m.GetReplyTo().GetId().GetMessageId() != head {
		t.Errorf("an answer in the chat = %v", m)
	}
	// The name of the contact stays in Tutti.
	if err := send(connector.Outgoing{Body: "Hi @My climber", Mentions: []connector.Mention{{Part: core.Part{Start: 3, Length: 11}, Address: bob}}}); err != nil {
		t.Fatal(err)
	}
	if m := last(); m.GetTextBody() != "Hi @Bob" || m.GetAnnotations()[0].GetLength() != 4 {
		t.Errorf("a mention = %v", m)
	}

	before := s.lastID()
	if err := send(connector.Outgoing{Body: "no", ReplyTo: head + "/other"}); err == nil {
		t.Error("an answer to nothing works")
	}
	for status, want := range map[int]string{-1: errLost.Error(), 500: errLost.Error(), 403: "does not permit"} {
		n := s.called("create_topic")
		s.fail("create_topic", status)
		if err := send(connector.Outgoing{Body: "no"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Send after %d = %v", status, err)
		}
		if again := s.called("create_topic") - n; again != 1 {
			t.Errorf("Tutti sent the message %d times after %d", again, status)
		}
	}
	for what, status := range map[string]int{"uploads": 500, "create_topic": 401} {
		s.fail(what, status)
		s.page = "" // A new token does not come.
		if err := send(connector.Outgoing{Body: "no", Files: []connector.File{{Name: "a"}}}); err == nil {
			t.Errorf("Send without %s works", what)
		}
	}
	s.page = page
	s.fail("get_members", 500)
	if err := send(connector.Outgoing{Body: "@Alice", Mentions: []connector.Mention{{Part: core.Part{Length: 6}, Address: alice}}}); err == nil {
		t.Error("a mention without a name works")
	}
	if s.lastID() != before {
		t.Error("a message left")
	}
	// Google refuses a token that is too old, and takes the next one.
	c.token.Store("old")
	if err := send(connector.Outgoing{Body: "yes"}); err != nil || last().GetTextBody() != "yes" {
		t.Errorf("Send with an old token = %v", err)
	}
}

func TestTheTokenStaysOnTheSite(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.store = "https://drive.googleusercontent.com"
	if _, err := s.connector().upload(t.Context(), "alice", connector.File{Name: "a", Data: []byte("a")}); err != nil {
		t.Error(err)
	}
}

func (s *server) lastID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := ""
	for _, c := range s.chats {
		for _, t := range c.topics {
			for _, m := range t.Replies {
				id = max(id, m.GetId().GetMessageId())
			}
		}
	}
	return id
}

func TestChanges(t *testing.T) {
	t.Parallel()
	s := start(t)
	c, ctx := s.connector(), t.Context()
	// An edit keeps the file, and a picture has its own address.
	id, err := c.Send(ctx, connector.Outgoing{Ref: "a", ConversationID: dm, Body: "one", Files: []connector.File{{Name: "a.png", MediaType: "image/png", Data: []byte("png")}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Edit(ctx, connector.Edit{ConversationID: dm, ExternalID: id, Body: "two"}); err != nil {
		t.Fatal(err)
	}
	m, err := c.find(ctx, dm, id)
	if err != nil || m.GetTextBody() != "two" || len(readFiles(m)) != 1 || !strings.Contains(readFiles(m)[0].Remote, "FIFE_URL") {
		t.Errorf("after the edit = %v, %v", m, err)
	}
	if err := c.Edit(ctx, connector.Edit{ConversationID: dm, ExternalID: "a/b", Body: "two"}); err == nil {
		t.Error("the edit of nothing works")
	}
	s.fail("delete_message", http.StatusNotFound)
	if err := c.Delete(ctx, dm, id); err != nil {
		t.Errorf("the second deletion = %v", err)
	}
	if err := c.React(ctx, connector.Reaction{ConversationID: dm, ExternalID: id, Emoji: "❤️", Remove: true}); err != nil {
		t.Error(err)
	}
	if err := c.MarkRead(ctx, dm, id); err != nil || s.chats[dm].read != m.GetCreateTime() {
		t.Errorf("read = %d, %v", s.chats[dm].read, err)
	}
	if err := c.MarkRead(ctx, dm, "a/b"); err == nil {
		t.Error("a message that is not there is read")
	}
	if err := c.ChangeGroup(ctx, connector.GroupChange{ConversationID: dm, Leave: true}); err == nil {
		t.Error("the owner leaves a direct message")
	}
	if err := c.ChangeGroup(ctx, connector.GroupChange{ConversationID: space, Leave: true}); err != nil || slices.Contains(s.chats[space].members, me) {
		t.Errorf("leave = %v", err)
	}
	if _, err := c.OpenDirect(ctx, bob); err == nil {
		t.Error("a chat without an ID opens")
	}
	for method, status := range map[string]int{"create_membership": 403, "create_group": 403} {
		s.fail(method, status)
		if _, err := c.CreateGroup(ctx, "New", []string{bob}); err == nil {
			t.Errorf("a group without %s works", method)
		}
	}
	s.fail("create_dm", 401)
	s.page = `>window.WIZ_global_data = {"qwAQke":"AccountsSignInUi"};</script>`
	if _, err := c.OpenDirect(ctx, bob); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("OpenDirect after the session = %v", err)
	}
	s.fail("create_dm", 403)
	if _, err := c.OpenDirect(ctx, bob); err == nil || !strings.Contains(err.Error(), "does not permit") {
		t.Errorf("OpenDirect = %v", err)
	}
	if p, err := c.Photo(ctx, connector.PhotoRequest{ConversationID: space}); err != nil || p.Version != "" {
		t.Errorf("the photo of a space = %+v, %v", p, err)
	}
	s.fail("get_members", 500)
	if _, err := c.Photo(ctx, connector.PhotoRequest{Address: "99"}); err == nil {
		t.Error("a photo without an answer")
	}
	if p, err := c.Photo(ctx, connector.PhotoRequest{Address: "99"}); err != nil || p.Version != "" {
		t.Errorf("no photo = %+v, %v", p, err)
	}
}

// Each request of an action fails, one after the other. The user then sees a
// problem, and never a success.
func TestNoActionHidesAProblem(t *testing.T) {
	t.Parallel()
	file := []connector.File{{Name: "a.txt", Data: []byte("a")}}
	hi := []connector.Mention{{Part: core.Part{Length: 4}, Address: bob}}
	for name, x := range map[string]struct {
		requests int
		act      func(context.Context, *server, *googleChat, string) error
	}{
		"login": {3, func(ctx context.Context, s *server, _ *googleChat, _ string) error {
			_, err := connect(ctx, newClient(browser(), nil, s.web()))
			return err
		}},
		"answer": {5, func(ctx context.Context, _ *server, c *googleChat, id string) error {
			_, err := c.Send(ctx, connector.Outgoing{ConversationID: space, Body: "@Bob", Mentions: hi, ReplyTo: id, Files: file})
			return err
		}},
		"edit": {3, func(ctx context.Context, _ *server, c *googleChat, id string) error {
			return c.Edit(ctx, connector.Edit{ConversationID: space, ExternalID: id, Body: "@Bob", Mentions: hi})
		}},
		"read": {2, func(ctx context.Context, _ *server, c *googleChat, id string) error {
			return c.MarkRead(ctx, space, id)
		}},
		"chat": {2, func(ctx context.Context, _ *server, c *googleChat, _ string) error {
			_, err := c.conversation(ctx, space)
			return err
		}},
		"group": {2, func(ctx context.Context, _ *server, c *googleChat, _ string) error {
			_, err := c.CreateGroup(ctx, "New", []string{bob})
			return err
		}},
		"photo": {2, func(ctx context.Context, _ *server, c *googleChat, _ string) error {
			_, err := c.Photo(ctx, connector.PhotoRequest{Address: bob})
			return err
		}},
		"events": {4, func(ctx context.Context, _ *server, c *googleChat, _ string) error {
			ctx, stop := context.WithCancel(ctx)
			defer stop()
			err := c.listen(ctx, stop, func(*pb.Event) {})
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t)
			id := s.put(space, "", bob, "Hi", nil).GetId().GetMessageId()
			for n := range x.requests + 1 {
				s.mu.Lock()
				s.left = n
				s.mu.Unlock()
				if err := x.act(t.Context(), s, s.connector(), id+"/"+id); (err == nil) != (n == 0) {
					t.Errorf("request %d fails: %v", n, err)
				}
			}
		})
	}
}

// Google Chat gives the number of the old reactions, and not the people.
func TestOldReactions(t *testing.T) {
	t.Parallel()
	s := start(t)
	reaction := func(emoji string, count int32, mine bool) *pb.Reaction {
		return &pb.Reaction{Emoji: &pb.Emoji{Content: &pb.Emoji_Unicode{Unicode: emoji}}, Count: &count, CurrentUserParticipated: &mine}
	}
	s.put(space, "", bob, "Lunch?", func(m *pb.Message) {
		m.Reactions = []*pb.Reaction{reaction("👍", 3, true), reaction("❤", 1, false), {Emoji: &pb.Emoji{}}}
	})
	events, _ := s.run(t, s.connector())
	id := next(t, events).(connector.MessageReceived).ExternalID
	if e, ok := next(t, events).(connector.ReactionChanged); !ok || e.From != nil || e.Emoji != "👍" || e.ExternalID != id {
		t.Errorf("reaction = %+v", e)
	}
	if e, ok := next(t, events).(connector.ReactionsCounted); !ok || e.ExternalID != id || len(e.Counts) != 2 || e.Counts["👍"] != 3 || e.Counts["❤️"] != 1 {
		t.Errorf("counts = %+v", e)
	}
}
