package bluesky

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bluesky/blueskytest"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/webpage"
)

const (
	me    = blueskytest.Me
	alice = blueskytest.Alice
	bob   = blueskytest.Bob
)

func TestMain(m *testing.M) {
	poll, pause = 10*time.Millisecond, 10*time.Millisecond
	os.Exit(m.Run())
}

func start(t *testing.T) *blueskytest.Server {
	t.Helper()
	s, err := blueskytest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func values(s *blueskytest.Server) map[string]string {
	return map[string]string{"server": s.URL, "handle": "@" + blueskytest.Handle, "password": blueskytest.Password}
}

// connect logs in, and keeps each new login in saved.
func connect(t *testing.T, s *blueskytest.Server) (c *Connector, saved *Login) {
	t.Helper()
	p, err := Driver{}.Start(t.Context(), values(s))
	if err != nil {
		t.Fatal(err)
	}
	step, err := p.Next(t.Context(), connector.Step{})
	if err != nil {
		t.Fatal(err)
	}
	saved = &Login{}
	made, err := Driver{}.Open(step.Login, func(l json.RawMessage) error { return json.Unmarshal(l, saved) })
	if err != nil {
		t.Fatal(err)
	}
	c = made.(*Connector)
	c.photos = webpage.New(true)
	return c, saved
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

func bodies(events []connector.Event) []string {
	var out []string
	for _, e := range events {
		if m, ok := e.(connector.MessageReceived); ok {
			out = append(out, m.Body)
		}
	}
	return out
}

func TestContract(t *testing.T) {
	t.Parallel()
	c, _ := connect(t, start(t))
	contracttest.Run(t, c, alice)
	if _, err := c.Download(t.Context(), "x"); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("Download = %v", err)
	}
	if _, err := c.Send(t.Context(), connector.Outgoing{Files: []connector.File{{}}}); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("Send with a file = %v", err)
	}
}

func TestLogin(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := Driver{}
	if d.Network() != "bluesky" || len(d.Form().Fields) != 3 {
		t.Errorf("form = %+v", d.Form())
	}
	p, err := d.Start(t.Context(), values(s))
	if err != nil {
		t.Fatal(err)
	}
	step, err := p.Next(t.Context(), connector.Step{})
	if err != nil || step.Kind != connector.StepDone || step.Address != me || strings.Contains(string(step.Login), blueskytest.Password) {
		t.Errorf("step = %+v, %v", step, err)
	}
	for want, change := range map[string][2]string{
		"is wrong":                       {"handle", "other.example.com"},
		"this is not an app password":    {"password", "the password of the account"},
		"does not permit direct message": {"password", blueskytest.NoMessages},
		"must start with https://":       {"server", "http://pds.example.com"},
	} {
		in := values(s)
		in[change[0]] = change[1]
		if _, err := d.Start(t.Context(), in); !errors.Is(err, connector.ErrLogin) || !strings.Contains(err.Error(), want) {
			t.Errorf("%v = %v, want %q", change, err, want)
		}
	}
	s.Fail("com.atproto.server.createSession", http.StatusTooManyRequests, "RateLimitExceeded", "Rate Limit Exceeded", 0)
	if _, err := d.Start(t.Context(), values(s)); err == nil || errors.Is(err, connector.ErrLogin) || !strings.Contains(err.Error(), "Rate Limit Exceeded") {
		t.Errorf("too many logins = %v", err)
	}
	if _, err := d.Open(json.RawMessage(`"`), nil); err == nil {
		t.Error("a broken login opens")
	}
	refusal := errors.New("not permitted")
	limited := d.Limit(func(context.Context, string, string) (net.Conn, error) { return nil, refusal })
	if _, err := limited.Start(t.Context(), values(s)); !errors.Is(err, refusal) || strings.Contains(err.Error(), "createSession") {
		t.Errorf("a limited driver = %v", err)
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	t.Cleanup(other.Close)
	in := values(s)
	in["server"] = other.URL
	if _, err := d.Start(t.Context(), in); err == nil {
		t.Error("a different server works")
	}
}

func TestTheHomeOfAnAccount(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		`{"didDoc":{"service":[{"id":"#other","serviceEndpoint":"https://a.example"},{"id":"did:plc:a#atproto_pds","serviceEndpoint":"https://b.example"}]}}`: "https://b.example",
		`{"didDoc":{"service":[{"id":"#atproto_pds","serviceEndpoint":"http://b.example"}]}}`:                                                                 "",
		`{}`: "",
	} {
		var s session
		if err := json.Unmarshal([]byte(text), &s); err != nil || s.home() != want {
			t.Errorf("home of %s = %q, %v", text, s.home(), err)
		}
	}
}

