package main

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	me      = "1"
	alice   = "20"
	bob     = "21"
	direct  = "300" // With Alice.
	group   = "301" // With Alice and Bob.
	climb   = "400" // A server.
	general = "401" // Its channel with all the messages.
	rules   = "402" // Its channel with the mentions only.
	program = `{"os":"Mac OS X","browser":"Firefox"}`
)

type fields = map[string]any

// answer is the next answer to a request.
type answer struct {
	status int // -1 closes the connection.
	body   string
}

// server is a Discord for one account. It tells each change on its live
// connection, as the real one.
type server struct {
	*httptest.Server

	mu       sync.Mutex
	ready    fields
	messages map[string][]fields // Of each chat, the oldest first.
	answers  map[string][]answer // The next answers, by the method and the path.
	calls    []string            // The requests, with their content.
	files    map[string][]byte
	first    []fields // The first packets of the connections.
	hello    string
	clock    int64
	upload   string // The site that takes a file.

	packets chan any // A packet, or a websocket.StatusCode that closes the connection.
}

func person(id, username, name string) fields {
	return fields{"id": id, "username": username, "global_name": name, "avatar": "face" + id}
}

func start(t *testing.T) *server {
	t.Helper()
	s := &server{
		messages: map[string][]fields{}, answers: map[string][]answer{}, packets: make(chan any, 100), hello: `{"op":10,"d":{"heartbeat_interval":20}}`,
		files: map[string][]byte{"/avatars/20/face20.png": []byte("face"), "/icons/400/peak.png": []byte("peak"), "/channel-icons/301/trip.png": []byte("trip")},
		clock: time.Now().Add(-time.Hour).UnixMilli(), upload: "https://uploads.example.com",
		ready: fields{
			"session_id": "session", "resume_gateway_url": "wss://gateway-us.discord.gg",
			"user": person(me, "ada", "Ada"), "users": []fields{person(alice, "alice.m", "Alice Martin"), person(bob, "bob", "")},
			"private_channels": []fields{
				{"id": direct, "type": 1, "recipient_ids": []string{alice}},
				{"id": group, "type": 3, "name": "Trip", "icon": "trip", "recipient_ids": []string{alice, bob}},
			},
			"guilds": []fields{{
				"id": climb, "properties": fields{"name": "Climbers", "icon": "peak", "default_message_notifications": 1}, "member_count": 12,
				"roles":    []fields{{"id": "500", "name": "guides"}},
				"channels": []fields{{"id": general, "type": 0, "name": "general"}, {"id": rules, "type": 0, "name": "rules"}},
				"threads":  []fields{{"id": "403", "type": 11, "name": "Ropes", "parent_id": general}},
			}},
			"merged_members": [][]fields{{{"user_id": me, "roles": []string{"500"}}}},
			"user_guild_settings": fields{"entries": []fields{{
				"guild_id": climb, "message_notifications": 3, "channel_overrides": []fields{{"channel_id": general, "message_notifications": 0}},
			}}},
			"read_state": fields{"entries": []fields{}},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("gateway.discord.gg/", s.gateway)
	mux.HandleFunc("gateway-us.discord.gg/", s.gateway)
	mux.HandleFunc("discord.com/", s.api)
	mux.HandleFunc("PUT uploads.example.com/", func(_ http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.files[r.URL.Path] = data
	})
	mux.HandleFunc("GET cdn.discordapp.com/", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		data, ok := s.files[r.URL.Path]
		if !ok || r.URL.Query().Get("ex") == "1" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	})
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ours := r.Header.Get("Authorization") != ""; ours != (r.Host == host) {
			http.Error(w, "the token is at the wrong place", http.StatusTeapot)
			return
		}
		if s.next(w, r) {
			mux.ServeHTTP(w, r)
		}
	}))
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

// next gives the answer that a test asked for. ok is true without one.
func (s *server) next(w http.ResponseWriter, r *http.Request) (ok bool) {
	what := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v9")
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.answers[what]
	if len(all) == 0 {
		return true
	}
	s.answers[what] = all[1:]
	if all[0].status < 0 {
		panic(http.ErrAbortHandler)
	}
	w.WriteHeader(all[0].status)
	_, _ = io.WriteString(w, all[0].body)
	return false
}

