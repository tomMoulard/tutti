package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/core"
)

type object = map[string]any

// server is a small Slack.
type server struct {
	*httptest.Server
	mu      sync.Mutex
	socket  *websocket.Conn
	last    int
	history []object
	more    bool   // The history has older messages.
	latest  string // The end of the last request for the history.
	files   map[string]object
	busy    bool   // The next request gets "too many requests".
	refuse  string // The code of an error for each request.
	upload  string
	changes []string // Of the groups.
	names   []string // The requests.
	limit   int      // The number of requests before Slack stops to work. 0 is no limit.
	secret  bool     // Slack does not tell where a file is.
	wait    string   // The seconds of "too many requests".
	queue   []object // The events before the app listens.
	photo   string   // The address of the photo of each person.
	silent  string   // A request that gets no answer, as on a dead connection.
	many    int      // The number of other chats on the first page of the chats.
	slow    time.Duration
	// The requests for a person at the same time, and their highest number.
	asking, most atomic.Int64
}

func start(t *testing.T) *server {
	t.Helper()
	s := &server{files: map[string]object{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *server) driver() Driver { return Driver{API: s.URL + "/api/"} }

func (s *server) connect(t *testing.T) connector.Connector {
	t.Helper()
	c, err := s.driver().Open(json.RawMessage(`{"User": "xoxp-1", "App": "xapp-1"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (s *server) ts() string {
	s.last++
	return fmt.Sprintf("%d.%06d", time.Now().Unix(), s.last)
}

// emit sends an event to the app. The caller holds the lock.
func (s *server) emit(event object) {
	e := object{
		"envelope_id": fmt.Sprint("e", s.last), "type": "events_api",
		"payload": object{"type": "event_callback", "event": event},
	}
	if s.socket == nil {
		s.queue = append(s.queue, e)
		return
	}
	_ = s.socket.WriteJSON(e)
}

func (s *server) say(user, channel, text string, more object) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := object{"type": "message", "user": user, "channel": channel, "text": text, "ts": s.ts()}
	for k, v := range more {
		m[k] = v
	}
	s.emit(m)
	return m["ts"].(string)
}

func (s *server) serve(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if name == "socket" {
		up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		s.mu.Lock()
		s.socket = conn
		_ = conn.WriteJSON(object{"type": "hello"})
		for _, e := range s.queue {
			_ = conn.WriteJSON(e)
		}
		s.mu.Unlock()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}
	if strings.HasPrefix(r.URL.Path, "/files/") {
		_, _ = w.Write([]byte("data"))
		return
	}
	_ = r.ParseMultipartForm(1 << 20)
	if name == "users.info" && s.slow > 0 {
		n := s.asking.Add(1)
		for old := s.most.Load(); n > old && !s.most.CompareAndSwap(old, n); old = s.most.Load() {
		}
		time.Sleep(s.slow)
		s.asking.Add(-1)
	}
	s.mu.Lock()
	if s.silent != "" && name == s.silent {
		s.mu.Unlock()
		select {
		case <-r.Context().Done(): // The client gave up.
		case <-time.After(30 * time.Second): // Longer than each test waits.
		}
		return
	}
	defer s.mu.Unlock()
	if name == "upload" {
		f, _, err := r.FormFile("file")
		if err == nil {
			data, _ := io.ReadAll(f)
			s.upload = string(data)
		}
		return
	}
	s.names = append(s.names, name)
	if s.busy {
		s.busy = s.wait != ""
		w.Header().Set("Retry-After", cmp.Or(s.wait, "0"))
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	out := object{"ok": true}
	if s.limit > 0 && len(s.names) > s.limit {
		out = object{"ok": false, "error": "internal_error"}
	} else if s.refuse != "" {
		out = object{"ok": false, "error": s.refuse}
	} else if err := s.answer(name, r, out); err != "" {
		out = object{"ok": false, "error": err}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (s *server) answer(name string, r *http.Request, out object) string {
	form := r.Form.Get
	switch name {
	case "auth.test":
		out["user_id"], out["user"], out["team"] = "ME", "tom", "Acme"
	case "apps.connections.open":
		out["url"] = "ws" + strings.TrimPrefix(s.URL, "http") + "/socket"
	case "conversations.open":
		if strings.Contains(form("users"), ",") {
			out["channel"] = object{"id": "G1"}
		} else {
			out["channel"] = object{"id": "D-" + form("users")}
		}
	case "conversations.info":
		switch id := form("channel"); {
		case strings.HasPrefix(id, "D-"):
			out["channel"] = object{"id": id, "is_im": true, "user": id[2:], "last_read": "1"}
		case id == "C1":
			out["channel"] = object{"id": id, "name": "general", "is_channel": true}
		case id == "C2":
			out["channel"] = object{"id": id, "name": "large", "is_channel": true}
		case id == "G1":
			out["channel"] = object{"id": id, "is_mpim": true}
		default:
			return "channel_not_found"
		}
	case "conversations.members":
		if form("channel") == "C2" {
			out["members"] = []string{"U1", "ME", "U2", "U3", "U4", "U5", "U6"}
			out["response_metadata"] = object{"next_cursor": "more"}
			return ""
		}
		out["members"] = []string{"ME", "ALICE", "GHOST"}
	case "conversations.rename", "conversations.invite", "conversations.kick", "conversations.leave":
		s.changes = append(s.changes, strings.TrimSpace(strings.Join([]string{name, form("channel"), form("name"), form("users"), form("user")}, " ")))
		if form("channel") == "G2" {
			return "method_not_supported_for_channel_type"
		}
		out["channel"] = object{"id": form("channel")}
	case "usergroups.users.list":
		switch form("usergroup") {
		case "S1":
			out["users"] = []string{"ME", "ALICE", "GHOST"}
		case "secret":
			return "missing_scope"
		default:
			return "no_such_subteam"
		}
	case "users.getPresence":
		out["presence"] = map[bool]string{true: "active", false: "away"}[form("user") == "ALICE"]
	case "users.info":
		if form("user") == "GHOST" {
			return "user_not_found"
		}
		out["user"] = object{"id": form("user"), "profile": object{"display_name": "Alice", "email": "alice@example.com", "phone": "+33600000002", "image_192": s.photo}}
	case "users.conversations":
		if s.many > 0 && form("cursor") == "" {
			list := make([]object, s.many)
			for i := range list {
				list[i] = object{"id": fmt.Sprint("D-U", i), "is_im": true}
			}
			out["channels"], out["response_metadata"] = list, object{"next_cursor": "second"}
			return ""
		}
		out["channels"] = []object{{"id": "D-ALICE", "is_im": true}, {"id": "D-BOB", "is_im": true}}
	case "conversations.history":
		if form("channel") == "gone" {
			return "channel_not_found"
		}
		if form("channel") == "D-ALICE" {
			out["messages"], out["has_more"], s.latest = s.history, s.more, form("latest")
		}
	case "conversations.replies":
		out["messages"] = []object{
			{"type": "message", "user": "ALICE", "text": "question", "ts": form("ts"), "thread_ts": form("ts")},
			{"type": "message", "user": "ME", "text": "answer", "ts": "100.000009", "thread_ts": form("ts")},
		}
	case "chat.postMessage":
		m := object{"type": "message", "user": "ME", "channel": form("channel"), "text": form("text"), "ts": s.ts()}
		if t := form("thread_ts"); t != "" {
			m["thread_ts"] = t
		}
		out["ts"], out["channel"] = m["ts"], form("channel")
		s.emit(m)
	case "files.getUploadURLExternal":
		id := fmt.Sprint("F", len(s.files)+1)
		s.files[id] = object{"id": id, "name": form("filename"), "url_private_download": s.URL + "/files/" + id}
		out["file_id"], out["upload_url"] = id, s.URL+"/upload"
	case "files.completeUploadExternal":
		var list []object
		_ = json.Unmarshal([]byte(form("files")), &list)
		id := list[0]["id"].(string)
		m := object{"type": "message", "subtype": "file_share", "user": "ME", "channel": form("channel_id"), "text": form("initial_comment"), "ts": s.ts(), "files": []object{s.files[id]}}
		if t := form("thread_ts"); t != "" {
			m["thread_ts"] = t
		}
		s.files[id]["shares"] = object{"private": object{form("channel_id"): []object{{"ts": m["ts"]}}}}
		out["files"] = []object{{"id": id}}
		s.emit(m)
	case "files.info":
		out["file"] = s.files[form("file")]
		if s.secret {
			out["file"] = object{"id": form("file")}
		}
	case "chat.update", "chat.delete":
		if form("ts") == "gone" {
			return "message_not_found"
		}
		e := object{"type": "message", "channel": form("channel"), "ts": s.ts(), "event_ts": s.ts()}
		if name == "chat.update" {
			e["subtype"], e["message"] = "message_changed", object{"type": "message", "user": "ME", "text": form("text"), "ts": form("ts"), "edited": object{"user": "ME", "ts": s.ts()}}
		} else {
			e["subtype"], e["deleted_ts"] = "message_deleted", form("ts")
		}
		s.emit(e)
	case "reactions.add", "reactions.remove":
		if form("name") == "eyes" {
			return "already_reacted"
		}
		kind := map[string]string{"reactions.add": "reaction_added", "reactions.remove": "reaction_removed"}[name]
		s.emit(object{"type": kind, "user": "ME", "reaction": form("name"), "event_ts": s.ts(), "item": object{"type": "message", "channel": form("channel"), "ts": form("timestamp")}})
	default:
		return "unknown_method"
	}
	return ""
}

func TestContract(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.photo = s.URL + "/files/alice"
	contracttest.Run(t, s.connect(t), "ALICE")
}

func TestNamedGroup(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	connected := start(t).connect(t)
	listen(t, connected)
	c := connected.(connector.Grouper)
	members, count, err := c.NamedGroup(ctx, "S1")
	if err != nil || count != 3 || len(members) != 2 || members[0].Name != "Alice" {
		t.Errorf("members = %+v of %d, %v", members, count, err)
	}
	if _, _, err := c.NamedGroup(ctx, "secret"); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("without the right = %v", err)
	}
	if _, _, err := c.NamedGroup(ctx, "S9"); err == nil || errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("no such group = %v", err)
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.photo = s.URL + "/files/alice"
	c := s.connect(t).(connector.Photographer)
	photo := func(address string) connector.Photo {
		t.Helper()
		p, err := c.Photo(t.Context(), connector.PhotoRequest{Address: address})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := photo("ALICE"); string(p.Data) != "data" || p.Version != s.photo {
		t.Errorf("photo = %+v", p)
	}
	if p := photo("GHOST"); p.Data != nil {
		t.Errorf("photo of nobody = %+v", p)
	}
	if p := photo(""); p.Data != nil {
		t.Errorf("photo of a group = %+v", p)
	}
	s.photo = "https://photos.example/alice.png"
	if p := photo("ALICE"); p.Data != nil || p.Version != "" {
		t.Errorf("photo of a different company = %+v", p)
	}
	s.mu.Lock()
	s.wait, s.busy = "60", true
	s.mu.Unlock()
	ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	if _, err := c.Photo(ctx, connector.PhotoRequest{Address: "ALICE"}); err == nil {
		t.Error("no error without an answer")
	}
}

// listen runs a connector and returns its events.
func listen(t *testing.T, c connector.Connector) func() connector.Event {
	t.Helper()
	events := make(chan connector.Event, 64)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Run(ctx, func(_ context.Context, e connector.Event) error { events <- e; return nil })
	}()
	t.Cleanup(func() { stop(); <-done })
	next := func() connector.Event {
		select {
		case e := <-events:
			return e
		case <-time.After(10 * time.Second):
			t.Fatal("no event")
			return nil
		}
	}
	if _, ok := next().(connector.Connected); !ok || c.(connector.Worker).Workspace() != "Acme" {
		t.Fatal("not connected")
	}
	return next
}

func TestEvents(t *testing.T) {
	t.Parallel()
	s := start(t)
	next := listen(t, s.connect(t))
	message := func() connector.MessageReceived {
		m, ok := next().(connector.MessageReceived)
		if !ok {
			t.Fatal("not a message")
		}
		return m
	}
	s.say("ALICE", "D-ALICE", "hi &lt;you&gt; <@ME> :tada: <https://example.com|the page>", nil)
	m := message()
	if m.Body != "hi <you> @Alice 🎉 the page (https://example.com)" || !m.Mentioned || m.Sender.Email != "alice@example.com" || m.Conversation.Peer.Name != "Alice" {
		t.Errorf("message = %+v", m)
	}
	s.say("ALICE", "C1", "<!channel> look", nil)
	if m := message(); !m.Mentioned || m.Body != "@channel look" || len(m.Mentions) != 1 {
		t.Errorf("a message for all = %+v", m)
	}
	// These are not messages of a person.
	s.say("ALICE", "D-ALICE", "joined", object{"subtype": "channel_join"})
	s.say("ROBOT", "D-ALICE", "beep", object{"bot_id": "B1"})
	root := s.say("ALICE", "C1", "in the channel", nil)
	if m := message(); m.Conversation.Title != "#general" || len(m.Conversation.Members) != 2 || m.Conversation.Members[1].Name != "GHOST" {
		t.Errorf("channel = %+v", m)
	}
	s.say("ALICE", "C1", "for all", object{"thread_ts": root, "subtype": "thread_broadcast"})
	if m := message(); m.ReplyTo != root || !m.InChat {
		t.Errorf("reply = %+v", m)
	}
	s.say("ALICE", "G1", "", object{"files": []object{{"id": "F1"}}})
	if m := message(); m.Body != "[This message is only in Slack]" || m.Conversation.Title != "" {
		t.Errorf("empty message = %+v", m)
	}
	emit := func(e object) { s.mu.Lock(); s.emit(e); s.mu.Unlock() }
	emit(object{"type": "message", "subtype": "message_changed", "channel": "C1", "message": object{"ts": root, "text": "preview"}})
	emit(object{"type": "message", "subtype": "message_changed", "channel": "C1", "message": object{"ts": root, "text": "better", "edited": object{"ts": "2.0"}}})
	if e, ok := next().(connector.MessageEdited); !ok || e.Body != "better" || e.ExternalID != root {
		t.Errorf("edit = %+v", e)
	}
	emit(object{"type": "reaction_added", "user": "ALICE", "reaction": "+1::skin-tone-2", "item": object{"type": "message", "channel": "C1", "ts": root}})
	if e, ok := next().(connector.ReactionChanged); !ok || e.Emoji != "👍" || e.From.Name != "Alice" {
		t.Errorf("reaction = %+v", e)
	}
	emit(object{"type": "reaction_removed", "user": "ALICE", "reaction": "acme", "item": object{"type": "file"}})
	emit(object{"type": "message", "subtype": "message_deleted", "channel": "C1", "deleted_ts": root})
	if e, ok := next().(connector.MessageDeleted); !ok || e.ExternalID != root {
		t.Errorf("deletion = %+v", e)
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.busy = true
	s.history = []object{
		{"type": "message", "user": "ALICE", "text": "newest", "ts": "200.000001"},
		{"type": "message", "user": "ALICE", "text": "question", "ts": "0.500000", "thread_ts": "0.500000", "reply_count": 1},
	}
	next := listen(t, s.connect(t))
	var got []string
	for range 3 {
		m, _ := next().(connector.MessageReceived)
		got = append(got, fmt.Sprint(m.Body, " ", m.Seen, " ", m.ReplyTo, " ", m.Sender == nil))
	}
	want := "question true  false|answer false 0.500000 true|newest false  false"
	if strings.Join(got, "|") != want {
		t.Errorf("history = %q", got)
	}
}

// Slack names only some of the people of a reaction.
func TestReactionsInTheHistory(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.history = []object{{"type": "message", "user": "ALICE", "text": "hi", "ts": "200.000001", "reactions": []object{
		{"name": "+1", "count": 5, "users": []string{"ALICE", "ME"}}, {"name": "tada", "count": 1, "users": []string{"BOB"}},
	}}}
	next := listen(t, s.connect(t))
	next() // The message.
	var got []string
	for range 3 {
		e, _ := next().(connector.ReactionChanged)
		who := "me"
		if e.From != nil {
			who = e.From.Address
		}
		got = append(got, who+" "+e.Emoji)
	}
	if want := "ALICE 👍|me 👍|BOB 🎉"; strings.Join(got, "|") != want {
		t.Errorf("reactions = %q, want %q", got, want)
	}
	if e, _ := next().(connector.ReactionsCounted); e.ExternalID != "200.000001" || e.Counts["👍"] != 5 || e.Counts["🎉"] != 1 {
		t.Errorf("counts = %+v", e)
	}
}

// Slack does not sort the chats by their last message. A chat on a later page,
// or after many other chats, also gets the messages that came while Tutti was off.
func TestHistoryOfAllTheChats(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.many = 60
	s.history = []object{{"type": "message", "user": "ALICE", "text": "missed", "ts": "200.000001"}}
	next := listen(t, s.connect(t))
	if m, _ := next().(connector.MessageReceived); m.Body != "missed" || m.Conversation.ID != "D-ALICE" {
		t.Errorf("message = %+v", m)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	names := strings.Join(s.names, " ")
	// One request for each page, and one for each chat.
	if pages, chats := strings.Count(names, "users.conversations"), strings.Count(names, "conversations.history"); pages != 2 || chats < 61 {
		t.Errorf("%d pages and %d chats, want 2 and 61 or 62", pages, chats)
	}
}

// The first message of a channel reads its people. The requests go together,
// because no other event passes during this time. The order stays.
func TestPeopleOfAChannelTogether(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.slow = 50 * time.Millisecond
	next := listen(t, s.connect(t))
	s.say("U3", "C2", "hi", nil)
	m, _ := next().(connector.MessageReceived)
	var got []string
	for _, p := range m.Conversation.Members {
		got = append(got, p.Address)
	}
	if want := "U1 U2 U3 U4 U5 U6"; strings.Join(got, " ") != want {
		t.Errorf("members = %v, want %s", got, want)
	}
	if !m.Conversation.Partial {
		t.Error("the channel has more people, and the conversation does not tell it")
	}
	if most := s.most.Load(); most < 2 || most > together {
		t.Errorf("%d requests at the same time, want 2 to %d", most, together)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := strings.Count(strings.Join(s.names, " "), "users.info"); n != 6 {
		t.Errorf("%d requests for a person, want 6", n)
	}
}

// A connection can die without an error. Each request has an end, so that Run
// tells the hub, and the hub connects again.
func TestNoAnswer(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"auth.test", "conversations.history"} {
		s := start(t)
		s.silent = name
		d := s.driver()
		d.wait = 100 * time.Millisecond
		c, err := d.Open(json.RawMessage(`{"User": "xoxp-1", "App": "xapp-1"}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		err = c.Run(ctx, func(context.Context, connector.Event) error { return nil })
		if err == nil || ctx.Err() != nil {
			t.Errorf("%s without an answer: Run = %v, want an error before the end of the test", name, err)
		}
		stop()
	}
}

func TestSendProblems(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := s.connect(t)
	editor := c.(connector.Editor)
	ctx := t.Context()
	if g, err := c.CreateGroup(ctx, "Trip", []string{"ALICE", "BOB"}); g != "G1" || err != nil {
		t.Errorf("group = %q, %v", g, err)
	}
	if err := c.React(ctx, connector.Reaction{ConversationID: "C1", ExternalID: "1.0", Emoji: "👀"}); err != nil {
		t.Errorf("the same reaction = %v", err)
	}
	if err := c.React(ctx, connector.Reaction{ConversationID: "C1", ExternalID: "1.0", Emoji: "👍", Remove: true}); err != nil {
		t.Error(err)
	}
	if err := editor.Delete(ctx, "C1", "gone"); err != nil {
		t.Errorf("a message that is not there = %v", err)
	}
	if err := editor.Edit(ctx, connector.Edit{ConversationID: "C1", ExternalID: "gone", Body: "x"}); err == nil {
		t.Error("a message that is not there has a new text")
	}
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "C1", Files: make([]connector.File, 2)}); err == nil {
		t.Error("two files left")
	}
	// The token of the person never goes to a different server.
	for _, bad := range []string{"https://example.com/x", "http://files.slack.com/x", "https://evilslack.com/x", ":"} {
		if _, err := c.Download(ctx, bad); err == nil {
			t.Errorf("download from %s", bad)
		}
	}
	real, _ := Driver{}.Open(json.RawMessage(`{}`), nil)
	if _, err := real.Download(ctx, "http://files.slack.com/x"); err == nil {
		t.Error("a download without encryption")
	}
	s.mu.Lock()
	s.refuse = "token_revoked"
	s.mu.Unlock()
	if err := c.Run(ctx, nil); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("error = %v", err)
	}
	for _, f := range []connector.File{{}, {Name: "a", Data: []byte("a")}} {
		m := connector.Outgoing{ConversationID: "C1", Body: "x"}
		if f.Name != "" {
			m.Files = []connector.File{f}
		}
		if _, err := c.Send(ctx, m); !errors.Is(err, connector.ErrLogin) {
			t.Errorf("error = %v", err)
		}
	}
	if _, err := c.OpenDirect(ctx, "ALICE"); err == nil {
		t.Error("no error")
	}
	if err := editor.Delete(ctx, "C1", "1.0"); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("error = %v", err)
	}
}