func TestTheSessionRenewsItself(t *testing.T) {
	t.Parallel()
	s := start(t)
	c, saved := connect(t, s)
	id := s.Direct(alice)
	s.Expire()
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: id, Body: "one time"}); err != nil {
		t.Fatal(err)
	}
	if n := len(s.Messages(id)); n != 1 {
		t.Errorf("%d messages left", n)
	}
	if *saved != c.session() || saved.Refresh != "refresh-2" {
		t.Errorf("saved login = %+v", saved)
	}
	// A second request that saw the same old token takes the new one.
	if token, err := c.renew(t.Context(), "access-1"); err != nil || token != "access-2" {
		t.Errorf("renew = %q, %v", token, err)
	}
	for handle, want := range map[string]string{"sam.example.com": "sam.example.com", "handle.invalid": ""} {
		s.ChangeHandle(handle)
		s.Expire()
		if _, err := c.log(t.Context(), ""); err != nil || c.AccountName() != want {
			t.Errorf("the name of %s = %q, %v", handle, c.AccountName(), err)
		}
	}
	s.Expire()
	s.Fail("com.atproto.server.refreshSession", http.StatusBadGateway, "", "", 0)
	if err := c.MarkRead(t.Context(), id, ""); err == nil || errors.Is(err, connector.ErrLogin) || !strings.Contains(err.Error(), "Bad Gateway") {
		t.Errorf("a server with a problem = %v", err)
	}
	s.End()
	if err := c.Run(t.Context(), nil); !errors.Is(err, connector.ErrLogin) || !strings.Contains(err.Error(), "make a new app password") {
		t.Errorf("an ended session = %v", err)
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	s := start(t)
	old := s.Direct(bob)
	s.Say(old, bob, "very old", blueskytest.Object{"sentAt": time.Now().AddDate(0, 0, -60)})
	id := s.Direct(alice)
	s.Say(id, alice, "long ago", blueskytest.Object{"sentAt": time.Now().AddDate(0, 0, -40)})
	first := s.Say(id, alice, "one", nil)
	s.React(id, first, bob, "🎉", false)
	s.Say(id, me, "two", nil)
	s.Say(id, alice, "", blueskytest.Object{"$type": "chat.bsky.convo.defs#deletedMessageView"})
	c, _ := connect(t, s)
	if err := c.MarkRead(t.Context(), id, first); err != nil {
		t.Fatal(err)
	}
	last := s.Say(id, alice, "three", nil)
	next, _ := listen(t, c)
	m := received(t, next())
	if m.Body != "one" || m.ExternalID != first || !m.Seen || m.Conversation.Peer == nil || m.Conversation.Peer.Name != "Alice Martin" || m.Sender.Address != alice {
		t.Errorf("message = %+v", m)
	}
	if r, ok := next().(connector.ReactionChanged); !ok || r.Emoji != "🎉" || r.From.Name != "bob.bsky.social" || r.ExternalID != first {
		t.Errorf("reaction = %+v", r)
	}
	if m := received(t, next()); m.Body != "two" || m.Sender != nil {
		t.Errorf("message of the owner = %+v", m)
	}
	if m := received(t, next()); m.Body != "three" || m.Seen {
		t.Errorf("unread message = %+v", m)
	}

	// The first search starts at the newest message, and the next one continues.
	page, err := c.Older(t.Context(), id, connector.Place{ID: last, At: time.Now()})
	if got := bodies(page.Events); err != nil || !slices.Equal(got, []string{"two"}) || page.Next == nil {
		t.Fatalf("older = %q, %+v, %v", got, page.Next, err)
	}
	page, err = c.Older(t.Context(), id, *page.Next)
	if got := bodies(page.Events); err != nil || !slices.Equal(got, []string{"long ago", "one"}) || page.Next != nil {
		t.Errorf("older = %q, %+v, %v", got, page.Next, err)
	}
	page, err = c.Older(t.Context(), id, connector.Place{ID: first, At: m.At})
	if got := bodies(page.Events); err != nil || !slices.Equal(got, []string{"long ago"}) {
		t.Errorf("older than the first one = %q, %v", got, err)
	}
	if _, err := c.Older(t.Context(), "none", connector.Place{}); err == nil {
		t.Error("a chat that does not exist has messages")
	}
}

