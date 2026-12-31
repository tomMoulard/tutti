package zulip

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/connector/zulip/zuliptest"
	"github.com/tomMoulard/tutti/internal/core"
)

const (
	email = "me@example.com"
	key   = "secret"
)

type object = zuliptest.Object

func TestMain(m *testing.M) {
	pause = 10 * time.Millisecond
	os.Exit(m.Run())
}

func start(t *testing.T) *zuliptest.Server {
	t.Helper()
	s, err := zuliptest.Start(email, key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func connect(t *testing.T, s *zuliptest.Server) *Connector {
	t.Helper()
	text, _ := json.Marshal(Login{Server: s.URL, Email: email, Key: key})
	c, err := Driver{}.Open(text, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c.(*Connector)
}

// listen runs a connector, and returns a function that gives the next event.
func listen(t *testing.T, c *Connector) (next func() connector.Event, ended chan error) {
	t.Helper()
	events := make(chan connector.Event, 100)
	ended = make(chan error, 1)
	ctx, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	go func() {
		ended <- c.Run(ctx, func(_ context.Context, e connector.Event) error { events <- e; return nil })
	}()
	next = func() connector.Event {
		t.Helper()
		select {
		case e := <-events:
			return e
		case err := <-ended:
			t.Fatalf("Run ended: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("no event")
		}
		return nil
	}
	if e, ok := next().(connector.Connected); !ok {
		t.Fatalf("the first event = %+v", e)
	}
	return next, ended
}

func received(t *testing.T, e connector.Event) connector.MessageReceived {
	t.Helper()
	m, ok := e.(connector.MessageReceived)
	if !ok {
		t.Fatalf("event = %+v, want a message", e)
	}
	return m
}

func id(n int64) string { return fmt.Sprint(n) }

func TestContract(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := connect(t, s)
	contracttest.Run(t, c, c.address(zuliptest.Alice))
}

func TestLogin(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := Driver{}
	if d.Network() != "zulip" || len(d.Form().Fields) != 3 {
		t.Errorf("form = %+v", d.Form())
	}
	good := map[string]string{"server": " " + s.URL + "/ ", "email": email, "key": key}
	p, err := d.Start(t.Context(), good)
	if err != nil {
		t.Fatal(err)
	}
	step, err := p.Next(t.Context(), connector.Step{})
	if err != nil || step.Kind != connector.StepDone || !strings.HasPrefix(step.Address, email+" at 127.0.0.1:") || !strings.Contains(string(step.Login), `"server":"`+s.URL+`"`) {
		t.Errorf("step = %+v, %v", step, err)
	}
	for name, change := range map[string]map[string]string{
		"a wrong key":        {"key": "other"},
		"a wrong address":    {"email": "Me <me@example.com>"},
		"no server":          {"server": "https://"},
		"a server with user": {"server": "https://a@b.example"},
		"no encryption":      {"server": "http://zulip.example.com"},
		"a bad address":      {"server": "https://%zz"},
	} {
		values := map[string]string{}
		for k, v := range good {
			values[k] = v
		}
		for k, v := range change {
			values[k] = v
		}
		if _, err := d.Start(t.Context(), values); !errors.Is(err, connector.ErrLogin) {
			t.Errorf("%s = %v", name, err)
		}
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api") {
			_, _ = w.Write([]byte(`{"result":"success"}`))
		}
	}))
	t.Cleanup(other.Close)
	if _, err := d.Start(t.Context(), map[string]string{"server": other.URL, "email": email, "key": key}); err == nil {
		t.Error("a different server works")
	}
	if _, err := d.Open(json.RawMessage(`"`), nil); err == nil {
		t.Error("a broken login opens")
	}
	refusal := errors.New("not permitted")
	limited := d.Limit(func(context.Context, string, string) (net.Conn, error) { return nil, refusal })
	if _, err := limited.Start(t.Context(), good); !errors.Is(err, refusal) || strings.Contains(err.Error(), "users/me") {
		t.Errorf("a limited driver = %v", err)
	}
}

func TestHistoryAndTopics(t *testing.T) {
	t.Parallel()
	s := start(t)
	old := s.Say(zuliptest.Alice, "very old")
	s.Change(old, object{"timestamp": time.Now().AddDate(0, 0, -60).Unix()})
	direct := s.Say(zuliptest.Alice, "hello :+1:")
	s.Change(direct, object{"reactions": []object{{"emoji_name": "tada", "emoji_code": "1f389", "reaction_type": "unicode_emoji", "user_id": zuliptest.Alice}}})
	first := s.SayIn(zuliptest.Bob, "release", "Is it ready?")
	chat := s.SayIn(zuliptest.Alice, "", "Good morning")
	second := s.SayIn(zuliptest.Me, "release", "Yes")
	c := connect(t, s)
	next, _ := listen(t, c)

	m := received(t, next())
	if m.Body != "hello 👍" || m.Conversation.ID != "dm:11" || m.Conversation.Peer.Name != "Alice Martin" || m.Sender.Email != "alice@example.com" || m.Seen {
		t.Errorf("direct message = %+v", m)
	}
	if r := next().(connector.ReactionChanged); r.Emoji != "🎉" || r.From.Address != c.address(zuliptest.Alice) || r.ExternalID != id(direct) {
		t.Errorf("reaction = %+v", r)
	}
	if m = received(t, next()); m.ExternalID != id(first) || m.ReplyTo != "" || m.Subject != "release" || m.Conversation.Title != "#general" || len(m.Conversation.Members) != 2 || m.Conversation.ID != "stream:5" {
		t.Errorf("first message of a topic = %+v", m)
	}
	if m = received(t, next()); m.ExternalID != id(chat) || m.ReplyTo != "" || m.Subject != "" || !m.InChat {
		t.Errorf("message without a topic = %+v", m)
	}
	if m = received(t, next()); m.ExternalID != id(second) || m.ReplyTo != id(first) || m.InChat || m.Sender != nil || !m.Seen {
		t.Errorf("second message of a topic = %+v", m)
	}

	// An answer goes to the topic of the question.
	sent, err := c.Send(t.Context(), connector.Outgoing{Ref: "a", ConversationID: "stream:5", Body: "Great", ReplyTo: id(first)})
	if err != nil || s.Topic(sent) != "release" || s.Text(sent) != "Great" {
		t.Errorf("answer = %q in %q, %v", s.Text(sent), s.Topic(sent), err)
	}
	if m = received(t, next()); m.Ref != "a" || m.ReplyTo != id(second) {
		t.Errorf("echo = %+v", m)
	}
	// The next message does not need the ID of the message that just left.
	s.SayIn(zuliptest.Bob, "release", "Fine")
	if m = received(t, next()); m.ReplyTo != id(second) {
		t.Errorf("message after an answer = %+v", m)
	}
	// A new message is outside of the topics.
	sent, err = c.Send(t.Context(), connector.Outgoing{Ref: "b", ConversationID: "stream:5", Body: "New"})
	if err != nil || s.Topic(sent) != "" {
		t.Errorf("new message in %q, %v", s.Topic(sent), err)
	}
	if m = received(t, next()); m.ReplyTo != "" || !m.InChat {
		t.Errorf("echo = %+v", m)
	}
	// The topic gets a new name, and stays one thread.
	s.Change(second, object{"subject": "done"})
	s.Emit(object{"type": "update_message", "message_id": second, "message_ids": []int64{first, second}, "orig_subject": "release", "subject": "done"})
	last := s.SayIn(zuliptest.Bob, "done", "@**Me Myself** see #**general>done@5**", "mentioned")
	if m = received(t, next()); m.ReplyTo != id(second) || !m.Mentioned || m.Body != "@Me Myself see #general > done" || !m.Mentions[0].Owner {
		t.Errorf("message of a new topic name = %+v", m)
	}
	// The connector does not know this topic, but the server does.
	c.mu.Lock()
	clear(c.last)
	c.mu.Unlock()
	s.SayIn(zuliptest.Bob, "done", "One more")
	if m = received(t, next()); m.ReplyTo != id(last) {
		t.Errorf("message after a start = %+v", m)
	}
	s.SayIn(zuliptest.Bob, "fresh", "```\ncode\n```")
	if m = received(t, next()); m.ReplyTo != "" || m.Subject != "fresh" {
		t.Errorf("a new topic = %+v", m)
	}

	page, err := c.Older(t.Context(), "stream:5", connector.Place{ID: id(second)})
	if err != nil || len(page.Events) != 2 || page.Next != nil {
		t.Errorf("older = %+v, %v", page, err)
	}
	for range olderPage {
		s.Say(zuliptest.Alice, "more")
	}
	end := s.Say(zuliptest.Alice, "end")
	page, err = c.Older(t.Context(), "dm:11", connector.Place{ID: id(end)})
	if err != nil || len(page.Events) != olderPage || page.Next == nil || page.Next.ID != page.Events[0].(connector.MessageReceived).ExternalID {
		t.Errorf("older = %d events, next %+v, %v", len(page.Events), page.Next, err)
	}
	if page, err := c.Older(t.Context(), "dm:11", connector.Place{}); err != nil || len(page.Events) != 0 {
		t.Errorf("older without a place = %+v, %v", page, err)
	}
	if _, err := c.Older(t.Context(), "bad", connector.Place{ID: "1"}); err == nil {
		t.Error("older of a bad conversation works")
	}
}

// Each topic keeps its own thread after a part of its messages moved.
func TestMoveOfAPart(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := connect(t, s)
	next, _ := listen(t, c)
	say := func(topic string) (int64, string) {
		t.Helper()
		n := s.SayIn(zuliptest.Bob, topic, "x")
		return n, received(t, next()).ReplyTo
	}
	move := func(from, to string, ids ...int64) {
		for _, n := range ids {
			s.Change(n, object{"subject": to})
		}
		s.Emit(object{"type": "update_message", "message_id": ids[0], "message_ids": ids, "stream_id": 5, "orig_subject": from, "subject": to})
	}
	one, _ := say("release")
	two, _ := say("release")
	three, _ := say("release")
	four, _ := say("release")
	move("release", "billing", three, four)
	five, before := say("billing")
	if before != "" {
		t.Errorf("the new topic answers %q", before)
	}
	six, before := say("release")
	if before != id(two) {
		t.Errorf("the old topic answers %q, want %d", before, two)
	}
	if _, before = say("billing"); before != id(five) {
		t.Errorf("the new topic answers %q, want %d", before, five)
	}
	// The thread goes with its first message.
	move("release", "start", one)
	if _, before = say("start"); before != id(one) {
		t.Errorf("the topic of the first message answers %q, want %d", before, one)
	}
	if _, before = say("release"); before != "" {
		t.Errorf("the rest answers %q, and %d is in the other thread", before, six)
	}
	// A move to a topic that the server has, and Tutti does not know.
	c.mu.Lock()
	clear(c.last)
	clear(c.places)
	c.mu.Unlock()
	seven, _ := say("billing")
	eight, _ := say("billing")
	c.mu.Lock()
	delete(c.last, place{"stream:5", "start"})
	c.mu.Unlock()
	move("billing", "start", eight)
	if _, before = say("start"); before == "" || before == id(eight) {
		t.Errorf("the known topic answers %q", before)
	}
	if _, before = say("billing"); before != id(seven) {
		t.Errorf("the old topic answers %q, want %d", before, seven)
	}
	s.Emit(object{"type": "update_message", "message_ids": []int64{1}, "subject": "x"}) // Not a known place.
	say("end")
}

func TestMarkReadInATopic(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := connect(t, s)
	next, _ := listen(t, c)
	s.SayIn(zuliptest.Bob, "incident", "x")
	next()
	last := s.SayIn(zuliptest.Bob, "release", "x")
	next()
	direct := s.Say(zuliptest.Alice, "x")
	next()
	for conversation, x := range map[string]struct {
		id   int64
		want string
	}{
		"stream:5": {last, `[{"operator":"stream","operand":5},{"operator":"topic","operand":"release"}]`},
		"dm:11":    {direct, `[{"operator":"pm-with","operand":[11]}]`},
	} {
		if err := c.MarkRead(t.Context(), conversation, id(x.id)); err != nil || s.Read() != x.want {
			t.Errorf("%s = %s, %v", conversation, s.Read(), err)
		}
	}
	before := s.Read()
	if err := c.MarkRead(t.Context(), "stream:5", id(direct)); err != nil || s.Read() != before {
		t.Errorf("a message of a different place = %s, %v", s.Read(), err)
	}
	if err := c.MarkRead(t.Context(), "stream:5", "x"); err == nil {
		t.Error("a bad message works")
	}
}

// In a topic, the text in Tutti has the quote already.
func TestEditOfAQuoteInATopic(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := connect(t, s)
	next, _ := listen(t, c)
	quote := "@_**Alice Martin|11** [said](" + s.URL + "/#narrow/channel/5/topic/t/near/5):\n```quote\n@**Bob Stone|12** hm :+1:\n```\n"
	mine := s.SayIn(zuliptest.Me, "t", quote+"my answr")
	m := received(t, next())
	edit := func(body string) string {
		t.Helper()
		if err := c.Edit(t.Context(), connector.Edit{ConversationID: "stream:5", ExternalID: id(mine), Body: body, Mentions: m.Mentions}); err != nil {
			t.Fatal(err)
		}
		next()
		return s.Text(id(mine))
	}
	for range 2 { // A second edit adds nothing.
		if got := edit(strings.Replace(m.Body, "answr", "answer", 1)); got != quote+"my answer" {
			t.Errorf("text = %q", got)
		}
	}
	m.Mentions = nil
	if got := edit("only my answer"); got != "only my answer" {
		t.Errorf("text without the quote = %q", got)
	}
}

func TestLargeStreamHasOnlyAPartOfItsMembers(t *testing.T) {
	t.Parallel()
	for _, large := range []bool{false, true} {
		s := start(t)
		s.Large = large
		next, _ := listen(t, connect(t, s))
		s.SayIn(zuliptest.Alice, "release", "hi")
		if m := received(t, next()); len(m.Conversation.Members) == 0 || m.Conversation.Partial != large {
			t.Errorf("large = %v: %+v", large, m.Conversation)
		}
	}
}

func TestEvents(t *testing.T) {
	t.Parallel()
	s := start(t)
	before := s.Say(zuliptest.Alice, "before the start")
	s.Change(before, object{"timestamp": 1})
	c := connect(t, s)
	next, _ := listen(t, c)

	s.Say(zuliptest.Alice, "to three", zuliptest.Bob)
	if m := received(t, next()); m.Conversation.ID != "dm:11,12" || m.Conversation.Title != "Alice Martin, Bob Stone" || m.Conversation.Peer != nil || len(m.Conversation.Members) != 2 {
		t.Errorf("group = %+v", m)
	}
	s.Say(zuliptest.Me, "a note")
	if m := received(t, next()); m.Conversation.ID != "dm:10" || m.Conversation.Peer.Address != c.address(zuliptest.Me) || m.Sender != nil {
		t.Errorf("note = %+v", m)
	}
	hidden := s.Say(99, "")
	if m := received(t, next()); m.Sender.Name != "Stranger" || m.Body != "[This message is only in Zulip]" {
		t.Errorf("empty message = %+v", m)
	}

	// A message from before the start.
	s.Emit(object{"type": "update_message", "message_id": before, "content": "changed", "edit_timestamp": 1000})
	if e := next().(connector.MessageEdited); e.ConversationID != "dm:11" || e.Body != "changed" || e.At.Unix() != 1000 {
		t.Errorf("edit = %+v", e)
	}
	// None of these is an event for Tutti.
	for _, e := range []object{
		{"type": "update_message", "message_id": before, "content": "x", "rendering_only": true},
		{"type": "update_message", "message_id": 1, "content": "x"},
		{"type": "update_message", "message_id": before, "message_ids": []int64{before}, "topic": "a", "new_stream_id": 6},
		{"type": "reaction", "message_id": 1},
		{"type": "delete_message", "message_id": 1},
		{"type": "typing", "op": "stop"},
		{"type": "typing", "op": "start", "message_type": "stream"},
		{"type": "typing", "op": "start", "sender": object{"user_id": zuliptest.Me}},
		{"type": "update_message_flags", "op": "add", "flag": "starred"},
		{"type": "heartbeat"},
	} {
		s.Emit(e)
	}
	s.Emit(object{"type": "typing", "op": "start", "sender": object{"user_id": zuliptest.Alice}, "recipients": []object{{"user_id": zuliptest.Me}, {"user_id": zuliptest.Alice}}})
	if e := next().(connector.Typing); e.ConversationID != "dm:11" || e.From.Name != "Alice Martin" {
		t.Errorf("typing = %+v", e)
	}
	s.Emit(object{"type": "update_message_flags", "op": "add", "flag": "read", "messages": []int64{before, hidden}})
	reads := map[string]string{}
	for range 2 {
		e := next().(connector.MessagesRead)
		reads[e.ConversationID] = e.ExternalID
		if !e.ByOwner {
			t.Errorf("read = %+v", e)
		}
	}
	if reads["dm:11"] != id(before) || reads["dm:99"] != id(hidden) {
		t.Errorf("reads = %v", reads)
	}
	s.Emit(object{"type": "reaction", "op": "remove", "message_id": before, "user_id": zuliptest.Bob, "emoji_name": "party", "emoji_code": "7", "reaction_type": "realm_emoji"})
	if e := next().(connector.ReactionChanged); e.Emoji != ":party:" || !e.Removed || e.From.Name != "Bob Stone" {
		t.Errorf("reaction = %+v", e)
	}
	s.Emit(object{"type": "delete_message", "message_ids": []int64{3}, "message_type": "stream", "stream_id": 5})
	if e := next().(connector.MessageDeleted); e.ConversationID != "stream:5" || e.ExternalID != "3" {
		t.Errorf("deletion = %+v", e)
	}

	// The server forgets the queue, and Tutti gets the messages again.
	s.Forget()
	s.Say(zuliptest.Bob, "after")
	for {
		if m, ok := next().(connector.MessageReceived); ok && m.Body == "after" {
			break
		}
	}
}

func TestQuotesAndFiles(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := connect(t, s)
	next, _ := listen(t, c)
	question := s.Say(zuliptest.Alice, "Look:\n```\ncode\n```")
	next()
	sent, err := c.Send(t.Context(), connector.Outgoing{
		Ref: "a", ConversationID: "dm:11", Body: "Seen", ReplyTo: id(question),
		Files: []connector.File{{Name: "a [1].png", Data: []byte("one")}, {Name: "b.txt", Data: []byte("two")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	text := s.Text(sent)
	if !strings.HasPrefix(text, "@_**Alice Martin|11** [said]("+s.URL+"/#narrow/dm/11-dm/near/"+id(question)+"):\n````quote\nLook:") || !strings.Contains(text, "[a (1).png](/user_uploads/") {
		t.Errorf("text = %q", text)
	}
	m := received(t, next())
	if m.ReplyTo != id(question) || m.Body != "Seen" || len(m.Files) != 2 || m.Files[0].MediaType != "image/png" || m.Files[1].Name != "b.txt" {
		t.Errorf("answer = %+v", m)
	}
	if data, err := c.Download(t.Context(), m.Files[1].Remote); err != nil || string(data) != "two" {
		t.Errorf("file = %q, %v", data, err)
	}
	// An edit keeps the quote and the files.
	if err := c.Edit(t.Context(), connector.Edit{ConversationID: "dm:11", ExternalID: sent, Body: "Seen now"}); err != nil {
		t.Fatal(err)
	}
	if e := next().(connector.MessageEdited); e.Body != "Seen now" || !strings.Contains(s.Text(sent), "````quote") || !strings.Contains(s.Text(sent), "b.txt") {
		t.Errorf("edit = %+v, text %q", e, s.Text(sent))
	}
	// In a topic, the quote is a part of the text.
	s.SayIn(zuliptest.Bob, "t", "@_**Alice Martin|11** [said](x/near/5):\n```quote\nhm\n```\nyes")
	if m := received(t, next()); !strings.Contains(m.Body, "hm") || m.ReplyTo != "" {
		t.Errorf("quote in a topic = %+v", m)
	}
	// An answer outside of the topics.
	outside := s.SayIn(zuliptest.Bob, "", "Who comes?")
	next()
	if sent, err = c.Send(t.Context(), connector.Outgoing{Ref: "b", ConversationID: "stream:5", Body: "Me", ReplyTo: id(outside)}); err != nil || !strings.Contains(s.Text(sent), "channel/5/topic//near/") {
		t.Errorf("text = %q, %v", s.Text(sent), err)
	}
	if m := received(t, next()); m.ReplyTo != id(outside) || !m.InChat || m.Body != "Me" {
		t.Errorf("answer = %+v", m)
	}
	// The text of a direct message never goes to a different conversation.
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: "stream:5", Body: "no", ReplyTo: id(question)}); err == nil {
		t.Error("an answer to a message of a different conversation works")
	}
}

func TestText(t *testing.T) {
	t.Parallel()
	c := Driver{}.open(Login{Server: "https://z.example"})
	c.self = 1
	c.users[1], c.users[2] = user{ID: 1, Name: "Me"}, user{ID: 2, Name: "Al|ice"}
	c.codes["party"] = "1f973"
	c.names["1f973"] = "party"
	for in, want := range map[string]string{
		"@**all** come":                "@all come",
		"@_**all** come":               "@all come",
		"@_**Me** or @**|2**":          "@Me or @Al|ice",
		"@**Nobody** @*team* #**a**":   "@Nobody @team #a",
		":party: :unknown_thing: 1:20": "🥳 :unknown_thing: 1:20",
	} {
		if got, _ := c.readText(in); got != want {
			t.Errorf("readText(%q) = %q, want %q", in, got, want)
		}
	}
	if _, m := c.readText("@**all** @**Me**"); len(m) != 2 || !m[0].Everyone || !m[1].Owner {
		t.Errorf("mentions = %+v", m)
	}
	mention := func(address string) string {
		return c.writeText("@A hi", []connector.Mention{{Part: core.Part{Start: 0, Length: 2}, Address: address}})
	}
	if got := mention("2@z.example"); got != "@**Al ice|2** hi" {
		t.Errorf("mention = %q", got)
	}
	if got := mention("2@other.example"); got != "@A hi" {
		t.Errorf("mention of a stranger = %q", got)
	}
	for e, want := range map[string]string{"🥳": "party", "❤️": "heart", "🍕": "pizza", ":logo:": "logo"} {
		if got := c.emojiName(e); got != want {
			t.Errorf("emojiName(%q) = %q, want %q", e, got, want)
		}
	}
	for code, want := range map[string]string{"2764": "❤️", "1f1eb-1f1f7": "🇫🇷", "zulip": ""} {
		if got := fromCode(code); got != want {
			t.Errorf("fromCode(%q) = %q, want %q", code, got, want)
		}
	}
	x := split("![](/user_uploads/1/a%20b.txt) and [c](https://z.example/user_uploads/1/c)")
	if len(x.files) != 2 || x.files[0].Name != "a b.txt" || x.files[1].Remote != "/user_uploads/1/c" || x.body != "and" {
		t.Errorf("files = %+v", x)
	}
	if x := split("@_**A|1** [said](/near/5):\n```quote\nno end"); x.answers != 0 || x.quote != "" {
		t.Errorf("a quote without an end = %+v", x)
	}
}

func TestChanges(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.Realm = object{
		"max_message_length": 20, "realm_message_content_edit_limit_seconds": 3600, "realm_message_content_delete_limit_seconds": 60,
		"server_emoji_data_url": s.URL + "/emoji.json",
	}
	m := s.Say(zuliptest.Me, "mine")
	c := connect(t, s)
	next, _ := listen(t, c)
	next()
	ctx := t.Context()
	if caps := c.Capabilities(); caps.EditFor != time.Hour || caps.DeleteFor != time.Minute {
		t.Errorf("capabilities = %+v", caps)
	}
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "dm:11", Body: strings.Repeat("é", 21)}); err == nil || !strings.Contains(err.Error(), "20 characters") {
		t.Errorf("a long message = %v", err)
	}
	react := connector.Reaction{ConversationID: "dm:11", ExternalID: id(m), Emoji: "👍", Remove: true}
	call := "DELETE messages/" + id(m) + "/reactions"
	s.Fail(call, object{"status": 400, "result": "error", "code": "REACTION_DOES_NOT_EXIST", "msg": "no"})
	if err := c.React(ctx, react); err != nil {
		t.Errorf("a reaction that is not there = %v", err)
	}
	if err := c.React(ctx, react); err != nil {
		t.Error(err)
	}
	if e := next().(connector.ReactionChanged); !e.Removed || e.From != nil {
		t.Errorf("reaction = %+v", e)
	}
	if err := c.Delete(ctx, "dm:11", "1"); err != nil {
		t.Errorf("the deletion of a message that is not there = %v", err)
	}
	s.Fail("DELETE messages/"+id(m), object{"status": 400, "result": "error", "code": "BAD_REQUEST", "msg": "You do not have permission"})
	if err := c.Delete(ctx, "dm:11", id(m)); err == nil || err.Error() != "Zulip answered: You do not have permission" {
		t.Errorf("a refused deletion = %v", err)
	}
	if err := c.Edit(ctx, connector.Edit{ExternalID: "1"}); err == nil {
		t.Error("the edit of a message that is not there works")
	}
	for name, err := range map[string]error{
		"MarkRead": c.MarkRead(ctx, "bad:1", "1"), "Typing": c.Typing(ctx, "dm:"),
		"Send": func() error { _, err := c.Send(ctx, connector.Outgoing{ConversationID: "x"}); return err }(),
		"an answer": func() error {
			_, err := c.Send(ctx, connector.Outgoing{ConversationID: "dm:11", ReplyTo: "1"})
			return err
		}(),
		"OpenDirect": func() error { _, err := c.OpenDirect(ctx, "11@other.example"); return err }(),
	} {
		if err == nil {
			t.Errorf("%s works with a wrong ID", name)
		}
	}
	if err := errors.Join(c.MarkRead(ctx, "dm:10", id(m)), c.Typing(ctx, "stream:5")); err != nil {
		t.Error(err)
	}
	if !slices.Contains(s.Calls(), "POST messages/flags/narrow") {
		t.Error("Tutti does not tell Zulip what the owner read")
	}
	if slices.Contains(s.Calls(), "POST typing") {
		t.Error("Tutti tells a stream that the owner types")
	}
	s.Fail("POST user_uploads", object{"status": 200, "result": "success", "uri": "elsewhere"})
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "dm:11", Files: []connector.File{{Name: "a"}}}); err == nil {
		t.Error("a file without a place works")
	}
	c.mu.Lock()
	c.edit, c.remove = 0, 0
	c.mu.Unlock()
	if err := c.Edit(ctx, connector.Edit{}); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("Edit = %v", err)
	}
	if err := c.Delete(ctx, "", ""); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("Delete = %v", err)
	}
}

