// Package zuliptest is a small Zulip server in memory, for tests and for a try
// without a real account.
package zuliptest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Object is a JSON object.
type Object = map[string]any

// The people of the server, and its stream.
const (
	Me      = 10
	Alice   = 11
	Bob     = 12
	General = 5
)

// Server has one account that a client uses.
type Server struct {
	URL        string
	email, key string
	http       *http.Server

	mu       sync.Mutex
	changed  chan struct{}
	users    []Object
	messages []Object
	files    map[string]string
	n        int64
	queue    int
	events   []Object
	calls    []string
	read     string
	fail     map[string]Object
	// Realm holds more fields of the answer to a registration.
	Realm Object
	// Status is what Alice does now: "active" or "idle".
	Status string
	// Large gives each stream more than 100 people.
	Large bool
	// Reply makes Alice answer each direct message.
	Reply bool
}

// Start starts a server on a free port of this computer.
func Start(email, key string) (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It returns at once.
	if err != nil {
		return nil, err
	}
	s := &Server{
		URL: "http://" + l.Addr().String(), email: email, key: key, changed: make(chan struct{}), n: 100,
		files: map[string]string{"/user_avatars/alice.png": "a picture"}, fail: map[string]Object{}, Realm: Object{},
		users: []Object{
			{"user_id": Me, "full_name": "Me Myself", "delivery_email": email},
			{"user_id": Alice, "full_name": "Alice Martin", "delivery_email": "alice@example.com", "avatar_url": "/user_avatars/alice.png"},
			{"user_id": Bob, "full_name": "Bob Stone", "delivery_email": nil, "avatar_url": "https://secure.gravatar.com/avatar/x"},
		},
	}
	s.http = &http.Server{Handler: http.HandlerFunc(s.serve), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.http.Serve(l) }()
	return s, nil
}

// Close stops the server.
func (s *Server) Close() { _ = s.http.Close() }

// Calls returns the requests, for example "POST messages", without the ones for
// events.
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

// Read returns the filter of the last messages that the client read.
func (s *Server) Read() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read
}

// Fail makes the next request to a path fail with this answer. The field
// "status" is the code of the answer, and "again" repeats it.
func (s *Server) Fail(call string, answer Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail[call] = answer
}

// Say adds a direct message to the account, with more people in a group.
func (s *Server) Say(from int, text string, more ...int) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.add(from, append([]int{from, Me}, more...), 0, "", text, "")
}

// SayIn adds a message to the stream "general". An empty topic is the chat
// outside of the topics.
func (s *Server) SayIn(from int, topic, text string, flags ...string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.add(from, nil, General, topic, text, "", flags...)
}

// Change changes the fields of a message, without an event.
func (s *Server) Change(id int64, fields Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.Copy(s.find(id), fields)
}

// Text returns the text of a message, or nothing.
func (s *Server) Text(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, _ := strconv.ParseInt(id, 10, 64)
	text, _ := s.find(n)["content"].(string)
	return text
}

// Topic returns the topic of a message.
func (s *Server) Topic(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, _ := strconv.ParseInt(id, 10, 64)
	text, _ := s.find(n)["subject"].(string)
	return text
}

// Topics returns the topic of each text.
func (s *Server) Topics() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for _, m := range s.messages {
		out[m["content"].(string)] = m["subject"].(string)
	}
	return out
}

// Emit sends an event to the client.
func (s *Server) Emit(e Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emit(e)
}

// Forget removes the queue of the client, as Zulip does after some minutes.
func (s *Server) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue++
	s.wake()
}

func (s *Server) wake() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Server) emit(e Object) {
	s.n++
	e["id"] = s.n
	s.events = append(s.events, e)
	s.wake()
}

func (s *Server) user(id int) Object {
	i := slices.IndexFunc(s.users, func(u Object) bool { return u["user_id"] == id })
	if i < 0 {
		return Object{"user_id": id, "full_name": "Stranger"}
	}
	return s.users[i]
}