func TestANewGroupNameIsNotAnUnreadMessage(t *testing.T) {
	t.Parallel()
	s := start(t)
	id := s.Group("Climbing", bob)
	s.Say(id, bob, "Hello", nil)
	s.ReadAll(id)
	s.Say(id, bob, "Who has a rope?", nil)
	s.Rename(id, "Bouldering")
	c, _ := connect(t, s)
	next, _ := listen(t, c)
	if m := received(t, next()); m.Body != "Hello" || !m.Seen {
		t.Errorf("read message = %+v", m)
	}
	if m := received(t, next()); m.Body != "Who has a rope?" || m.Seen {
		t.Errorf("unread message = %+v", m)
	}
}

func TestALongPeriodReadsAllThePages(t *testing.T) {
	t.Parallel()
	s := start(t)
	for range 4 {
		s.Say(s.Group("Climbing", alice), alice, "hello", nil)
	}
	id := s.Group("Rock", alice)
	for range 5 {
		s.Say(id, alice, "rock", nil)
	}
	c, _ := connect(t, s)
	c.ReadBack(365 * 24 * time.Hour)
	next, _ := listen(t, c)
	for i := range 9 {
		if m := received(t, next()); (m.Body == "rock") != (i < 5) {
			t.Errorf("message %d = %+v", i, m)
		}
	}
}

func TestAGroup(t *testing.T) {
	t.Parallel()
	s := start(t)
	id := s.Group("Climbing", alice, bob, "did:plc:closed")
	c, _ := connect(t, s)
	next, _ := listen(t, c)
	question := s.Say(id, me, "Who has a rope?", nil)
	received(t, next())
	s.Say(id, alice, "I have one", blueskytest.Object{"replyTo": s.Messages(id)[0]})
	m := received(t, next())
	if m.Conversation.Peer != nil || m.Conversation.Title != "Climbing" || len(m.Conversation.Members) != 3 || m.ReplyTo != question || !m.Mentioned {
		t.Errorf("message = %+v", m)
	}
	s.Rename(id, "Bouldering")
	s.Say(id, bob, "Hello", nil)
	if m := received(t, next()); m.Conversation.Title != "Bouldering" || m.Mentioned {
		t.Errorf("message = %+v", m)
	}
	if err := c.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: id, Rename: strings.Repeat("é", 51)}); err == nil || !strings.Contains(err.Error(), "50 characters") {
		t.Errorf("a long name = %v", err)
	}
	s.Fail("chat.bsky.group.removeMembers", http.StatusBadRequest, "InsufficientRole", "", 0)
	if err := c.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: id, Remove: bob}); err == nil || !strings.Contains(err.Error(), "only the owner") {
		t.Errorf("a member removes a person = %v", err)
	}
	s.Fail("chat.bsky.convo.leaveConvo", http.StatusBadRequest, "OwnerCannotLeave", "", 0)
	if err := c.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: id, Leave: true}); err == nil || !strings.Contains(err.Error(), "lock it") {
		t.Errorf("the owner leaves = %v", err)
	}
	if _, err := c.CreateGroup(t.Context(), strings.Repeat("a", 51), []string{bob}); err == nil {
		t.Error("a long name is good")
	}
	// The owner left the group before Tutti read its last message.
	if err := c.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: id, Leave: true}); err != nil {
		t.Fatal(err)
	}
	s.Emit("logCreateMessage", id, blueskytest.Object{"message": blueskytest.Object{"$type": "chat.bsky.convo.defs#messageView", "id": "x"}})
	s.Say(s.Direct(bob), bob, "Goodbye", nil)
	if m := received(t, next()); m.Body != "Goodbye" {
		t.Errorf("message = %+v", m)
	}
}

