package teams

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

type object = map[string]any

const (
	client = "00000000-0000-0000-0000-000000000001"
	direct = "19:alice@unq"
	group  = "19:group@thread.v2"
)

func TestMain(m *testing.M) {
	poll = 20 * time.Millisecond
	os.Exit(m.Run())
}

// server is a small Microsoft.
type server struct {
	*httptest.Server
	mu       sync.Mutex
	n        int
	messages map[string][]object
	files    map[string][]byte
	pending  int    // The answers "authorization_pending" that are left.
	deny     string // The error of the login.
	busy     bool   // The next read gets "too many requests".
	status   int    // The error of each request to Graph.
	calls    []string
}

func start(t *testing.T) *server {
	t.Helper()
	s := &server{messages: map[string][]object{direct: nil, group: nil}, files: map[string][]byte{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *server) driver() Driver { return Driver{API: s.URL + "/v1.0", Auth: s.URL + "/login"} }

func (s *server) connect(t *testing.T, save func(json.RawMessage) error) *Connector {
	t.Helper()
	c, err := s.driver().Open(json.RawMessage(`{"Client":"c","Tenant":"organizations","Refresh":"r0"}`), save)
	if err != nil {
		t.Fatal(err)
	}
	return c.(*Connector)
}

func (s *server) now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func user(id string) object {
	return object{"user": object{"id": id, "displayName": strings.ToUpper(id[:1]) + id[1:]}}
}

// add stores a message. The caller holds the lock.
func (s *server) add(chat, from string, more object) object {
	s.n++
	m := object{
		"id": fmt.Sprint("m", s.n), "messageType": "message", "createdDateTime": s.now(), "lastModifiedDateTime": s.now(),
		"from": user(from), "body": object{"contentType": "html", "content": ""}, "attachments": []object{},
	}
	for k, v := range more {
		m[k] = v
	}
	s.messages[chat] = append(s.messages[chat], m)
	return m
}

func (s *server) say(chat, from, html string, more object) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.add(chat, from, more)
	m["body"] = object{"contentType": "html", "content": html}
	return m["id"].(string)
}

func (s *server) change(id string, change func(object)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages[group] {
		if m["id"] == id {
			m["lastModifiedDateTime"] = s.now()
			change(m)
		}
	}
}

func (s *server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	answer := func(status int, v any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	if path, ok := strings.CutPrefix(r.URL.Path, "/login/"); ok {
		_ = r.ParseForm()
		switch {
		case s.deny != "" && s.pending == 0:
			answer(400, object{"error": s.deny, "error_description": "AADSTS1: no.\r\nTrace"})
		case strings.HasSuffix(path, "/devicecode"):
			answer(200, object{"device_code": "dev", "user_code": "ABC", "verification_uri": "https://microsoft.com/devicelogin"})
		case r.Form.Get("device_code") != "" && s.pending > 0:
			s.pending--
			answer(400, object{"error": map[bool]string{true: "slow_down", false: "authorization_pending"}[s.pending == 5]})
		default:
			s.n++
			answer(200, object{"access_token": "token", "refresh_token": fmt.Sprint("r", s.n), "expires_in": 3600})
		}
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1.0")
	s.calls = append(s.calls, r.Method+" "+path)
	if r.Header.Get("Authorization") != "Bearer token" {
		answer(401, object{})
		return
	}
	if s.status != 0 {
		answer(s.status, object{"error": object{"code": "X", "message": "not now"}})
		return
	}
	if s.busy && r.Method == http.MethodGet {
		s.busy = false
		w.Header().Set("Retry-After", "0")
		answer(429, object{})
		return
	}
	data, _ := io.ReadAll(r.Body)
	var in struct {
		ChatType    string
		Members     []map[string]any
		Body        object
		Attachments []object
		MessageIDs  []string
		Reply       struct {
			Body        object
			Attachments []object
		} `json:"replyMessage"`
		Reaction string `json:"reactionType"`
	}
	_ = json.Unmarshal(data, &in)
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/me":
		answer(200, object{"id": "me", "displayName": "Tom", "userPrincipalName": "tom@acme.example"})
	case path == "/me/chats":
		var list []object
		for id, all := range s.messages {
			c := object{"id": id, "viewpoint": object{"lastMessageReadDateTime": "0001-01-01T00:00:00Z"}}
			if len(all) > 0 {
				c["lastMessagePreview"] = object{"createdDateTime": all[len(all)-1]["createdDateTime"]}
			}
			list = append(list, c)
		}
		answer(200, object{"value": list})
	case path == "/chats":
		if in.ChatType == "group" {
			answer(201, object{"id": group})
		} else {
			answer(201, object{"id": direct})
		}
	case strings.HasPrefix(path, "/me/drive/root:/Tutti/"):
		name := strings.TrimSuffix(strings.TrimPrefix(path, "/me/drive/root:/Tutti/"), ":/content")
		url := "https://acme.sharepoint.com/Tutti/" + name
		s.files[url] = data
		answer(201, object{"id": "item1", "name": name, "eTag": `"{DEADBEEF-0000-0000-0000-000000000001},1"`, "webUrl": url})
	case strings.HasSuffix(path, "/invite"):
		answer(200, object{})
	case strings.HasPrefix(path, "/shares/u!"):
		url, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(parts[1], "u!"))
		if data, ok := s.files[string(url)]; ok {
			_, _ = w.Write(data)
		} else {
			answer(404, object{})
		}
	case strings.HasSuffix(path, "/$value"):
		_, _ = w.Write([]byte("png"))
	case parts[0] != "chats":
		answer(404, object{})
	case len(parts) == 2:
		answer(200, object{"id": parts[1], "chatType": map[bool]string{true: "group", false: "oneOnOne"}[parts[1] == group], "topic": "Launch", "tenantId": "acme"})
	case parts[2] == "members":
		answer(200, object{"value": []object{
			{"userId": "me", "displayName": "Tom", "email": "tom@acme.example"},
			{"userId": "alice", "displayName": "Alice", "email": "alice@acme.example"},
			{"displayName": "no ID"},
		}})
	case parts[2] == "markChatReadForUser":
		answer(200, object{})
	case r.Method == http.MethodGet:
		// The second page has the older half.
		after := strings.TrimPrefix(r.URL.Query().Get("$filter"), "lastModifiedDateTime gt ")
		var list []object
		for _, m := range s.messages[parts[1]] {
			if m["lastModifiedDateTime"].(string) > after {
				list = append(list, m)
			}
		}
		out := object{"value": list}
		if len(list) > 1 && r.URL.Query().Get("page") == "" {
			out = object{"value": list[1:], "@odata.nextLink": s.URL + r.URL.Path + "?page=2&" + r.URL.RawQuery}
		} else if len(list) > 1 {
			out["value"] = list[:1]
		}
		answer(200, out)
	case strings.HasSuffix(path, "etReaction"):
		for _, m := range s.messages[parts[1]] {
			if m["id"] == parts[3] {
				m["lastModifiedDateTime"] = s.now()
				m["reactions"] = []object{}
				if parts[4] == "setReaction" {
					m["reactions"] = []object{{"reactionType": in.Reaction, "createdDateTime": s.now(), "user": user("me")}}
				}
			}
		}
		w.WriteHeader(204)
	case strings.HasSuffix(path, "/replyWithQuote"):
		quote := object{"id": in.MessageIDs[0], "contentType": "messageReference", "content": `{"messageId":"` + in.MessageIDs[0] + `"}`}
		answer(201, s.add(parts[1], "me", object{"body": in.Reply.Body, "attachments": append(in.Reply.Attachments, quote)}))
	default:
		answer(201, s.add(parts[1], "me", object{"body": in.Body, "attachments": in.Attachments}))
	}
}

func TestContract(t *testing.T) {
	t.Parallel()
	contracttest.Run(t, start(t).connect(t, nil), "alice")
}

func TestEvents(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.busy = true
	first := s.say(group, "alice", `<p>Hi <at id="0">Tom</at>&nbsp;<emoji alt="🎉"></emoji></p><p><a href="https://example.com/long">the page</a></p>`,
		object{"mentions": []object{{"mentioned": user("me")}}})
	s.say(group, "me", "second", nil)
	events := make(chan connector.Event, 64)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	c := s.connect(t, nil)
	go func() {
		defer close(done)
		_ = c.Run(ctx, func(_ context.Context, e connector.Event) error { events <- e; return nil })
	}()
	t.Cleanup(func() { stop(); <-done })
	next := func() connector.Event {
		t.Helper()
		select {
		case e := <-events:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("no event")
			return nil
		}
	}
	message := func() connector.MessageReceived {
		t.Helper()
		e := next()
		m, ok := e.(connector.MessageReceived)
		if !ok {
			t.Fatalf("event = %+v", e)
		}
		return m
	}
	if _, ok := next().(connector.Connected); !ok {
		t.Fatal("not connected")
	}
	if m := message(); m.Body != "Hi @Tom 🎉\nthe page (https://example.com/long)" || !m.Mentioned || m.Conversation.Title != "Launch" ||
		len(m.Conversation.Members) != 1 || m.Sender.Email != "alice@acme.example" || m.Seen {
		t.Errorf("message = %+v", m)
	}
	if m := message(); m.Body != "second" || m.Sender != nil {
		t.Errorf("mine = %+v", m)
	}
	// These are not messages of a person.
	s.say(group, "alice", "joined", object{"messageType": "systemEventMessage"})
	s.say(group, "alice", "robot", object{"from": object{"application": object{"id": "x"}}})
	s.say(group, "alice", "gone", object{"deletedDateTime": s.now()})
	picture := s.URL + "/v1.0/chats/x/messages/y/hostedContents/z/$value"
	s.say(direct, "carol", `<img src="`+picture+`"><img alt="sticker">`, nil)
	if m := message(); m.Conversation.Peer.Name != "Alice" || m.Sender.Name != "Carol" || len(m.Files) != 1 || m.Body != "sticker" {
		t.Errorf("picture = %+v", m)
	}
	if data, err := c.Download(ctx, picture); err != nil || string(data) != "png" {
		t.Errorf("picture = %q, %v", data, err)
	}
	s.say(direct, "alice", "", nil)
	if m := message(); m.Body != "[This message is only in Teams]" {
		t.Errorf("empty = %+v", m)
	}
	s.change(first, func(m object) {
		m["reactions"] = []object{{"reactionType": "like", "createdDateTime": s.now(), "user": user("alice")}, {"reactionType": "custom", "user": user("alice")}}
	})
	if e, ok := next().(connector.ReactionChanged); !ok || e.Emoji != "👍" || e.From.Name != "Alice" || e.Removed {
		t.Errorf("reaction = %+v", e)
	}
	s.change(first, func(m object) { m["reactions"] = []object{} })
	if e, ok := next().(connector.ReactionChanged); !ok || !e.Removed {
		t.Errorf("reaction = %+v", e)
	}
	s.change(first, func(m object) {
		m["body"], m["lastEditedDateTime"] = object{"contentType": "text", "content": " better "}, s.now()
	})
	if e, ok := next().(connector.MessageEdited); !ok || e.Body != "better" || e.ExternalID != first {
		t.Errorf("edit = %+v", e)
	}
	s.change(first, func(m object) { m["deletedDateTime"] = s.now() })
	if e, ok := next().(connector.MessageDeleted); !ok || e.ExternalID != first {
		t.Errorf("deletion = %+v", e)
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()
	s := start(t)
	var saved Login
	c := s.connect(t, func(l json.RawMessage) error { return json.Unmarshal(l, &saved) })
	ctx := t.Context()
	if err := c.React(ctx, connector.Reaction{ConversationID: direct, ExternalID: "m1", Emoji: "👍", Remove: true}); err != nil {
		t.Error(err)
	}
	if saved.Refresh != "r1" || saved.Client != "c" {
		t.Errorf("the new token is lost: %+v", saved)
	}
	// Tutti never repeats a send.
	s.mu.Lock()
	s.status, s.calls = 503, nil
	s.mu.Unlock()
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: direct, Body: "x"}); err == nil || !strings.Contains(err.Error(), "not now") {
		t.Errorf("error = %v", err)
	}
	if len(s.calls) != 1 {
		t.Errorf("requests = %v", s.calls)
	}
	s.mu.Lock()
	s.status = 401
	s.mu.Unlock()
	if _, err := c.OpenDirect(ctx, "alice"); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("error = %v", err)
	}
	// The token goes to Graph only.
	if _, err := c.graph.do(ctx, http.MethodGet, "https://example.com/", "", nil); err == nil {
		t.Error("a request to a different server")
	}
	s.deny = "invalid_grant"
	if err := s.connect(t, nil).Run(ctx, nil); !errors.Is(err, connector.ErrLogin) || !strings.Contains(err.Error(), "AADSTS1: no.") {
		t.Errorf("error = %v", err)
	}
	s.Close()
	if err := s.connect(t, nil).Run(ctx, nil); err == nil || errors.Is(err, connector.ErrLogin) {
		t.Errorf("no network = %v", err)
	}
}

