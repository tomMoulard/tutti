// Package blueskytest is a small Bluesky server in memory, for tests and for a
// try without a real account. It has the server of an account (PDS) and the chat
// service behind it.
package blueskytest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rivo/uniseg"
)

// Object is a JSON object.
type Object = map[string]any

// The login of the account. The second password does not permit direct messages.
const (
	Handle     = "sam.bsky.social"
	Password   = "abcd-efgh-ijkl-mnop"
	NoMessages = "abcd-efgh-ijkl-0000"
)

// The people of the server.
const (
	Me    = "did:plc:sam"
	Alice = "did:plc:alice"
	Bob   = "did:plc:bob"
)

const (
	chatService = "did:web:api.bsky.chat#bsky_chat"
	defs        = "chat.bsky.convo.defs#"
	// PageSize is the number of the entries of one page. The real one is larger.
	PageSize = 3
)

type convo struct {
	id, name string
	group    bool
	members  []string
	messages []Object
	unread   int
}

// Server has one account that a client uses.
type Server struct {
	URL  string
	http *http.Server

	mu       sync.Mutex
	n        int
	handle   string
	people   map[string]Object
	convos   []*convo
	log      []Object
	calls    []string
	failures map[string]refusal
	// session is the number of the tokens that work, and access is false after
	// the end of the access token.
	session int
	access  bool
	// permitted tells that the password permits direct messages.
	permitted bool
	// Reply makes the other person answer each direct message.
	Reply bool
}

// refusal is an answer that is not a success. wait is a number of seconds.
type refusal struct {
	status     int
	code, text string
	wait       int
}

func (r refusal) Error() string { return r.code }

func bad(code, text string) error {
	return refusal{status: http.StatusBadRequest, code: code, text: text}
}

// Start starts a server on a free port of this computer.
func Start() (*Server, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It returns at once.
	if err != nil {
		return nil, err
	}
	s := &Server{
		URL: "http://" + l.Addr().String(), handle: Handle, failures: map[string]refusal{},
		people: map[string]Object{
			Me:    {"did": Me, "handle": Handle, "displayName": "Sam Rivera"},
			Alice: {"did": Alice, "handle": "alice.example.com", "displayName": "Alice Martin"},
			Bob:   {"did": Bob, "handle": "bob.bsky.social"},
		},
	}
	s.people[Alice]["avatar"] = s.URL + "/alice.png"
	s.http = &http.Server{Handler: http.HandlerFunc(s.serve), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.http.Serve(l) }()
	return s, nil
}

// Close stops the server.
func (s *Server) Close() { _ = s.http.Close() }

// Calls returns the methods that the client called, without the log.
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

// Fail makes the next call of a method fail. wait is a number of seconds.
func (s *Server) Fail(method string, status int, code, text string, wait int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures[method] = refusal{status, code, text, wait}
}

// Expire ends the access token, as the server does after some hours.
func (s *Server) Expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = false
}

// End ends the session, as the user does when they remove the app password.
func (s *Server) End() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.session, s.access = s.session+1, false
}

// ChangeHandle gives the account a different handle.
func (s *Server) ChangeHandle(handle string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handle = handle
}

// Direct returns the conversation with a person.
func (s *Server) Direct(did string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.direct(did).id
}

// Group makes a group with the account.
func (s *Server) Group(name string, members ...string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.newConvo(name, true, append([]string{Me}, members...)).id
}

// Say adds a message to a conversation. more holds more fields of the message.
func (s *Server) Say(id, from, text string, more Object) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.find(id)
	m := s.add(c, from, text, more)
	return m["id"].(string)
}

// React adds a reaction to a message, or removes it.
func (s *Server) React(id, message, from, value string, remove bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.react(s.find(id), message, from, value, remove)
}

// Emit adds an entry to the log of the account.
func (s *Server) Emit(kind, id string, fields Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emit(kind, id, fields)
}

// Messages returns the messages of a conversation, the oldest first.
func (s *Server) Messages(id string) []Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.find(id).messages)
}