func TestLogin(t *testing.T) {
	t.Parallel()
	s := start(t)
	d := s.driver()
	ctx := t.Context()
	if d.Network() != "slack" || len(d.Form().Fields) != 2 {
		t.Error("form")
	}
	if _, err := d.Start(ctx, map[string]string{"user": "xoxb-1", "app": "xapp-1"}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a robot token = %v", err)
	}
	good := map[string]string{"user": "xoxp-1", "app": "xapp-1"}
	p, err := d.Start(ctx, good)
	if err != nil {
		t.Fatal(err)
	}
	if step, err := p.Next(ctx, connector.Step{}); err != nil || step.Address != "tom in Acme" || step.Kind != connector.StepDone {
		t.Errorf("step = %+v, %v", step, err)
	}
	for code, login := range map[string]bool{"invalid_auth": true, "strange": false} {
		s.refuse = code
		if _, err := d.Start(ctx, good); err == nil || errors.Is(err, connector.ErrLogin) != login {
			t.Errorf("%s = %v", code, err)
		}
	}
	if _, err := d.Open(json.RawMessage("["), nil); err == nil {
		t.Error("a wrong login opens")
	}
}

func TestText(t *testing.T) {
	t.Parallel()
	name := func(id string) string { return "N" + id }
	for in, want := range map[string]string{
		"<#C1|general> <!here> <!subteam^S1|@devs> <!subteam^S2> :nothing_x:": "#general @here @devs @group :nothing_x:",
		"<mailto:a@b.c|a@b.c> <https://x.y>":                                  "a@b.c https://x.y",
		"a &amp; b":                                                           "a & b",
	} {
		if got, _ := readText(in, name); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	if got := writeText("a < b & c", nil); got != "a &lt; b &amp; c" {
		t.Errorf("text = %q", got)
	}
	text, mentions := readText(":tada: <@U1|bob> &amp; <!channel|@channel> <!here>", name)
	if text != "🎉 @NU1 & @channel @here" || len(mentions) != 3 || mentions[0].Address != "U1" || !mentions[1].Everyone || !mentions[2].Everyone {
		t.Fatalf("%q %+v", text, mentions)
	}
	if got := core.TextAt(text, mentions[1].Part); got != "@channel" {
		t.Errorf("mention = %q", got)
	}
	if got := writeText(text, mentions[:2]); got != "🎉 <@U1> &amp; <!channel> @here" {
		t.Errorf("text = %q", got)
	}
	text, mentions = readText("<!subteam^S1|@devs> look", name)
	if len(mentions) != 1 || mentions[0].Group != "S1" || writeText(text, mentions) != "<!subteam^S1> look" {
		t.Errorf("group = %q %+v", text, mentions)
	}
	for e, want := range map[string]string{"👍": "+1", "🚀": "rocket", ":acme:": "acme"} {
		if got := nameOf(e); got != want {
			t.Errorf("%s = %q", e, got)
		}
	}
	if emojiOf("acme") != ":acme:" || !timeOf("12.000005").Equal(time.Unix(12, 5000)) || time.Since(timeOf("x")) > time.Minute {
		t.Error("emoji or time")
	}
}

// Slack can stop to work at each request. The connector must tell it, so that
// the hub shows it and connects again.
func TestSlackStops(t *testing.T) {
	t.Parallel()
	limit := 1
	for complete := false; !complete; limit++ {
		if limit > 40 {
			t.Fatal("the history never arrives")
		}
		s := start(t)
		s.limit = limit
		s.history = []object{
			{"type": "message", "user": "ALICE", "text": "newest <@CAROL>", "ts": "200.000001"},
			{"type": "message", "user": "ALICE", "text": "question", "ts": "0.500000", "thread_ts": "0.500000", "reply_count": 1},
		}
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		n := 0
		err := s.connect(t).Run(ctx, func(_ context.Context, e connector.Event) error {
			if _, ok := e.(connector.MessageReceived); ok {
				if n++; n == 3 {
					complete = true
					stop()
				}
			}
			return nil
		})
		if !complete && (err == nil || ctx.Err() != nil) {
			t.Errorf("%d requests = %v", limit, err)
		}
		stop()
	}
	if limit < 8 {
		t.Errorf("only %d requests", limit)
	}
}

func TestProblemInAnEvent(t *testing.T) {
	t.Parallel()
	item := object{"type": "message", "channel": "C1", "ts": "1.0"}
	for name, x := range map[string]struct {
		event object
		limit bool // Slack stops to work before the event.
	}{
		"message":          {object{"type": "message", "user": "ALICE", "channel": "C1", "text": "hi", "ts": "300.1"}, true},
		"unknown channel":  {object{"type": "message", "user": "ALICE", "channel": "C404", "text": "hi", "ts": "300.1"}, false},
		"edit":             {object{"type": "message", "subtype": "message_changed", "channel": "C1", "message": object{"ts": "1.0", "text": "<@CAROL>", "edited": object{"ts": "2.0"}}}, true},
		"reaction":         {object{"type": "reaction_added", "user": "ALICE", "reaction": "+1", "item": item}, true},
		"the hub is full":  {object{"type": "message", "subtype": "message_deleted", "channel": "C1", "deleted_ts": "1.0"}, false},
		"other connection": {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t)
			full := errors.New("the hub is full")
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			ended := make(chan error, 1)
			go func() {
				ended <- s.connect(t).Run(ctx, func(_ context.Context, e connector.Event) error {
					if _, ok := e.(connector.Connected); ok {
						return nil
					}
					stop()
					return full
				})
			}()
			ready := func() bool {
				s.mu.Lock()
				defer s.mu.Unlock()
				return strings.Count(strings.Join(s.names, " "), "conversations.history") == 2 && s.socket != nil
			}
			for !ready() {
				time.Sleep(5 * time.Millisecond)
			}
			s.mu.Lock()
			if x.limit {
				s.limit = len(s.names)
			}
			if x.event == nil {
				// Slack closes each connection after some hours.
				_ = s.socket.Close()
				s.socket = nil
				x.event = object{"type": "message", "subtype": "message_deleted", "channel": "C1", "deleted_ts": "1.0"}
			}
			s.emit(object{"type": "channel_rename", "channel": object{"id": "C1"}})
			s.emit(x.event)
			s.mu.Unlock()
			if err := <-ended; err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("the end = %v", err)
			}
		})
	}
}