func (s *Server) add(from int, people []int, stream int, topic, text, local string, flags ...string) int64 {
	s.n++
	m := Object{
		"id": s.n, "sender_id": from, "sender_full_name": s.user(from)["full_name"], "content": text, "subject": topic,
		"timestamp": time.Now().Unix(), "reactions": []Object{}, "type": "private",
	}
	if stream != 0 {
		m["type"], m["stream_id"], m["display_recipient"] = "stream", stream, "general"
	} else {
		slices.Sort(people)
		var list []Object
		for _, p := range slices.Compact(people) {
			list = append(list, Object{"id": p, "full_name": s.user(p)["full_name"]})
		}
		m["display_recipient"] = list
	}
	if from == Me {
		flags = append(flags, "read")
	}
	id := s.n
	s.messages = append(s.messages, m)
	e := Object{"type": "message", "message": maps.Clone(m), "flags": append([]string{}, flags...)}
	m["flags"] = append([]string{}, flags...)
	if local != "" {
		e["local_message_id"] = local
	}
	s.emit(e)
	return id
}

func (s *Server) find(id int64) Object {
	for _, m := range s.messages {
		if m["id"] == id {
			return m
		}
	}
	return nil
}

var badInName = regexp.MustCompile(`[^\w.-]`)

var errMissing = errors.New("Invalid message(s)") //nolint:staticcheck // Zulip writes it so.

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	path, ok := strings.CutPrefix(r.URL.Path, "/api/v1/")
	if !ok {
		s.mu.Lock()
		data, ok := s.files[r.URL.Path]
		s.mu.Unlock()
		if !ok || r.Header.Get("Authorization") != "" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, data)
		return
	}
	if email, key, _ := r.BasicAuth(); email != s.email || key != s.key {
		answer(w, http.StatusUnauthorized, Object{"result": "error", "code": "UNAUTHORIZED", "msg": "Invalid API key"})
		return
	}
	_ = r.ParseMultipartForm(50 << 20) //nolint:gosec // Only a test sends a form here.
	if r.Method == http.MethodDelete { // Go does not read the form of this method.
		body, _ := io.ReadAll(r.Body)
		r.Form, _ = url.ParseQuery(string(body))
	}
	if path == "events" {
		s.serveEvents(w, r)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	call := r.Method + " " + path
	s.calls = append(s.calls, call)
	if e, ok := s.fail[call]; ok {
		if e["again"] == nil {
			delete(s.fail, call)
		}
		answer(w, e["status"].(int), e)
		return
	}
	out, err := s.do(r, path)
	if err != nil {
		answer(w, http.StatusBadRequest, Object{"result": "error", "code": "BAD_REQUEST", "msg": err.Error()})
		return
	}
	if out == nil {
		out = Object{}
	}
	out["result"], out["msg"] = "success", ""
	answer(w, http.StatusOK, out)
}

func answer(w http.ResponseWriter, status int, o Object) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(o)
}

func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	last, _ := strconv.ParseInt(r.FormValue("last_event_id"), 10, 64)
	for {
		s.mu.Lock()
		if e, ok := s.fail["GET events"]; ok {
			delete(s.fail, "GET events")
			s.mu.Unlock()
			answer(w, e["status"].(int), e)
			return
		}
		if r.FormValue("queue_id") != fmt.Sprint(s.queue) {
			s.mu.Unlock()
			answer(w, http.StatusBadRequest, Object{"result": "error", "code": "BAD_EVENT_QUEUE_ID", "msg": "Bad event queue ID"})
			return
		}
		var page []Object
		for _, e := range s.events {
			if e["id"].(int64) > last {
				page = append(page, e)
			}
		}
		changed := s.changed
		s.mu.Unlock()
		if len(page) > 0 {
			answer(w, http.StatusOK, Object{"result": "success", "events": page})
			return
		}
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		}
	}
}