func TestWhatHappensInTheApp(t *testing.T) {
	t.Parallel()
	s := start(t)
	id := s.Direct(alice)
	c, _ := connect(t, s)
	next, ended := listen(t, c)
	first := s.Say(id, alice, "hello", nil)
	received(t, next())
	s.React(id, first, alice, "❤️", false)
	if r, ok := next().(connector.ReactionChanged); !ok || r.Removed || r.From.Address != alice || r.ConversationID != id {
		t.Errorf("reaction = %+v", r)
	}
	if err := c.React(t.Context(), connector.Reaction{ConversationID: id, ExternalID: first, Emoji: "❤️", Remove: true}); err != nil {
		t.Fatal(err)
	}
	if r, ok := next().(connector.ReactionChanged); !ok || !r.Removed || r.From != nil {
		t.Errorf("removed reaction = %+v", r)
	}
	// The owner deleted the message for themself, so nothing changes in Tutti.
	s.Emit("logDeleteMessage", id, blueskytest.Object{"message": blueskytest.Object{"id": first}})
	s.Emit("logReadConvo", id, blueskytest.Object{"message": blueskytest.Object{"id": first}})
	if r, ok := next().(connector.MessagesRead); !ok || !r.ByOwner || r.ExternalID != first {
		t.Errorf("read = %+v", r)
	}
	// A person that no answer describes keeps the address as the name.
	s.Emit("logCreateMessage", id, blueskytest.Object{"message": blueskytest.Object{"$type": "chat.bsky.convo.defs#messageView", "id": "y", "sender": blueskytest.Object{"did": "did:plc:closed"}}})
	if m := received(t, next()); m.Sender.Address != "did:plc:closed" || m.Sender.Name != "" || m.Body != "[This message is only in Bluesky]" {
		t.Errorf("message = %+v", m)
	}
	s.End()
	if err := <-ended; !errors.Is(err, connector.ErrLogin) {
		t.Errorf("Run = %v", err)
	}
}