func TestEmojisOfTheServer(t *testing.T) {
	t.Parallel()
	list := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/emoji.json" {
			_, _ = w.Write([]byte(`{"code_to_names":{"1f44d":["thumbs_up","+1"]}}`))
		}
	}))
	t.Cleanup(list.Close)
	c := Driver{}.open(Login{Server: list.URL})
	names, codes := c.readEmojis(t.Context(), list.URL+"/emoji.json")
	if names["1f44d"] != "thumbs_up" || codes["+1"] != "1f44d" {
		t.Errorf("emojis = %v, %v", names, codes)
	}
	for _, address := range []string{"", "https://other.example/emoji.json", list.URL + "/empty"} {
		if names, _ := c.readEmojis(t.Context(), address); len(names) != 0 {
			t.Errorf("%q gives %v", address, names)
		}
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := connect(t, s)
	listen(t, c)
	ctx := t.Context()
	ask := func(id int64) connector.Photo {
		p, err := c.Photo(ctx, connector.PhotoRequest{Address: c.address(id)})
		if err != nil {
			t.Errorf("photo of %d = %v", id, err)
		}
		return p
	}
	if p := ask(zuliptest.Alice); string(p.Data) != "a picture" {
		t.Errorf("photo = %+v", p)
	}
	c.mu.Lock()
	c.users[20] = user{AvatarURL: "/gone.png"}
	c.users[21] = user{AvatarURL: "http://127.0.0.1:1/x.png"}
	c.mu.Unlock()
	for _, id := range []int64{zuliptest.Bob, zuliptest.Me, 20} {
		if p := ask(id); p.Data != nil {
			t.Errorf("photo of %d = %+v", id, p)
		}
	}
	if p, err := c.Photo(ctx, connector.PhotoRequest{ConversationID: "stream:5"}); err != nil || p.Data != nil {
		t.Errorf("photo of a stream = %+v, %v", p, err)
	}
	// The server cannot make Tutti read a page of the private network.
	if _, err := c.Photo(ctx, connector.PhotoRequest{Address: c.address(21)}); !strings.Contains(fmt.Sprint(err), "public addresses only") {
		t.Errorf("a private photo = %v", err)
	}
}