// refuse gives an answer one time.
func (s *server) refuse(what string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[what] = append(s.answers[what], answer{status, body})
}

// web sends each request to the server, for each name.
func (s *server) web() http.RoundTripper {
	to := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: to, ServerName: "example.com"},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
		},
	}
}

func (s *server) gateway(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	ctx := r.Context()
	s.mu.Lock()
	hello := s.hello
	s.mu.Unlock()
	_ = conn.Write(ctx, websocket.MessageText, []byte(hello))
	var first fields
	if wsjson.Read(ctx, conn, &first) != nil {
		return
	}
	s.mu.Lock()
	s.first = append(s.first, first)
	begin := packetOf(1, "READY", s.ready)
	if first["op"] == float64(opResume) {
		begin = packetOf(50, "RESUMED", fields{})
	}
	s.mu.Unlock()
	_ = wsjson.Write(ctx, conn, begin)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for {
			var beat fields
			if wsjson.Read(ctx, conn, &beat) != nil {
				return
			}
			s.note(fmt.Sprintf("beat %v", beat["d"]))
			_ = wsjson.Write(ctx, conn, fields{"op": 11})
		}
	}()
	for {
		select {
		case <-ended:
			return
		case p := <-s.packets:
			if code, ok := p.(websocket.StatusCode); ok {
				_ = conn.Close(code, "")
				return
			}
			_ = wsjson.Write(ctx, conn, p)
			if p, ok := p.(fields); ok && p["op"] == opReconnect {
				<-ended // The next packets are for the next connection.
				return
			}
		}
	}
}

func packetOf(sequence int, kind string, data any) fields {
	return fields{"op": opEvent, "s": sequence, "t": kind, "d": data}
}

// tell sends an event.
func (s *server) tell(kind string, data any) { s.packets <- packetOf(2, kind, data) }

func (s *server) note(call string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
}

// called returns the requests that start with a text.
func (s *server) called(what string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.calls), func(call string) bool { return !strings.HasPrefix(call, what) })
}

// starts returns the first packets of the connections.
func (s *server) starts() []fields {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.first)
}

// write makes a message, and keeps it.
func (s *server) write(chat, author, body string, more fields) fields {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock += 1000
	m := fields{"id": idAt(time.UnixMilli(s.clock)), "channel_id": chat, "type": 0, "author": person(author, map[string]string{me: "ada", alice: "alice.m", bob: "bob"}[author], map[string]string{me: "Ada", alice: "Alice Martin"}[author]), "content": body}
	for k, v := range more {
		m[k] = v
	}
	s.messages[chat] = append(s.messages[chat], m)
	return m
}