func TestSend(t *testing.T) {
	t.Parallel()
	s := start(t)
	c, _ := connect(t, s)
	id := s.Group("Climbing", alice, bob)
	send := func(m connector.Outgoing) error {
		m.ConversationID = id
		_, err := c.Send(t.Context(), m)
		return err
	}
	// A flag is one character for a person, and 8 bytes. A family has 18.
	if err := send(connector.Outgoing{Body: strings.Repeat("🇫🇷", 1000)}); err != nil {
		t.Errorf("a text with the longest length = %v", err)
	}
	calls := len(s.Calls())
	for _, text := range []string{strings.Repeat("a", 1001), strings.Repeat("👨‍👩‍👧", 1000)} {
		if err := send(connector.Outgoing{Body: text}); err == nil || !strings.Contains(err.Error(), "1000 characters") {
			t.Errorf("a long text = %v", err)
		}
	}
	if len(s.Calls()) != calls {
		t.Error("a long text left")
	}
	// The name of the contact stays in Tutti.
	mention := connector.Mention{Part: core.Part{Start: 3, Length: 12}, Address: alice}
	if err := send(connector.Outgoing{Body: "🎉 @My neighbor sees https://example.com.", Mentions: []connector.Mention{mention}}); err != nil {
		t.Fatal(err)
	}
	all := s.Messages(id)
	if text := all[len(all)-1]["text"]; text != "🎉 @alice.example.com sees https://example.com." {
		t.Errorf("text = %q", text)
	}
	mention.Address = "did:plc:closed"
	if err := send(connector.Outgoing{Body: "🎉 @My neighbor", Mentions: []connector.Mention{mention}}); err == nil {
		t.Error("a mention of nobody leaves")
	}
	for code, want := range map[string]string{"ConvoLocked": "this chat is locked", "Other": "Bluesky answered: a reason"} {
		s.Fail("chat.bsky.convo.sendMessage", http.StatusBadRequest, code, "a reason", 0)
		if err := send(connector.Outgoing{Body: "hello"}); err == nil || err.Error() != want {
			t.Errorf("%s = %v", code, err)
		}
	}
	// A send never repeats, also when the server asks to wait.
	s.Fail("chat.bsky.convo.sendMessage", http.StatusTooManyRequests, "RateLimitExceeded", "too fast", 0)
	if err := send(connector.Outgoing{Body: "hello"}); err == nil {
		t.Error("a refused message left")
	}
	if n := len(s.Messages(id)); n != 2 {
		t.Errorf("%d messages, want 2", n)
	}
	if _, err := c.OpenDirect(t.Context(), "did:plc:closed"); err == nil {
		t.Error("a chat with nobody opens")
	}
}

func TestAnAnswerWithoutAnIDIsAnError(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	t.Cleanup(s.Close)
	c := Driver{}.open(Login{Home: s.URL}, nil)
	if _, err := c.Send(t.Context(), connector.Outgoing{Body: "hello"}); err == nil || !strings.Contains(err.Error(), "look at Bluesky") {
		t.Errorf("Send = %v", err)
	}
}

func TestAReadWaitsWhenTheServerAsks(t *testing.T) {
	t.Parallel()
	s := start(t)
	c, _ := connect(t, s)
	s.Fail("chat.bsky.convo.getLog", http.StatusTooManyRequests, "RateLimitExceeded", "", 0)
	if _, err := c.log(t.Context(), ""); err != nil {
		t.Errorf("log = %v", err)
	}
	s.Fail("chat.bsky.convo.getLog", http.StatusTooManyRequests, "RateLimitExceeded", "", 60)
	ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	if _, err := c.log(ctx, ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("log = %v", err)
	}
}