func TestDownload(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := connect(t, s)
	for _, remote := range []string{"https://example.com/a", "/user_uploads/../../users", "/user_uploads/1/a?x", "/user_uploads/1/missing"} {
		if _, err := c.Download(t.Context(), remote); err == nil {
			t.Errorf("%s works", remote)
		}
	}
	s.Fail("GET user_uploads/1/a", object{"status": 200, "result": "success", "url": "https://example.com/a"})
	if _, err := c.Download(t.Context(), "/user_uploads/1/a"); err == nil {
		t.Error("a file of a different server works")
	}
	s.Fail("GET user_uploads/1/a", object{"status": 400, "result": "error", "msg": "no"})
	if _, err := c.Download(t.Context(), "/user_uploads/1/a"); err == nil {
		t.Error("a refused file works")
	}
	if _, err := c.get(t.Context(), "/user_avatars/alice.png", 3); err == nil {
		t.Error("a file that is too large works")
	}
}

func TestProblems(t *testing.T) {
	t.Parallel()
	bad := object{"status": 500, "again": true}
	for _, call := range []string{"POST register", "GET users/me", "GET users", "GET messages"} {
		s := start(t)
		s.Fail(call, bad)
		if err := connect(t, s).Run(t.Context(), func(context.Context, connector.Event) error { return nil }); err == nil || !strings.Contains(err.Error(), "500") {
			t.Errorf("%s = %v", call, err)
		}
	}
	for _, call := range []string{"GET streams/5/members", "GET messages"} {
		s := start(t)
		c := connect(t, s)
		_, ended := listen(t, c)
		// The history has ended when Tutti waits for the events.
		s.Say(zuliptest.Alice, "x")
		time.Sleep(100 * time.Millisecond)
		s.Fail(call, bad)
		s.SayIn(zuliptest.Alice, "topic", "x")
		if err := <-ended; err == nil || !strings.Contains(err.Error(), "500") {
			t.Errorf("%s = %v", call, err)
		}
	}
	// The place of a message is not known, and the server does not answer.
	for _, kind := range []string{"update_message", "reaction"} {
		s := start(t)
		_, ended := listen(t, connect(t, s))
		s.Fail("GET messages/7", bad)
		s.Emit(object{"type": kind, "message_id": 7, "content": "x"})
		if err := <-ended; err == nil {
			t.Errorf("%s has no error", kind)
		}
	}
	// Zulip asks to wait.
	s := start(t)
	s.Fail("GET users", object{"status": 429, "result": "error", "code": "RATE_LIMIT_HIT", "msg": "wait", "retry-after": 0.01})
	c := connect(t, s)
	_, ended := listen(t, c)
	s.Fail("GET events", object{"status": 401, "result": "error", "msg": "Invalid API key"})
	s.Forget()
	if err := <-ended; !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a login that ends = %v", err)
	}
	s.Fail("GET users/me", object{"status": 429, "again": true, "retry-after": 100})
	ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	if err := c.read(ctx, "users/me", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a wait that ends = %v", err)
	}
	// The hub stops, so no event is accepted.
	s = start(t)
	s.Say(zuliptest.Alice, "x")
	for name, limit := range map[string]int{"the first event": 0, "the history": 1} {
		ctx, stop := context.WithCancel(t.Context())
		n := 0
		if err := connect(t, s).Run(ctx, func(context.Context, connector.Event) error {
			if n++; n > limit {
				stop()
				return ctx.Err()
			}
			return nil
		}); !errors.Is(err, context.Canceled) {
			t.Errorf("%s = %v", name, err)
		}
	}
	s.Close()
	if _, err := c.get(t.Context(), "/x", 1); err == nil {
		t.Error("a server that stopped answers")
	}
}

func TestPresence(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := connect(t, s)
	for status, online := range map[string]bool{"active": true, "idle": false} {
		s.Status = status
		p, err := c.Presence(t.Context(), c.address(zuliptest.Alice))
		if err != nil || !p.Known || p.Online != online || p.LastSeen.Unix() != 1000 {
			t.Errorf("%s = %+v, %v", status, p, err)
		}
	}
	if p, err := c.Presence(t.Context(), c.address(zuliptest.Bob)); err != nil || p.Known {
		t.Errorf("a person who was never online = %+v, %v", p, err)
	}
	if _, err := c.Presence(t.Context(), "x"); err == nil {
		t.Error("a wrong address works")
	}
}
