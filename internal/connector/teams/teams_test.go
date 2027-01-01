package teams

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/core"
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
	large    bool   // A group has more than one page of members.
	busy     bool   // The next read gets "too many requests".
	status   int    // The error of each request to Graph.
	calls    []string
	limit    int      // The number of requests before Graph stops to work. 0 is no limit.
	wait     string   // The seconds of "too many requests".
	broken   string   // A path that gives an empty answer.
	silent   string   // A path that gets no answer, as on a dead connection.
	changes  []string // Of the groups.
	topic    string   // The name of the group.
}

func start(t *testing.T) *server {
	t.Helper()
	s := &server{messages: map[string][]object{direct: nil, group: nil}, files: map[string][]byte{}, topic: "Launch"}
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
	if s.silent != "" && strings.Contains(r.URL.Path, s.silent) {
		s.mu.Unlock()
		// The server sees the end of the connection only after the request.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done(): // The client gave up.
		case <-time.After(30 * time.Second): // Longer than each test waits.
		}
		return
	}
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
	if s.limit > 0 && len(s.calls) > s.limit {
		answer(500, object{"error": object{"code": "X", "message": "stopped"}})
		return
	}
	if s.broken != "" && strings.Contains(path, s.broken) {
		answer(200, object{})
		return
	}
	if s.status != 0 {
		answer(s.status, object{"error": object{"code": "X", "message": "not now"}})
		return
	}
	if s.busy && r.Method == http.MethodGet {
		s.busy = s.wait != ""
		w.Header().Set("Retry-After", cmp.Or(s.wait, "0"))
		answer(429, object{})
		return
	}
	data, _ := io.ReadAll(r.Body)
	var in struct {
		ChatType    string
		Members     []map[string]any
		Body        object
		Attachments []object
		Mentions    []object
		MessageIDs  []string
		Reply       struct {
			Body        object
			Attachments []object
			Mentions    []object
		} `json:"replyMessage"`
		Reaction string `json:"reactionType"`
	}
	_ = json.Unmarshal(data, &in)
	all := object{}
	_ = json.Unmarshal(data, &all)
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/me":
		answer(200, object{"id": "me", "displayName": "Tom", "userPrincipalName": "tom@acme.example"})
	case path == "/organization":
		answer(200, object{"value": []object{{"id": "acme", "displayName": "Acme"}}})
	case r.Method == http.MethodPatch && strings.Contains(path, "/messages/"), strings.HasSuffix(path, "/softDelete"):
		parts = parts[slices.Index(parts, "chats"):]
		for _, m := range s.messages[parts[1]] {
			if m["id"] != parts[3] {
				continue
			}
			m["lastModifiedDateTime"] = s.now()
			if r.Method == http.MethodPatch {
				m["body"], m["mentions"], m["lastEditedDateTime"] = in.Body, in.Mentions, s.now()
			} else {
				m["deletedDateTime"] = s.now()
			}
		}
		w.WriteHeader(204)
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
	case parts[0] == "users" && parts[1] != "alice":
		answer(404, object{})
	case strings.HasSuffix(path, "/$value"):
		_, _ = w.Write([]byte("png"))
	case parts[0] != "chats":
		answer(404, object{})
	case r.Method == http.MethodPatch, r.Method == http.MethodDelete, strings.HasSuffix(path, "/members") && r.Method == http.MethodPost:
		change := r.Method + " " + strings.Join(parts[2:], "/")
		if topic, ok := all["topic"].(string); ok {
			s.topic = topic
			change += " " + topic
		}
		if who, ok := all["user@odata.bind"].(string); ok {
			change += " " + who[strings.LastIndex(who, "/"):]
		}
		s.changes = append(s.changes, change)
		answer(200, object{})
	case len(parts) == 2:
		answer(200, object{"id": parts[1], "chatType": map[bool]string{true: "group", false: "oneOnOne"}[parts[1] == group], "topic": s.topic, "tenantId": "acme"})
	case parts[2] == "members":
		list := object{"value": []object{
			{"id": "m1", "userId": "me", "displayName": "Tom", "email": "tom@acme.example"},
			{"id": "m2", "userId": "alice", "displayName": "Alice", "email": "alice@acme.example"},
			{"displayName": "no ID"},
		}}
		if s.large {
			list["@odata.nextLink"] = "https://graph.example/more"
		}
		answer(200, list)
	case parts[2] == "markChatReadForUser":
		answer(200, object{})
	case r.Method == http.MethodGet:
		// The second page has the older half.
		after := strings.TrimPrefix(r.URL.Query().Get("$filter"), "lastModifiedDateTime gt ")
		var list []object
		before, old := strings.CutPrefix(after, "createdDateTime lt ")
		for _, m := range s.messages[parts[1]] {
			if old && m["createdDateTime"].(string) < before {
				list = append([]object{m}, list...) // The newest first.
			} else if !old && m["lastModifiedDateTime"].(string) > after {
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
		answer(201, s.add(parts[1], "me", object{"body": in.Reply.Body, "attachments": append(in.Reply.Attachments, quote), "mentions": in.Reply.Mentions}))
	default:
		answer(201, s.add(parts[1], "me", object{"body": in.Body, "attachments": in.Attachments, "mentions": in.Mentions}))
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
	if _, ok := next().(connector.Connected); !ok || c.Workspace() != "Acme" {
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
	// The hub ignores the deletion of a message that it never got.
	gone := s.say(group, "alice", "gone", object{"deletedDateTime": s.now()})
	if e, ok := next().(connector.MessageDeleted); !ok || e.ExternalID != gone {
		t.Errorf("a message that was deleted before Tutti read it = %+v", e)
	}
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

func TestLargeGroupHasOnlyAPartOfItsMembers(t *testing.T) {
	t.Parallel()
	for _, large := range []bool{false, true} {
		s := start(t)
		s.large = large
		ch, err := s.connect(t, nil).load(t.Context(), group)
		if err != nil || len(ch.conv.Members) != 1 || ch.conv.Partial != large {
			t.Errorf("large = %v: %+v, %v", large, ch, err)
		}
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
	// Microsoft is busy. The login is still good, so the hub must try again.
	for _, code := range []string{"temporarily_unavailable", "server_error"} {
		s.mu.Lock()
		s.deny = code
		s.mu.Unlock()
		if err := s.connect(t, nil).Run(ctx, nil); err == nil || errors.Is(err, connector.ErrLogin) || !strings.Contains(err.Error(), "AADSTS1: no.") {
			t.Errorf("%s = %v, want an error that is not of the login", code, err)
		}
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

func TestLoginWithTheAppOfTheServer(t *testing.T) {
	t.Parallel()
	d := start(t).driver()
	d.App = App{Client: client}
	if f := d.Form(); len(f.Fields) != 0 || len(f.Links) != 0 || f.Warning == "" || f.Action == "" {
		t.Errorf("form = %+v", f)
	}
	p, err := d.Start(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if step, err := p.Next(t.Context(), connector.Step{}); err != nil || step.Text != "ABC" {
		t.Errorf("step = %+v, %v", step, err)
	}
	for _, wrong := range []App{{Client: "x"}, {Tenant: client}, {Client: client, Tenant: "x"}} {
		if err := wrong.Check(); err == nil {
			t.Errorf("%+v is possible", wrong)
		}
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
		if got, _ := readText("html", in, nil); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	if got := writeText("<b>\n&", nil); got != "&lt;b&gt;<br>&amp;" {
		t.Errorf("text = %q", got)
	}
}

func TestMentions(t *testing.T) {
	t.Parallel()
	c := &Connector{}
	c.me.ID = "me"
	m := message{Body: body{"html", `<at id="0">Alice</at>&nbsp;<at id="1">Martin</at>, <at id="2">Tom</at> and <at id="3"><b>Everyone</b></at> <at id="4">Robot</at> <at id="9">x</at>`}}
	in := `[{"id":0,"mentioned":{"user":{"id":"alice"}}},{"id":1,"mentioned":{"user":{"id":"alice"}}},{"id":2,"mentioned":{"user":{"id":"me"}}},
		{"id":3,"mentioned":{"conversation":{"id":"c"}}},{"id":4,"mentioned":{}}]`
	if err := json.Unmarshal([]byte(in), &m.Mentions); err != nil {
		t.Fatal(err)
	}
	text, _, got := c.text(m)
	if text != "@Alice @Martin, @Tom and @Everyone @Robot @x" || len(got) != 3 || !got[1].Owner || !got[2].Everyone {
		t.Fatalf("%q %+v", text, got)
	}
	for i, want := range []string{"@Alice @Martin", "@Tom", "@Everyone"} {
		if name := core.TextAt(text, got[i].Part); name != want {
			t.Errorf("mention = %q, want %q", name, want)
		}
	}
	out := connector.Outgoing{ConversationID: "c", Body: "a & @Al\n@everyone", Mentions: []connector.Mention{
		{Part: core.Part{Start: 4, Length: 3}, Address: "alice"}, {Part: core.Part{Start: 8, Length: 9}, Everyone: true},
	}}
	if html := writeText(out.Body, out.Mentions); html != `a &amp; <at id="0">Al</at><br><at id="1">everyone</at>` {
		t.Errorf("html = %s", html)
	}
	data, _ := json.Marshal(writeMentions(out.ConversationID, out.Body, out.Mentions))
	want := `[{"id":0,"mentionText":"Al","mentioned":{"user":{"id":"alice","displayName":"Al","userIdentityType":"aadUser"}}},` +
		`{"id":1,"mentionText":"everyone","mentioned":{"conversation":{"id":"c","displayName":"everyone","conversationIdentityType":"chat"}}}]`
	if string(data) != want {
		t.Errorf("mentions = %s", data)
	}
}

// Graph can stop to work at each request, and the hub can stop to accept
// events. The connector must tell it.
func TestGraphStops(t *testing.T) {
	t.Parallel()
	for _, hub := range []bool{false, true} {
		limit := 1
		for complete := false; !complete; limit++ {
			if limit > 40 {
				t.Fatal("the messages never arrive")
			}
			s := start(t)
			if !hub {
				s.limit = limit
			}
			s.say(group, "alice", "one", nil)
			s.say(direct, "alice", "two", nil)
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			n, full := 0, errors.New("the hub is full")
			err := s.connect(t, nil).Run(ctx, func(context.Context, connector.Event) error {
				n++
				if hub && n == limit {
					stop()
					return full
				}
				if n == 3 {
					complete = true
					stop()
				}
				return nil
			})
			if err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%d = %v", limit, err)
			}
			stop()
		}
	}
}

func TestSendProblems(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	message := connector.Outgoing{ConversationID: direct, Body: "x", Files: []connector.File{{Name: `a:b?.txt`, Data: []byte("data")}}}
	complete := false
	for limit := 1; !complete && limit < 20; limit++ {
		s := start(t)
		s.limit = limit
		_, err := s.connect(t, nil).Send(ctx, message)
		complete = err == nil
		if _, ok := s.files["https://acme.sharepoint.com/Tutti/a_b_.txt"]; complete && !ok {
			t.Errorf("files = %v", s.files)
		}
	}
	if !complete {
		t.Error("the file never leaves")
	}
	for path, want := range map[string]string{"/content": "no ID", "/messages": "look at Teams"} {
		s := start(t)
		s.broken = path
		if _, err := s.connect(t, nil).Send(ctx, message); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v", path, err)
		}
	}
	s := start(t)
	id := s.say(direct, "me", "x", object{})
	m := s.messages[direct][0]
	if err := s.connect(t, nil).Edit(ctx, connector.Edit{ConversationID: direct, ExternalID: id, Body: "@Al", Mentions: []connector.Mention{{Part: core.Part{Length: 3}, Address: "alice"}}}); err != nil || len(m["mentions"].([]object)) != 1 {
		t.Errorf("edit = %v, %v", m, err)
	}
	s.status = 500
	if err := s.connect(t, nil).Delete(ctx, direct, id); err == nil {
		t.Error("a deletion without Teams works")
	}
	s = start(t)
	s.busy, s.wait = true, "60"
	c := s.connect(t, nil)
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if err := c.graph.read(short, "/me", &object{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a long wait = %v", err)
	}
	if !errors.Is(c.AnswerCall(ctx, ""), connector.ErrUnsupported) || !errors.Is(c.EndCall(ctx, ""), connector.ErrUnsupported) {
		t.Error("Teams has calls")
	}
	// The login stops when the user closes the window, or without Graph.
	for _, limited := range []bool{true, false} {
		s := start(t)
		s.pending = map[bool]int{true: 0, false: 1000}[limited]
		if limited {
			s.limit, s.calls = 1, []string{"before"}
		}
		p, err := s.driver().Start(ctx, map[string]string{"client": client})
		if err != nil {
			t.Fatal(err)
		}
		step, err := p.Next(ctx, connector.Step{})
		if err != nil {
			t.Fatal(err)
		}
		short, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		if step, err = p.Next(short, step); limited != (err != nil) || step.Kind == connector.StepDone {
			t.Errorf("limited %v: %+v, %v", limited, step, err)
		}
		p.Close()
		if _, err := p.Next(ctx, step); err == nil {
			t.Error("the login works after its end")
		}
	}
	down := start(t)
	down.Close()
	if _, err := down.driver().Start(ctx, map[string]string{"client": client}); err == nil {
		t.Error("a login without Microsoft works")
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	s := start(t)
	at := func(days int) object {
		when := time.Now().AddDate(0, 0, -days).UTC().Format("2006-01-02T15:04:05.000Z")
		return object{"createdDateTime": when, "lastModifiedDateTime": when}
	}
	s.say(group, "alice", "oldest", at(90))
	s.say(group, "alice", "old", at(60))
	s.say(group, "alice", "new", at(1))
	c := s.connect(t, nil)
	var got []string
	before := connector.Place{At: time.Now().AddDate(0, 0, -30)}
	page, err := c.Older(t.Context(), group, before)
	for _, e := range page.Events {
		got = append(got, e.(connector.MessageReceived).Body)
	}
	if err != nil || strings.Join(got, "|") != "oldest" || page.Next == nil || !page.Next.At.Before(before.At) {
		t.Errorf("the first page = %q, %v, %v", got, page.Next, err)
	}
	if page, err := c.Older(t.Context(), group, connector.Place{At: time.Now().AddDate(0, 0, -80)}); err != nil || len(page.Events) != 1 || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	c.ReadBack(100 * 24 * time.Hour)
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	bodies := map[string]bool{}
	_ = c.Run(ctx, func(_ context.Context, e connector.Event) error {
		if m, ok := e.(connector.MessageReceived); ok {
			if bodies[m.Body] = true; len(bodies) == 3 {
				stop()
			}
		}
		return nil
	})
	if len(bodies) != 3 {
		t.Errorf("a longer period = %v", bodies)
	}
	s.mu.Lock()
	s.status = 500
	s.mu.Unlock()
	if _, err := c.Older(t.Context(), group, before); err == nil {
		t.Error("a problem of Graph is not an error")
	}
	if _, err := c.Older(t.Context(), "unknown", before); err == nil {
		t.Error("an unknown chat is not an error")
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := s.connect(t, nil)
	photo := func(address string) connector.Photo {
		t.Helper()
		p, err := c.Photo(t.Context(), connector.PhotoRequest{Address: address})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := photo("alice"); string(p.Data) != "png" || p.Version == "" {
		t.Errorf("photo = %+v", p)
	}
	for _, address := range []string{"bob", ""} {
		if p := photo(address); p.Data != nil || p.Version != "" {
			t.Errorf("photo of %q = %+v", address, p)
		}
	}
	s.status = 403 // An old login has no right for the photos.
	if p := photo("alice"); p.Data != nil {
		t.Errorf("photo without a right = %+v", p)
	}
	s.status = 500
	if _, err := c.Photo(t.Context(), connector.PhotoRequest{Address: "alice"}); err == nil {
		t.Error("no error")
	}
}

// A person deletes a message while the hub is off. The hub has the text from
// before, so the new connector must tell the deletion.
func TestDeletionWhileTuttiWasOff(t *testing.T) {
	t.Parallel()
	s := start(t)
	id := s.say(group, "alice", "secret", nil)
	s.change(id, func(m object) { m["deletedDateTime"] = s.now() })
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	var got []connector.Event
	_ = s.connect(t, nil).Run(ctx, func(_ context.Context, e connector.Event) error {
		if _, ok := e.(connector.Connected); !ok {
			got = append(got, e)
			stop()
		}
		return nil
	})
	if len(got) != 1 {
		t.Fatalf("events = %+v, want one deletion", got)
	}
	if e, ok := got[0].(connector.MessageDeleted); !ok || e.ExternalID != id || e.ConversationID != group || e.At.IsZero() {
		t.Errorf("event = %+v, want the deletion of %s", got[0], id)
	}
}

// A connection can die without an error. Each request has an end, so that Run
// tells the hub, and a send does not wait behind the renewal of the token.
func TestNoAnswer(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/login/", "/me/chats", "/messages"} {
		s := start(t)
		s.say(group, "alice", "one", nil)
		s.silent = path
		c := s.connect(t, nil)
		c.graph.wait = 100 * time.Millisecond
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		err := c.Run(ctx, func(context.Context, connector.Event) error { return nil })
		if err == nil || ctx.Err() != nil || errors.Is(err, connector.ErrLogin) {
			t.Errorf("%s without an answer: Run = %v, want an error before the end of the test", path, err)
		}
		// A file gets more time than a question.
		began := time.Now()
		if _, err := c.Download(ctx, s.URL+"/v1.0/chats/x/messages/y/hostedContents/z/$value"); path == "/messages" && (err == nil || time.Since(began) < 500*time.Millisecond) {
			t.Errorf("a file without an answer = %v after %s", err, time.Since(began))
		}
		stop()
	}
}

// The hub waits longer after each failure, and starts at one second again
// after Connected. A second run knows the user without a request. So Connected
// comes only after an answer of Graph, or a busy Microsoft gets a new request
// each second.
func TestConnectedAfterGraphAnswers(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := s.connect(t, nil)
	run := func() (connected int, err error) {
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		defer stop()
		err = c.Run(ctx, func(_ context.Context, e connector.Event) error {
			if _, ok := e.(connector.Connected); ok {
				connected++
				stop()
			}
			return nil
		})
		return connected, err
	}
	if n, err := run(); n != 1 {
		t.Fatalf("the first run: %d times connected, %v", n, err)
	}
	// The token is old, and Microsoft is busy.
	c.graph.mu.Lock()
	c.graph.ends = time.Time{}
	c.graph.mu.Unlock()
	s.mu.Lock()
	s.deny = "temporarily_unavailable"
	s.mu.Unlock()
	if n, err := run(); n != 0 || err == nil || errors.Is(err, connector.ErrLogin) || errors.Is(err, context.Canceled) {
		t.Errorf("a run with a busy Microsoft: %d times connected, %v, want no connection and a plain error", n, err)
	}
	s.mu.Lock()
	s.deny = ""
	s.mu.Unlock()
	if n, err := run(); n != 1 {
		t.Errorf("the run after: %d times connected, %v", n, err)
	}
}

func TestChangeGroup(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.say(group, "alice", "first", nil)
	c := s.connect(t, nil)
	events := make(chan connector.Event, 64)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Run(ctx, func(_ context.Context, e connector.Event) error { events <- e; return nil })
	}()
	t.Cleanup(func() { stop(); <-done })
	next := func() connector.MessageReceived {
		t.Helper()
		for {
			select {
			case e := <-events:
				if m, ok := e.(connector.MessageReceived); ok {
					return m
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no message")
			}
		}
	}
	if m := next(); m.Conversation.Title != "Launch" {
		t.Errorf("title = %q", m.Conversation.Title)
	}
	for _, g := range []connector.GroupChange{{Rename: "Trip"}, {Add: "bob"}, {Remove: "alice"}, {Remove: "nobody"}, {Leave: true}} {
		g.ConversationID = group
		if err := c.ChangeGroup(ctx, g); err != nil {
			t.Error(err)
		}
	}
	s.mu.Lock()
	got := strings.Join(s.changes, "|")
	s.mu.Unlock()
	if want := "PATCH  Trip|POST members /users('bob')|DELETE members/m2|DELETE members/m1"; got != want {
		t.Errorf("changes = %q", got)
	}
	// The new name arrives, and no message arrives two times.
	s.say(group, "alice", "second", nil)
	if m := next(); m.Body != "second" || m.Conversation.Title != "Trip" {
		t.Errorf("message = %+v", m)
	}
	s.mu.Lock()
	s.status = 403
	s.mu.Unlock()
	other := s.connect(t, nil)
	for _, g := range []connector.GroupChange{{Rename: "Trip"}, {Remove: "alice"}, {Leave: true}} {
		g.ConversationID = group
		if err := other.ChangeGroup(ctx, g); err == nil {
			t.Errorf("%+v works", g)
		}
	}
}