func TestAProblemAtTheStartEndsTheRun(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"listConvos", "getMessages", "getConvoMembers", "getConvo"} {
		s := start(t)
		id := s.Group("Climbing", alice)
		s.Say(id, alice, "hello", nil)
		c, _ := connect(t, s)
		s.Fail("chat.bsky.convo."+method, http.StatusBadGateway, "UpstreamFailure", "later", 0)
		err := c.Run(t.Context(), func(context.Context, connector.Event) error { return nil })
		if err == nil || !strings.Contains(err.Error(), "later") {
			t.Errorf("%s = %v", method, err)
		}
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	s := start(t)
	c, _ := connect(t, s)
	p, err := c.Photo(t.Context(), connector.PhotoRequest{Address: alice})
	if err != nil || string(p.Data) != "a picture" || p.Version != s.URL+"/alice.png" {
		t.Errorf("photo = %+v, %v", p, err)
	}
	for _, r := range []connector.PhotoRequest{{ConversationID: "a group"}, {Address: bob}, {Address: "did:plc:closed"}} {
		if p, err := c.Photo(t.Context(), r); err != nil || p.Version != "" {
			t.Errorf("photo of %+v = %+v, %v", r, p, err)
		}
	}
	for _, code := range []string{"AccountDeactivated", "AccountTakedown"} {
		s.Fail("app.bsky.actor.getProfile", http.StatusBadRequest, code, "", 0)
		if p, err := c.Photo(t.Context(), connector.PhotoRequest{Address: "did:plc:closed"}); err != nil || p.Version != "" {
			t.Errorf("photo after %s = %+v, %v", code, p, err)
		}
		s.Fail("app.bsky.actor.getProfile", http.StatusUnauthorized, code, "", 0)
		if _, err := c.Photo(t.Context(), connector.PhotoRequest{Address: "did:plc:closed"}); !errors.Is(err, connector.ErrLogin) {
			t.Errorf("%s of the owner = %v", code, err)
		}
	}
	s.Fail("app.bsky.actor.getProfile", http.StatusBadGateway, "UpstreamFailure", "", 0)
	if _, err := c.Photo(t.Context(), connector.PhotoRequest{Address: "did:plc:closed"}); err == nil {
		t.Error("a problem of the server removes the photo")
	}
}

func TestReadText(t *testing.T) {
	t.Parallel()
	link := func(start, length int, address string) facet {
		return newFacet(start, length, feature{Kind: linkKind, URI: address})
	}
	for _, x := range []struct {
		text   string
		facets []facet
		want   string
	}{
		{"see example.com/a-long... now", []facet{link(4, 21, "https://example.com/a-long-page")}, "see https://example.com/a-long-page now"},
		{"open bank.example", []facet{link(5, 12, "https://evil.example")}, "open bank.example (https://evil.example)"},
		{"é b", []facet{link(3, 9, "https://out.example"), link(-1, 2, "https://out.example"), link(2, 0, "https://out.example")}, "é b"},
		{"a b", []facet{link(2, 1, "https://b.example"), link(0, 1, "https://a.example"), link(0, 2, "https://again.example")}, "https://a.example https://b.example"},
		{"#climbing", []facet{newFacet(0, 9, feature{Kind: "app.bsky.richtext.facet#tag"})}, "#climbing"},
	} {
		if got, _ := readText(x.text, x.facets, me); got != x.want {
			t.Errorf("%q = %q, want %q", x.text, got, x.want)
		}
	}
	got, mentions := readText("é sam.bsky.social hi", []facet{newFacet(3, 15, feature{Kind: mentionKind, DID: me})}, me)
	if got != "é @sam.bsky.social hi" || len(mentions) != 1 || !mentions[0].Owner || core.TextAt(got, mentions[0].Part) != "@sam.bsky.social" {
		t.Errorf("mention = %q, %+v", got, mentions)
	}
}

func TestLinksOfAText(t *testing.T) {
	t.Parallel()
	text, facets := writeText("é https://a.example, https://b.example", nil, nil)
	var got []string
	for _, f := range facets {
		got = append(got, text[f.Index.Start:f.Index.End]+" "+f.Features[0].URI)
	}
	if !slices.Equal(got, []string{"https://a.example https://a.example", "https://b.example https://b.example"}) {
		t.Errorf("links = %q", got)
	}
}

func TestAPostInAMessage(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		`{"record":{"uri":"at://did:plc:a/app.bsky.feed.post/3k"}}`:        "https://bsky.app/profile/did:plc:a/post/3k",
		`{"record":{"uri":"at://did:plc:a/app.bsky.graph.starterpack/3"}}`: "",
		`{"record":{}}`:                      "",
		`{"joinLinkPreview":{"code":"abc"}}`: "https://bsky.app/chat/abc",
		`null`:                               "",
	} {
		var e *embed
		if err := json.Unmarshal([]byte(text), &e); err != nil || e.link() != want {
			t.Errorf("%s = %q, %v", text, e.link(), err)
		}
	}
}