// Rename changes the name of a group, as its owner does in the app.
func (s *Server) Rename(id, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.find(id)
	c.name = name
	m := s.newMessage("systemMessageView", Object{"data": Object{"$type": defs + "systemMessageDataEditGroup", "newName": name}})
	c.messages = append(c.messages, m)
	s.emit("logEditGroup", id, Object{"message": m})
}

// ReadAll reads a conversation until its last message, as the user does in the
// app.
func (s *Server) ReadAll(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.find(id)
	c.unread = 0
	s.emit("logReadConvo", id, Object{"message": c.messages[len(c.messages)-1]})
}

// next returns a number that sorts as a text.
func (s *Server) next() string {
	s.n++
	return fmt.Sprintf("3k%08d", s.n)
}

func (s *Server) find(id string) *convo {
	i := slices.IndexFunc(s.convos, func(c *convo) bool { return c.id == id && slices.Contains(c.members, Me) })
	if i < 0 {
		return nil
	}
	return s.convos[i]
}

func (s *Server) newConvo(name string, group bool, members []string) *convo {
	c := &convo{id: s.next(), name: name, group: group, members: members}
	s.convos = append(s.convos, c)
	s.emit("logBeginConvo", c.id, nil)
	return c
}

func (s *Server) direct(did string) *convo {
	for _, c := range s.convos {
		if !c.group && slices.Contains(c.members, did) {
			return c
		}
	}
	return s.newConvo("", false, []string{Me, did})
}

func (s *Server) emit(kind, id string, fields Object) {
	e := Object{"$type": defs + kind, "rev": s.next(), "convoId": id}
	maps.Copy(e, fields)
	s.log = append(s.log, e)
}

func (s *Server) newMessage(kind string, fields Object) Object {
	m := Object{"$type": defs + kind, "id": s.next(), "rev": s.next(), "sentAt": time.Now().UTC().Format(time.RFC3339Nano)}
	maps.Copy(m, fields)
	return m
}

func (s *Server) add(c *convo, from, text string, more Object) Object {
	m := s.newMessage("messageView", Object{"text": text, "sender": Object{"did": from}})
	maps.Copy(m, more)
	c.messages = append(c.messages, m)
	if from != Me {
		c.unread++
	}
	s.emit("logCreateMessage", c.id, Object{"message": m, "relatedProfiles": []Object{s.people[from]}})
	return m
}

func (s *Server) react(c *convo, id, from, value string, remove bool) Object {
	i := slices.IndexFunc(c.messages, func(m Object) bool { return m["id"] == id })
	r := Object{"value": value, "sender": Object{"did": from}, "createdAt": time.Now().UTC().Format(time.RFC3339Nano)}
	m := maps.Clone(c.messages[i])
	old, _ := m["reactions"].([]Object)
	kind := "logRemoveReaction"
	m["reactions"] = slices.DeleteFunc(slices.Clone(old), func(x Object) bool {
		return x["value"] == value && x["sender"].(Object)["did"] == from
	})
	if !remove {
		kind = "logAddReaction"
		m["reactions"] = append(m["reactions"].([]Object), r)
	}
	c.messages[i] = m
	s.emit(kind, c.id, Object{"message": m, "reaction": r, "relatedProfiles": []Object{s.people[from]}})
	return m
}

// view describes a conversation, as the service does: a group has only some of
// its people here.
func (s *Server) view(c *convo) Object {
	out := Object{"id": c.id, "rev": c.id, "muted": false, "status": "accepted", "unreadCount": c.unread, "members": s.profiles(c.members), "kind": Object{"$type": defs + "directConvo"}}
	if c.group {
		out["members"] = s.profiles(c.members[:1])
		out["kind"] = Object{"$type": defs + "groupConvo", "name": c.name, "memberCount": len(c.members)}
	}
	if n := len(c.messages); n > 0 {
		out["lastMessage"] = c.messages[n-1]
	}
	return out
}