func TestUnknownResult(t *testing.T) {
	t.Parallel()
	s := start(t)
	s.secret = true
	c := s.connect(t)
	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "C1", Files: []connector.File{{Name: "a", Data: []byte("a")}}}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a file at an unknown place = %v", err)
	}
	s.mu.Lock()
	s.busy, s.wait = true, "60"
	s.mu.Unlock()
	short, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if err := c.Run(short, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a long wait = %v", err)
	}
	if !errors.Is(c.AnswerCall(ctx, ""), connector.ErrUnsupported) || !errors.Is(c.EndCall(ctx, ""), connector.ErrUnsupported) {
		t.Error("Slack has calls")
	}
	s.mu.Lock()
	s.busy, s.names, s.limit = false, nil, 1
	s.mu.Unlock()
	if _, err := s.driver().Start(t.Context(), map[string]string{"user": "xoxp-1", "app": "xapp-1"}); err == nil {
		t.Error("a login without the second token works")
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := s.connect(t).(*Connector)
	s.history = []object{
		{"type": "message", "user": "ALICE", "text": "newer", "ts": "200.000001"},
		{"type": "message", "user": "ALICE", "text": "question", "ts": "100.500000", "thread_ts": "100.500000", "reply_count": 1},
	}
	s.more = true
	page, err := c.Older(t.Context(), "D-ALICE", connector.Place{ID: "300.000001", At: time.Unix(300, 1000)})
	if err != nil || len(page.Events) != 3 || page.Next == nil || page.Next.ID != "100.500000" || !page.Next.At.Equal(time.Unix(100, 5e8)) {
		t.Errorf("page = %+v, %v", page, err)
	}
	if s.latest != "300.000001" {
		t.Errorf("latest = %q", s.latest)
	}
	s.more = false
	if page, err := c.Older(t.Context(), "D-ALICE", connector.Place{At: time.Now()}); err != nil || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	if _, err := c.Older(t.Context(), "gone", connector.Place{At: time.Now()}); err == nil {
		t.Error("an unknown channel is not an error")
	}
}