func TestLogin(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.driver()
	ctx := t.Context()
	if d.Network() != "teams" || len(d.Form().Fields) != 2 {
		t.Error("form")
	}
	if _, err := d.Start(ctx, map[string]string{"client": "../x"}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a wrong ID = %v", err)
	}
	s.pending = 3
	p, err := d.Start(ctx, map[string]string{"client": client})
	if err != nil {
		t.Fatal(err)
	}
	step, err := p.Next(ctx, connector.Step{})
	if err != nil || step.Kind != connector.StepOpen || step.Text != "ABC" || step.URL == "" {
		t.Fatalf("step = %+v, %v", step, err)
	}
	step, err = p.Next(ctx, step)
	if err != nil || step.Address != "tom@acme.example" || !strings.Contains(string(step.Login), `"Refresh":"r`) {
		t.Errorf("step = %+v, %v", step, err)
	}
	for code, text := range map[string]string{"authorization_declined": "did not permit", "expired_token": "too old", "strange": "AADSTS1"} {
		s.mu.Lock()
		s.deny, s.pending = "", 1
		s.mu.Unlock()
		p, err := d.Start(ctx, map[string]string{"client": client})
		if err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		s.deny = code
		s.mu.Unlock()
		for step := (connector.Step{}); err == nil && step.Kind != connector.StepDone; {
			step, err = p.Next(ctx, step)
		}
		if err == nil || !strings.Contains(err.Error(), text) {
			t.Errorf("%s = %v", code, err)
		}
	}
	s.pending = 0
	if _, err := d.Start(ctx, map[string]string{"client": client}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("an unknown app = %v", err)
	}
	if _, err := d.Open(json.RawMessage("["), nil); err == nil {
		t.Error("a wrong login opens")
	}
}

func TestText(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"<ul><li>a</li><li>b</li></ul>":                 "- a\n- b",
		`<a href="https://x.y">https://x.y</a>`:         "https://x.y",
		"a<br>b<div>c</div>":                            "a\nb\nc",
		"&lt;b&gt;":                                     "<b>",
		`<attachment id="1"></attachment><p>answer</p>`: "answer",
	} {
		if got, _ := readText("html", in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	if got := writeText("<b>\n&"); got != "&lt;b&gt;<br>&amp;" {
		t.Errorf("text = %q", got)
	}
}