func (s *server) api(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/api/v9")
	s.note(strings.TrimSpace(r.Method + " " + path + " " + string(body)))
	var in fields
	_ = json.Unmarshal(body, &in)
	parts := strings.Split(strings.Trim(path, "/"), "/")
	out := s.reply(r, path, parts, in)
	if out == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (s *server) reply(r *http.Request, path string, parts []string, in fields) any {
	switch {
	case path == "/gateway":
		return fields{"url": "wss://gateway.discord.gg"}
	case path == "/users/@me":
		return person(me, "ada", "Ada")
	case path == "/users/@me/channels":
		people, _ := in["recipients"].([]any)
		if len(people) == 1 {
			return fields{"id": "310", "type": 1, "recipients": []fields{person(people[0].(string), "carol", "Carol")}}
		}
		return fields{"id": "311", "type": 3, "recipients": []fields{}}
	case parts[0] == "users" && r.Method == http.MethodGet:
		return person(parts[1], "dan", "Dan")
	case path == "/attachments/refresh-urls":
		return fields{"refreshed_urls": []fields{{"refreshed": strings.Replace(in["attachment_urls"].([]any)[0].(string), "ex=1", "ex=ffffffff", 1)}}}
	case strings.HasSuffix(path, "/attachments"):
		var out []fields
		for i := range in["files"].([]any) {
			name := fmt.Sprintf("/upload/%d", i)
			out = append(out, fields{"upload_url": s.upload + name, "upload_filename": name})
		}
		return fields{"attachments": out}
	case path == "/channels/320" && r.Method == http.MethodGet:
		return fields{"id": "320", "type": 1, "recipients": []fields{person("22", "carol", "Carol")}}
	case parts[0] == "channels" && len(parts) == 2 && r.Method == http.MethodGet:
		return fields{"id": parts[1], "type": 11, "name": "New thread", "guild_id": climb, "parent_id": general}
	case parts[0] == "channels" && len(parts) == 3 && parts[2] == "messages" && r.Method == http.MethodGet:
		return s.list(parts[1], r.FormValue("before"))
	case parts[0] == "channels" && len(parts) == 3 && parts[2] == "messages":
		return s.post(parts[1], in)
	case parts[0] == "channels" && len(parts) >= 4 && parts[2] == "messages":
		s.change(r.Method, parts, in)
	}
	return nil
}

// list returns the messages from before an ID, the newest first.
func (s *server) list(chat, before string) []fields {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []fields{}
	for _, m := range slices.Backward(s.messages[chat]) {
		if before == "" || orderOf(m["id"].(string)) < orderOf(before) {
			out = append(out, m)
		}
	}
	return out[:min(len(out), page)]
}

func (s *server) post(chat string, in fields) fields {
	more := fields{"nonce": in["nonce"], "message_reference": in["message_reference"]}
	body, _ := in["content"].(string)
	if who, ok := in["allowed_mentions"].(fields); !ok || slices.Contains(who["parse"].([]any), any("everyone")) {
		more["mention_everyone"] = strings.Contains(body, "@everyone")
	}
	all, _ := in["attachments"].([]any)
	var files []fields
	for _, x := range all {
		x := x.(map[string]any)
		files = append(files, fields{"filename": x["filename"], "content_type": "text/plain", "size": 4, "url": "https://cdn.discordapp.com" + x["uploaded_filename"].(string)})
	}
	more["attachments"] = files
	m := s.write(chat, me, body, more)
	s.tell("MESSAGE_CREATE", m)
	return m
}

// change does what a request asks for a message.
func (s *server) change(method string, parts []string, in fields) {
	chat, id := parts[1], parts[3]
	switch {
	case len(parts) == 7:
		kind := map[string]string{http.MethodPut: "ADD", http.MethodDelete: "REMOVE"}[method]
		s.tell("MESSAGE_REACTION_"+kind, fields{"channel_id": chat, "message_id": id, "user_id": me, "emoji": fields{"id": nil, "name": parts[5]}})
	case method == http.MethodPatch:
		s.tell("MESSAGE_UPDATE", fields{"id": id, "channel_id": chat, "content": in["content"], "edited_timestamp": time.Now().Format(time.RFC3339)})
	case method == http.MethodDelete:
		s.tell("MESSAGE_DELETE", fields{"id": id, "channel_id": chat})
	}
}

func browser() session {
	return session{Token: "token", Browser: "Firefox", Program: base64.StdEncoding.EncodeToString([]byte(program))}
}

func (s *server) connector() *discord {
	d := newConnector(me, newClient(browser(), s.web()), func(session) error { return nil })
	d.pause = time.Millisecond
	return d
}

// run runs a connector, and gives what the hub gets.
func (s *server) run(t *testing.T, d *discord) (<-chan connector.Event, <-chan error) {
	t.Helper()
	out, end := make(chan connector.Event, 100), make(chan error, 1)
	ctx, stop := context.WithCancel(t.Context())
	go func() {
		end <- d.Run(ctx, func(_ context.Context, e connector.Event) error {
			out <- e
			return nil
		})
	}()
	t.Cleanup(stop)
	if _, ok := next(t, out).(connector.Connected); !ok {
		t.Fatal("the first event is not Connected")
	}
	return out, end
}

func next[T any](t *testing.T, from <-chan T) T {
	t.Helper()
	select {
	case x := <-from:
		return x
	case <-time.After(5 * time.Second):
		t.Fatal("nothing arrives")
		panic("unreachable")
	}
}

// nextOf returns the next event, which has this type.
func nextOf[T connector.Event](t *testing.T, from <-chan connector.Event) T {
	t.Helper()
	e := next(t, from)
	out, ok := e.(T)
	if !ok {
		t.Fatalf("the event is %T: %+v", e, e)
	}
	return out
}

func lastID(c fields, id any) { c["last_message_id"] = id }