func TestChangeGroup(t *testing.T) {
	t.Parallel()
	s := start(t)
	c := s.connect(t).(*Connector)
	for _, g := range []connector.GroupChange{{Rename: "#trip"}, {Add: "BOB"}, {Remove: "BOB"}, {Leave: true}} {
		g.ConversationID = "C1"
		if _, err := c.conversation(t.Context(), "C1"); err != nil {
			t.Fatal(err)
		}
		if err := c.ChangeGroup(t.Context(), g); err != nil {
			t.Error(err)
		}
		if _, ok := c.chats["C1"]; ok {
			t.Error("the connector keeps the old members")
		}
	}
	want := "conversations.rename C1 trip|conversations.invite C1  BOB|conversations.kick C1   BOB|conversations.leave C1"
	if got := strings.Join(s.changes, "|"); got != want {
		t.Errorf("changes = %q", got)
	}
	if err := c.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: "G2", Rename: "x"}); err == nil || !strings.Contains(err.Error(), "only for a channel") {
		t.Errorf("a group message = %v", err)
	}
	s.mu.Lock()
	s.refuse = "missing_scope"
	s.mu.Unlock()
	if err := c.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: "C1", Rename: "x"}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a missing right = %v", err)
	}
}

func TestPresence(t *testing.T) {
	s := start(t)
	c := s.connect(t).(connector.Watcher)
	for person, online := range map[string]bool{"ALICE": true, "BOB": false} {
		if p, err := c.Presence(t.Context(), person); err != nil || p != (connector.Presence{Known: true, Online: online}) {
			t.Errorf("%s = %+v, %v", person, p, err)
		}
	}
	s.refuse = "internal_error"
	if _, err := c.Presence(t.Context(), "ALICE"); err == nil {
		t.Error("a problem of Slack gives no error")
	}
}