func (s *Server) profiles(dids []string) []Object {
	out := make([]Object, len(dids))
	for i, did := range dids {
		out[i] = s.people[did]
	}
	return out
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/alice.png" {
		_, _ = w.Write([]byte("a picture"))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	method := strings.TrimPrefix(r.URL.Path, "/xrpc/")
	if method != "chat.bsky.convo.getLog" {
		s.calls = append(s.calls, method)
	}
	out, err := s.answer(method, r)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		no := err.(refusal) //nolint:errorlint,forcetypeassert // Each error of the package is one.
		if no.wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(no.wait))
		}
		w.WriteHeader(no.status)
		out = Object{"error": no.code, "message": no.text}
	}
	_ = json.NewEncoder(w).Encode(out)
}

// tokens makes the tokens of a new session.
func (s *Server) tokens() Object {
	s.session++
	s.access = true
	return Object{
		"did": Me, "handle": s.handle, "accessJwt": fmt.Sprint("access-", s.session), "refreshJwt": fmt.Sprint("refresh-", s.session), "active": true,
		"didDoc": Object{"id": Me, "service": []Object{{"id": "#atproto_pds", "type": "AtprotoPersonalDataServer", "serviceEndpoint": s.URL}}},
	}
}

func (s *Server) logIn(in Object) (Object, error) {
	password := in["password"]
	if in["identifier"] != s.handle || (password != Password && password != NoMessages) {
		return nil, refusal{status: http.StatusUnauthorized, code: "AuthenticationRequired", text: "Invalid identifier or password"}
	}
	s.permitted = password == Password
	return s.tokens(), nil
}

// check tells if a request can use a method.
func (s *Server) check(method string, r *http.Request) error {
	switch {
	case r.Header.Get("Authorization") != fmt.Sprint("Bearer access-", s.session):
		return bad("InvalidToken", "Token could not be verified")
	case !s.access:
		return bad("ExpiredToken", "Token has expired")
	case !strings.HasPrefix(method, "chat.bsky."):
		return nil
	case !s.permitted:
		return bad("InvalidToken", "Bad token method")
	case r.Header.Get("Atproto-Proxy") != chatService:
		return bad("InvalidRequest", "No service configured for "+method)
	}
	return nil
}

func (s *Server) answer(method string, r *http.Request) (Object, error) {
	if no, ok := s.failures[method]; ok {
		delete(s.failures, method)
		return nil, no
	}
	in := Object{}
	if r.Method == http.MethodPost {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}
	switch method {
	case "com.atproto.server.createSession":
		return s.logIn(in)
	case "com.atproto.server.refreshSession":
		if r.Header.Get("Authorization") != fmt.Sprint("Bearer refresh-", s.session) {
			return nil, bad("ExpiredToken", "Token has been revoked")
		}
		return s.tokens(), nil
	}
	if err := s.check(method, r); err != nil {
		return nil, err
	}
	if r.Method == http.MethodPost {
		return s.change(method, in)
	}
	return s.read(method, r.URL.Query())
}

// page returns a part of a list, and the cursor of the next one.
func page[T any](all []T, cursor string) ([]T, string) {
	start, _ := strconv.Atoi(cursor)
	end := min(start+PageSize, len(all))
	if end == len(all) {
		return all[start:], ""
	}
	return all[start:end], strconv.Itoa(end)
}