// do answers one request. The caller holds the lock.
func (s *Server) do(r *http.Request, path string) (Object, error) {
	parts := strings.Split(path, "/")
	switch {
	case path == "users/me":
		return maps.Clone(s.user(Me)), nil
	case path == "users":
		return Object{"members": s.users}, nil
	case parts[0] == "users" && parts[len(parts)-1] == "presence":
		if parts[1] != fmt.Sprint(Alice) {
			return nil, errors.New("No presence data for this user.") //nolint:staticcheck // Zulip writes it so.
		}
		return Object{"presence": Object{"aggregated": Object{"client": "website", "status": s.Status, "timestamp": 1000}}}, nil
	case path == "register":
		out := Object{"queue_id": fmt.Sprint(s.queue), "last_event_id": s.n, "max_message_length": 10000}
		maps.Copy(out, s.Realm)
		return out, nil
	case parts[0] == "streams":
		people := []int{Me, Alice, Bob}
		if s.Large {
			for id := range 100 {
				people = append(people, 1000+id)
			}
		}
		return Object{"subscribers": people}, nil
	case path == "typing":
		return nil, nil
	case path == "messages/flags/narrow":
		s.read = r.FormValue("narrow")
		return nil, nil
	case path == "user_uploads":
		file, header, err := r.FormFile("file")
		if err != nil {
			return nil, err
		}
		data, _ := io.ReadAll(file)
		s.n++
		at := fmt.Sprintf("/user_uploads/2/%d/%s", s.n, badInName.ReplaceAllString(header.Filename, ""))
		s.files["/user_uploads/temporary/"+strings.TrimPrefix(at, "/user_uploads/")] = string(data)
		return Object{"url": at}, nil
	case parts[0] == "user_uploads":
		return Object{"url": "/user_uploads/temporary/" + strings.TrimPrefix(path, "user_uploads/")}, nil
	case path == "messages" && r.Method == http.MethodGet:
		return s.list(r)
	case path == "messages":
		return s.post(r)
	}
	id, _ := strconv.ParseInt(parts[1], 10, 64)
	m := s.find(id)
	if m == nil {
		return nil, errMissing
	}
	if len(parts) == 3 {
		return nil, s.react(r, m)
	}
	switch r.Method {
	case http.MethodPatch:
		m["content"] = r.FormValue("content")
		s.emit(Object{"type": "update_message", "message_id": id, "message_ids": []int64{id}, "content": m["content"], "edit_timestamp": time.Now().Unix()})
	case http.MethodDelete:
		s.messages = slices.DeleteFunc(s.messages, func(x Object) bool { return x["id"] == id })
		s.emit(Object{"type": "delete_message", "message_ids": []int64{id}, "message_type": m["type"]})
	}
	return Object{"message": m}, nil
}

func (s *Server) react(r *http.Request, m Object) error {
	codes := map[string]string{"+1": "1f44d", "heart": "2764"}
	e := Object{
		"type": "reaction", "op": "add", "message_id": m["id"], "user_id": Me, "emoji_name": r.FormValue("emoji_name"),
		"emoji_code": codes[r.FormValue("emoji_name")], "reaction_type": "unicode_emoji",
	}
	if e["emoji_code"] == "" {
		return errors.New("Invalid emoji") //nolint:staticcheck // Zulip writes it so.
	}
	if r.Method == http.MethodDelete {
		e["op"] = "remove"
	}
	s.emit(e)
	return nil
}

func (s *Server) post(r *http.Request) (Object, error) {
	text, local := r.FormValue("content"), r.FormValue("local_id")
	if r.FormValue("type") == "stream" {
		topic := r.FormValue("topic")
		if topic == "(no topic)" {
			topic = ""
		}
		return Object{"id": s.add(Me, nil, General, topic, text, local)}, nil
	}
	var people []int
	if err := json.Unmarshal([]byte(r.FormValue("to")), &people); err != nil {
		return nil, err
	}
	id := s.add(Me, append(people, Me), 0, "", text, local)
	if s.Reply {
		s.add(Alice, []int{Me, Alice}, 0, "", "You said: "+text, "")
	}
	return Object{"id": id}, nil
}

func (s *Server) list(r *http.Request) (Object, error) {
	var where []struct {
		Operator string
		Operand  any
	}
	if err := json.Unmarshal([]byte(r.FormValue("narrow")), &where); err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(r.FormValue("num_before"))
	if err != nil {
		return nil, err
	}
	anchor, err := strconv.ParseInt(r.FormValue("anchor"), 10, 64)
	if err != nil {
		anchor = 1 << 60 // "newest"
	}
	var out, here []Object
	for _, m := range s.messages {
		good := true
		for _, f := range where {
			switch f.Operator {
			case "is", "pm-with":
				good = good && m["type"] == "private"
			case "stream":
				good = good && fmt.Sprint(m["stream_id"]) == fmt.Sprint(f.Operand)
			case "topic":
				good = good && m["subject"] == f.Operand
			}
		}
		switch id := m["id"].(int64); {
		case good && id == anchor:
			here = append(here, m)
		case good && id < anchor:
			out = append(out, m)
		}
	}
	start := max(0, len(out)-n)
	return Object{"messages": append(out[start:], here...), "found_oldest": start == 0}, nil
}