func (s *Server) read(method string, q map[string][]string) (Object, error) {
	value := func(key string) string {
		if len(q[key]) == 0 {
			return ""
		}
		return q[key][0]
	}
	switch method {
	case "app.bsky.actor.getProfile":
		if p := s.people[value("actor")]; p != nil {
			return p, nil
		}
		return nil, bad("InvalidRequest", "Profile not found")
	case "chat.bsky.convo.getLog":
		if value("cursor") == "" {
			return Object{"cursor": s.next(), "logs": []Object{}}, nil
		}
		logs := slices.DeleteFunc(slices.Clone(s.log), func(e Object) bool { return e["rev"].(string) < value("cursor") })
		return Object{"logs": logs[:min(PageSize, len(logs))]}, nil
	case "chat.bsky.convo.listConvos":
		var all []Object
		for _, c := range slices.Backward(s.convos) {
			if slices.Contains(c.members, Me) {
				all = append(all, s.view(c))
			}
		}
		convos, next := page(all, value("cursor"))
		return Object{"convos": convos, "cursor": next}, nil
	case "chat.bsky.convo.getConvoForMembers":
		if s.people[value("members")] == nil {
			return nil, bad("RecipientNotFound", "Recipient not found")
		}
		return Object{"convo": s.view(s.direct(value("members")))}, nil
	}
	c := s.find(value("convoId"))
	if c == nil {
		return nil, bad("InvalidConvo", "Convo not found")
	}
	switch method {
	case "chat.bsky.convo.getConvo":
		return Object{"convo": s.view(c)}, nil
	case "chat.bsky.convo.getConvoMembers":
		members, next := page(s.profiles(c.members), value("cursor"))
		return Object{"members": members, "cursor": next}, nil
	case "chat.bsky.convo.getMessages":
		newest := slices.Clone(c.messages)
		slices.Reverse(newest)
		messages, next := page(newest, value("cursor"))
		return Object{"messages": messages, "cursor": next, "relatedProfiles": s.profiles(c.members)}, nil
	}
	return nil, refusal{status: http.StatusNotImplemented, code: "MethodNotImplemented", text: "Method Not Implemented"}
}

func texts(list any) []string {
	var out []string
	all, _ := list.([]any)
	for _, x := range all {
		text, _ := x.(string)
		out = append(out, text)
	}
	return out
}

func (s *Server) change(method string, in Object) (Object, error) {
	if method == "chat.bsky.group.createGroup" {
		name, _ := in["name"].(string)
		if name == "" {
			return nil, bad("InvalidRequest", "Input/name must not be shorter than 1 characters")
		}
		return Object{"convo": s.view(s.newConvo(name, true, append([]string{Me}, texts(in["members"])...)))}, nil
	}
	id, _ := in["convoId"].(string)
	c := s.find(id)
	if c == nil {
		return nil, bad("InvalidConvo", "Convo not found")
	}
	message, _ := in["messageId"].(string)
	value, _ := in["value"].(string)
	switch method {
	case "chat.bsky.convo.sendMessage":
		m, _ := in["message"].(Object)
		return s.receive(c, m)
	case "chat.bsky.convo.addReaction", "chat.bsky.convo.removeReaction":
		return Object{"message": s.react(c, message, Me, value, method == "chat.bsky.convo.removeReaction")}, nil
	case "chat.bsky.convo.updateRead":
		c.unread = 0
	case "chat.bsky.group.editGroup":
		c.name, _ = in["name"].(string)
	case "chat.bsky.group.addMembers":
		c.members = append(c.members, texts(in["members"])...)
	case "chat.bsky.group.removeMembers", "chat.bsky.convo.leaveConvo":
		gone := texts(in["members"])
		if method == "chat.bsky.convo.leaveConvo" {
			gone = []string{Me}
		}
		c.members = slices.DeleteFunc(c.members, func(did string) bool { return slices.Contains(gone, did) })
	}
	return Object{"convo": s.view(c)}, nil
}

// receive adds a message of the account.
func (s *Server) receive(c *convo, in Object) (Object, error) {
	text, _ := in["text"].(string)
	if uniseg.GraphemeClusterCount(text) > 1000 || len(text) > 10000 {
		return nil, bad("InvalidRequest", "Input/message/text is too long")
	}
	more := Object{}
	if facets := in["facets"]; facets != nil {
		more["facets"] = facets
	}
	if question, ok := in["replyTo"].(Object); ok {
		i := slices.IndexFunc(c.messages, func(m Object) bool { return m["id"] == question["messageId"] })
		if i < 0 {
			return nil, bad("ReplyTargetNotFound", "Reply target not found")
		}
		more["replyTo"] = c.messages[i]
	}
	m := s.add(c, Me, text, more)
	if s.Reply && !c.group {
		s.add(c, c.members[1], "You said: "+text, nil)
	}
	return m, nil
}
