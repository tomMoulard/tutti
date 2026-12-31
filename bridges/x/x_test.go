package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/mautrix-twitter/pkg/twittermeow/data/payload"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

const (
	me    = "100"
	alice = "200"
	bob   = "300"
	chat  = "100-200"
	photo = "https://pbs.twimg.com/profile_images/1/alice_normal.jpg"
)

type object map[string]any

// site is a simulation of the servers of X, with the same protocol.
type site struct {
	mu       sync.Mutex
	next     int64
	inbox    object // The first answer.
	changes  []object
	items    []object            // The chats of the encrypted service.
	answers  map[string][]object // The answer about one chat of the encrypted service. The others are not there.
	history  object
	fail     map[string]int // The status for the end of a path.
	refusal  string         // The body of a refusal.
	lost     bool           // The next message arrives, and its answer does not.
	silent   bool           // The answer does not have the message.
	picture  string         // The type of the last upload.
	requests []string
}

func newSite() *site {
	return &site{
		next: 1000 << 22, fail: map[string]int{},
		inbox: object{
			"cursor": "c0", "users": object{alice: object{"name": "Alice Martin", "screen_name": "alice", "profile_image_url_https": photo}, bob: object{"name": "Bob", "screen_name": "bob"}},
			"conversations": object{chat: object{"conversation_id": chat, "type": "ONE_TO_ONE"}},
		},
	}
}

func now() string { return strconv.FormatInt(time.Now().UnixMilli(), 10) }

func (s *site) id() string {
	s.next += 1 << 22
	return strconv.FormatInt(s.next, 10)
}

func (s *site) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// messages returns how many messages Tutti tried to send.
func (s *site) messages() (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.requests {
		if strings.HasSuffix(r, "/new2.json") {
			n++
		}
	}
	return n
}

func text(id, conversation, from, body string, more object) object {
	data := object{"id": id, "time": now(), "sender_id": from, "text": body}
	for k, v := range more {
		data[k] = v
	}
	return object{"message": object{"id": id, "time": now(), "conversation_id": conversation, "message_data": data}}
}

func (s *site) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := r.URL.Host + r.URL.Path
	s.requests = append(s.requests, path)
	w := httptest.NewRecorder()
	for end, status := range s.fail {
		if strings.HasSuffix(path, end) {
			w.WriteHeader(status)
			_, _ = w.WriteString(s.refusal)
			return w.Result(), nil
		}
	}
	reply := func(v any) (*http.Response, error) {
		err := json.NewEncoder(w).Encode(v)
		res := w.Result()
		res.Request = r
		return res, err
	}
	var body struct {
		payload.SendDirectMessagePayload
		Variables payload.ReactionActionPayload `json:"variables"`
	}
	if r.Header.Get("Content-Type") == "application/json" {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
	}
	reaction := func(kind string) object {
		v := body.Variables
		return object{kind: object{"id": s.id(), "time": now(), "conversation_id": v.ConversationID, "message_id": v.MessageID, "emoji_reaction": v.EmojiReactions[0], "sender_id": me}}
	}
	_, method, _ := strings.Cut(path, "/graphql/")
	_, method, _ = strings.Cut(method, "/")
	switch {
	case method == "GetUsersByIdsForXChat":
		user := object{"rest_id": me, "result": object{"core": object{"name": "Me", "screen_name": "me"}, "avatar": object{"image_url": photo}}}
		return reply(object{"data": object{"get_member_results": object{"results": []object{{"member_results": user}}}}})
	case method == "GetInitialXChatPageQuery":
		if s.items == nil {
			s.items = []object{}
		}
		return reply(object{"data": object{"get_initial_chat_page": object{"__typename": "XChatGetInboxPageResponse", "items": s.items}}})
	case method == "GetInboxPageConversationDataQuery":
		var q payload.GetInboxPageConversationDataQueryVariables
		if err := json.Unmarshal([]byte(r.URL.Query().Get("variables")), &q); err != nil {
			return nil, err
		}
		items, ok := s.answers[q.ConversationIDs[0]]
		if !ok {
			items = []object{}
		}
		return reply(object{"data": object{"get_inbox_page_conversation_data": object{"items": items}}})
	case method == "useDMReactionMutationAddMutation":
		if body.Variables.EmojiReactions[0] == "❌" {
			return reply(object{"data": object{"create_dm_reaction": object{"__typename": "CreateDMReactionFailure"}}})
		}
		s.changes = append(s.changes, reaction("reaction_create"))
		return reply(object{})
	case method == "useDMReactionMutationRemoveMutation":
		s.changes = append(s.changes, reaction("reaction_delete"))
		return reply(object{})
	case method == "useTypingNotifierMutation" || strings.HasSuffix(path, "/mark_read.json"):
		return reply(object{})
	case strings.HasSuffix(path, "/dm/inbox_initial_state.json"):
		http.SetCookie(w, &http.Cookie{Name: "ct0", Value: "new"})
		return reply(object{"inbox_initial_state": s.inbox})
	case strings.HasSuffix(path, "/dm/user_updates.json"):
		changes := s.changes
		s.changes = nil
		if len(changes) == 0 {
			return reply(object{})
		}
		return reply(object{"user_events": object{"cursor": s.id(), "entries": changes}})
	case strings.HasSuffix(path, "/dm/permissions.json"):
		who := r.URL.Query().Get("recipient_ids")
		return reply(object{"permissions": object{"id_keys": object{who: object{"can_dm": who == alice}}}})
	case strings.HasSuffix(path, "/search/typeahead.json"):
		return reply(object{"users": []object{{"id_str": bob, "screen_name": "alice_2"}, {"id_str": alice, "screen_name": "Alice", "name": "Alice Martin"}}})
	case strings.HasSuffix(path, "/media/upload.json"):
		if q := r.URL.Query(); q.Get("command") == "INIT" {
			s.picture = q.Get("media_type")
		}
		return reply(object{"media_id_string": "77"})
	case strings.HasSuffix(path, "/dm/new2.json"):
		if s.lost {
			return nil, io.ErrUnexpectedEOF
		}
		more := object{}
		if body.ReplyToDMID != "" {
			more["reply_data"] = object{"id": body.ReplyToDMID}
		}
		if body.MediaID != "" {
			body.Text += " https://t.co/file"
			more["attachment"] = object{"photo": object{"url": "https://t.co/file", "media_url_https": "https://ton.x.com/1.1/ton/data/dm/1/contract.png"}}
		}
		e := text(s.id(), body.ConversationID, me, body.Text, more)
		e["message"].(object)["request_id"] = body.RequestID
		s.changes = append(s.changes, e)
		if s.silent {
			return reply(object{})
		}
		return reply(object{"entries": []object{e}})
	case strings.Contains(path, "/dm/conversation/"):
		return reply(object{"conversation_timeline": s.history})
	case r.URL.Host == "ton.x.com" && !strings.Contains(r.Header.Get("Cookie"), "auth_token=secret"):
		w.WriteHeader(http.StatusForbidden)
	case r.URL.Path == "/1.1/ton/data/dm/1/contract.png":
		_, _ = w.WriteString("data")
	case r.URL.Path == "/profile_images/1/alice_400x400.jpg" && r.Header.Get("Cookie") == "":
		_, _ = w.WriteString("jpeg")
	default:
		w.WriteHeader(http.StatusNotFound)
	}
	return w.Result(), nil
}

func open(t *testing.T, s *site) *xcom {
	t.Helper()
	c, err := driver{s}.Open(json.RawMessage(`{"auth_token":"secret","ct0":"c","twid":"u%3D100"}`), func(json.RawMessage) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	x := c.(*xcom)
	x.wait = func() time.Duration { return 10 * time.Millisecond }
	return x
}

func run(t *testing.T, c connector.Connector) <-chan connector.Event {
	t.Helper()
	events := make(chan connector.Event, 64)
	ctx, stop := context.WithCancel(t.Context())
	end := make(chan struct{})
	go func() {
		defer close(end)
		_ = c.Run(ctx, func(_ context.Context, e connector.Event) error {
			events <- e
			return nil
		})
	}()
	t.Cleanup(func() { stop(); <-end })
	next[connector.Connected](t, events)
	return events
}

func next[E connector.Event](t *testing.T, events <-chan connector.Event) E {
	t.Helper()
	select {
	case e := <-events:
		if want, ok := e.(E); ok {
			return want
		}
		t.Fatalf("the event is %#v", e)
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	panic("unreachable")
}

func TestContract(t *testing.T) {
	t.Parallel()
	contracttest.Run(t, open(t, newSite()), alice)
}

func TestReads(t *testing.T) {
	t.Parallel()
	s := newSite()
	one, two := s.id(), s.id()
	old := text("1", chat, alice, "too old", nil)
	old["message"].(object)["message_data"].(object)["time"] = "1"
	first := text(one, chat, alice, "Tom &amp; https://t.co/1", object{"entities": object{"urls": []object{{"url": "https://t.co/1", "expanded_url": "https://example.com/page"}}}})
	first["message"].(object)["message_reactions"] = []object{{"id": s.id(), "time": now(), "emoji_reaction": "👍", "sender_id": me}}
	s.inbox["entries"] = []object{text(two, "500", bob, "to all", nil), first, old, {"unknown": object{"id": "3"}}}
	s.inbox["conversations"] = object{
		chat:  object{"conversation_id": chat, "last_read_event_id": one},
		"500": object{"conversation_id": "500", "name": "Trip", "participants": []object{{"user_id": me}, {"user_id": bob}, {"user_id": alice}}},
	}
	events := run(t, open(t, s))

	m := next[connector.MessageReceived](t, events)
	if m.Body != "Tom & https://example.com/page" || !m.Seen || m.Conversation.ID != chat || m.Conversation.Peer.Name != "Alice Martin" || m.Sender.Address != alice {
		t.Errorf("message = %+v", m)
	}
	if r := next[connector.ReactionChanged](t, events); r.ExternalID != one || r.From != nil || r.Emoji != "👍" {
		t.Errorf("reaction = %+v", r)
	}
	if m := next[connector.MessageReceived](t, events); m.Body != "to all" || m.Seen || m.Conversation.Title != "Trip" || len(m.Conversation.Members) != 2 || m.Sender.Name != "Bob" {
		t.Errorf("group message = %+v", m)
	}

	edit := text(s.id(), chat, alice, "changed", nil)["message"].(object)
	edit["message_data"].(object)["id"] = one
	s.set(func() {
		s.changes = []object{
			{"message_edit": edit},
			{"conversation_read": object{"id": s.id(), "time": now(), "conversation_id": chat, "last_read_event_id": one}},
			{"conversation_read": object{"id": s.id(), "time": now(), "conversation_id": chat, "last_read_event_id": one, "sender_id": alice}},
			{"message_delete": object{"id": s.id(), "time": now(), "conversation_id": chat, "messages": []object{{"message_id": one}}}},
			{"participants_join": object{"id": s.id()}},
			text(s.id(), "900", "999", "a new person", nil),
		}
	})
	if e := next[connector.MessageEdited](t, events); e.ExternalID != one || e.Body != "changed" {
		t.Errorf("edit = %+v", e)
	}
	if e := next[connector.MessagesRead](t, events); e.ExternalID != one || !e.ByOwner {
		t.Errorf("own read = %+v", e)
	}
	if e := next[connector.MessagesRead](t, events); e.ExternalID != one || e.ByOwner || e.From.Address != alice {
		t.Errorf("read = %+v", e)
	}
	if e := next[connector.MessageDeleted](t, events); e.ExternalID != one {
		t.Errorf("deletion = %+v", e)
	}
	if m := next[connector.MessageReceived](t, events); m.Sender.Name != "X user" || m.Conversation.Title != "Group on X" {
		t.Errorf("unknown person = %+v", m)
	}
}

// encoded returns an event as the encrypted service sends it.
func encoded(t *testing.T, e payload.MessageEvent) string {
	t.Helper()
	data, err := payload.Encode(&e)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(data)
}

func created(t *testing.T, id, from, body, key string) string {
	t.Helper()
	conversation := "100:200"
	contents := payload.MessageEntryHolder{Contents: &payload.MessageEntryContents{Message: &payload.MessageContents{MessageText: &body}}}
	if body == "" {
		contents.Contents = &payload.MessageEntryContents{ReactionAdd: &payload.MessageReactionAdd{}}
	}
	data, err := payload.Encode(&contents)
	if err != nil {
		t.Fatal(err)
	}
	m := &payload.MessageCreateEvent{Contents: data}
	if key != "" {
		m.Contents, m.ConversationKeyVersion = []byte("no one can read this"), &key
	}
	return encoded(t, payload.MessageEvent{
		SequenceId: &id, ConversationId: &conversation, SenderId: &from, CreatedAtMsec: new(strconv.FormatInt(time.Now().Add(-time.Minute).UnixMilli(), 10)), Detail: &payload.MessageEventDetail{MessageCreateEvent: m},
	})
}

func TestTellsWhatIsEncrypted(t *testing.T) {
	t.Parallel()
	s := newSite()
	person := func(id, name string) object {
		return object{"rest_id": id, "result": object{"core": object{"name": name}, "avatar": object{"image_url": photo}}}
	}
	seen := encoded(t, payload.MessageEvent{Detail: &payload.MessageEventDetail{MarkConversationReadEvent: &payload.MarkConversationReadEvent{SeenUntilSequenceId: new("30")}}})
	s.items = []object{
		{
			"conversation_detail":                object{"conversation_id": "100:200", "participants_results": []object{person(me, "Me"), person(alice, "Alice")}},
			"latest_message_events":              []string{created(t, "40", alice, "x", "k1"), created(t, "30", alice, "before", ""), created(t, "35", alice, "x", "k1"), created(t, "33", alice, "", ""), "broken"},
			"latest_read_events_per_participant": []object{{"participant_id_results": object{"rest_id": alice}}, {"participant_id_results": object{"rest_id": me}, "latest_mark_conversation_read_event": seen}},
		},
		{
			"conversation_detail":                   object{"conversation_id": "g700", "group_members_results": []object{person(me, "Me"), person(alice, "Alice"), person(bob, "Bob")}},
			"latest_conversation_key_change_events": []string{"k"}, "latest_message_events": []string{},
		},
		{"conversation_detail": object{}},
	}
	c := open(t, s)
	events := run(t, c)
	if m := next[connector.MessageReceived](t, events); m.Body != "before" || !m.Seen || m.ExternalID != "30" {
		t.Errorf("a message without encryption = %+v", m)
	}
	// The two encrypted messages give one line.
	if m := next[connector.MessageReceived](t, events); m.Body != unreadable || m.Seen || m.ExternalID != "40" || m.Conversation.ID != chat || m.Sender.Address != alice {
		t.Errorf("an encrypted message = %+v", m)
	}
	for _, id := range []string{chat, "700"} {
		_, err := c.Send(t.Context(), connector.Outgoing{ConversationID: id, Body: "hello"})
		for _, err := range []error{err, c.React(t.Context(), connector.Reaction{ConversationID: id}), c.MarkRead(t.Context(), id, "40"), c.Typing(t.Context(), id)} {
			if !errors.Is(err, errEncrypted) {
				t.Errorf("a change of the encrypted chat %s = %v", id, err)
			}
		}
	}
	if n := s.messages(); n != 0 {
		t.Errorf("X got %d messages for an encrypted chat", n)
	}
	if c.chat("700").Title != "Alice, Bob" {
		t.Errorf("title = %q", c.chat("700").Title)
	}
	// A person can write the text of this line.
	s.set(func() {
		s.items = []object{{"conversation_detail": object{"conversation_id": "100:200"}, "latest_message_events": []string{created(t, "41", alice, unreadable, ""), created(t, "42", alice, "x", "k1")}}}
	})
	for _, id := range []string{"41", "42"} {
		if m := next[connector.MessageReceived](t, events); m.ExternalID != id || m.Body != unreadable {
			t.Errorf("message = %+v, want %s", m, id)
		}
	}
	// A message is not repeated.
	s.set(func() {
		s.items = []object{{"conversation_detail": object{"conversation_id": "100:200"}, "latest_message_events": []string{created(t, "40", alice, "x", "k1"), created(t, "50", me, "x", "k1")}}}
	})
	if m := next[connector.MessageReceived](t, events); m.ExternalID != "50" || m.Sender != nil {
		t.Errorf("the next encrypted message = %+v", m)
	}
}

func TestAccountWithOnlyEncryptedChats(t *testing.T) {
	t.Parallel()
	s := newSite()
	s.fail["/inbox_initial_state.json"], s.fail["/new2.json"], s.refusal = http.StatusForbidden, http.StatusForbidden, `{"errors":[{"code":141}]}`
	s.items = []object{{"conversation_detail": object{"conversation_id": "100:200"}, "latest_message_events": []string{created(t, "40", alice, "x", "k1")}}}
	c := open(t, s)
	if m := next[connector.MessageReceived](t, run(t, c)); m.Body != unreadable {
		t.Errorf("message = %+v", m)
	}
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: "100-300", Body: "hello"}); err == nil || !strings.Contains(err.Error(), "only encrypted messages") {
		t.Errorf("Send = %v", err)
	}
}

func TestSendsOnlyOnce(t *testing.T) {
	t.Parallel()
	s := newSite()
	c := open(t, s)
	run(t, c)
	send := func() error {
		_, err := c.Send(t.Context(), connector.Outgoing{ConversationID: chat, Body: "hello"})
		return err
	}
	check := func(want error, part string) {
		t.Helper()
		s.set(func() { s.requests = nil })
		if err := send(); err == nil || !strings.Contains(err.Error(), part) || want != nil && !errors.Is(err, want) || s.messages() != 1 {
			t.Errorf("Send = %v, and %d requests", err, s.messages())
		}
	}
	s.set(func() { s.lost = true })
	check(errLost, "")
	s.set(func() { s.lost, s.silent = false, true })
	check(errLost, "")
	for _, x := range []struct {
		status int
		body   string
		want   error
		part   string
	}{
		{http.StatusBadGateway, "", errLost, ""},
		{http.StatusForbidden, "no reason", errLost, ""},
		{http.StatusForbidden, `{"errors":[{"code":349,"message":"You cannot send messages to this user."}]}`, nil, "You cannot send"},
		{http.StatusUnauthorized, `{"errors":[{"code":32}]}`, connector.ErrLogin, "copy the request again"},
		{http.StatusForbidden, `{"errors":[{"code":326}]}`, connector.ErrLogin, "locked"},
		{http.StatusTooManyRequests, `x`, nil, "15 minutes"},
	} {
		s.set(func() { s.fail["/new2.json"], s.refusal = x.status, x.body })
		check(x.want, x.part)
	}
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: chat, Body: strings.Repeat("é", maxText+1)}); err == nil {
		t.Error("a text that is too long works")
	}
}

// TestAsksBeforeItWrites has chats that are not in the first page of the
// encrypted service, which has only the newest ones.
func TestAsksBeforeItWrites(t *testing.T) {
	t.Parallel()
	item := func(id string) object { return object{"conversation_detail": object{"conversation_id": id}} }
	with := func(o object, key string, value any) object {
		o[key] = value
		return o
	}
	keyChange := encoded(t, payload.MessageEvent{Detail: &payload.MessageEventDetail{ConversationKeyChangeEvent: &payload.ConversationKeyChangeEvent{}}})
	unavailable := object{"__typename": "XChatGetInboxPageConversationData", "latest_message_events": []string{}, "conversation_detail": object{"__typename": "XChatDirectConversationDetail"}}
	for name, x := range map[string]struct {
		id      string
		answer  []object
		refusal string
		want    error
	}{
		"a key":                     {id: chat, answer: []object{with(item("100:200"), "latest_conversation_key_change_events", []string{"k"})}, want: errEncrypted},
		"a key in the events":       {id: chat, answer: []object{with(item("100:200"), "encoded_message_events", []string{keyChange})}, want: errEncrypted},
		"an encrypted message":      {id: chat, answer: []object{with(item("100:200"), "latest_message_events", []string{created(t, "40", alice, "x", "k1")})}, want: errEncrypted},
		"an encrypted group":        {id: "700", answer: []object{with(item("g700"), "latest_conversation_key_change_events", []string{"k"})}, want: errEncrypted},
		"no list":                   {id: chat, answer: nil, want: errUnknown},
		"a chat without its ID":     {id: chat, answer: []object{unavailable}, want: errUnknown},
		"no session":                {id: chat, refusal: `{"errors":[{"code":32}]}`, want: connector.ErrLogin},
		"a chat without a key":      {id: chat, answer: []object{with(item("100:200"), "latest_message_events", []string{created(t, "30", alice, "before", "")})}},
		"a chat of the old service": {id: "500", answer: []object{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite()
			s.answers = map[string][]object{serviceID(x.id): x.answer}
			if x.refusal != "" {
				s.fail["/GetInboxPageConversationDataQuery"], s.refusal = http.StatusUnauthorized, x.refusal
			}
			c := open(t, s)
			run(t, c)
			_, err := c.Send(t.Context(), connector.Outgoing{ConversationID: x.id, Body: "hello"})
			for _, err := range []error{err, c.React(t.Context(), connector.Reaction{ConversationID: x.id, Emoji: "👍"})} {
				if !errors.Is(err, x.want) {
					t.Errorf("the change = %v, not %v", err, x.want)
				}
			}
			if n := s.messages(); (n == 1) != (x.want == nil) {
				t.Errorf("X got %d messages", n)
			}
		})
	}
}

func TestPicture(t *testing.T) {
	t.Parallel()
	s := newSite()
	c := open(t, s)
	events := run(t, c)
	good := connector.File{MediaType: "image/jpeg", Data: []byte("data")}
	if _, err := c.Send(t.Context(), connector.Outgoing{Ref: "r", ConversationID: chat, Body: "look", Files: []connector.File{good}}); err != nil {
		t.Fatal(err)
	}
	m := next[connector.MessageReceived](t, events)
	if m.Ref != "r" || m.Body != "look" || len(m.Files) != 1 || m.Files[0].MediaType != "image/jpeg" || s.picture != "image/jpeg" {
		t.Errorf("echo = %+v", m)
	}
	for _, files := range [][]connector.File{{good, good}, {{MediaType: "video/mp4"}}, {{MediaType: "image/png", Data: make([]byte, maxUpload+1)}}} {
		if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: chat, Files: files}); err == nil {
			t.Errorf("Tutti sends %d files of %s", len(files), files[0].MediaType)
		}
	}
	s.set(func() {
		s.fail["/upload.json"], s.refusal = http.StatusBadRequest, `{"errors":[{"message":"bad picture"}]}`
	})
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: chat, Files: []connector.File{good}}); err == nil || !strings.Contains(err.Error(), "bad picture") {
		t.Errorf("a refused picture = %v", err)
	}
	if n := s.messages(); n != 1 {
		t.Errorf("X got %d messages, not 1", n)
	}
	for _, address := range []string{"https://example.com/a", "http://127.0.0.1/a", "https://ton.x.com/nothing", "https://ton.x.com/%zz"} {
		if _, err := c.Download(t.Context(), address); err == nil {
			t.Errorf("Tutti gets %s", address)
		}
	}
}

func TestFiles(t *testing.T) {
	t.Parallel()
	s := newSite()
	video := object{"media_url_https": "https://pbs.twimg.com/still.jpg", "video_info": object{"duration_millis": 3000, "variants": []object{{"url": "https://video.twimg.com/low.mp4", "bitrate": 1}, {"url": "https://video.twimg.com/high.mp4?tag=1", "bitrate": 2}}}}
	sound := object{"audio_only": true, "video_info": video["video_info"]}
	s.changes = nil
	s.inbox["entries"] = []object{
		text(s.id(), chat, alice, "", object{"attachment": object{"video": video}}),
		text(s.id(), chat, alice, "", object{"attachment": object{"video": sound}}),
		text(s.id(), chat, alice, "", object{"attachment": object{"animated_gif": video}}),
		text(s.id(), chat, alice, "", object{"attachment": object{"file": object{"filename": "a.pdf", "media_url_https": "https://ton.x.com/a"}}}),
		text(s.id(), chat, alice, "look", object{"attachment": object{"photo": object{"media_hash_key": "h"}}}),
		text(s.id(), chat, alice, "https://x.com/post", object{"attachment": object{"tweet": object{}}}),
	}
	events := run(t, open(t, s))
	for _, want := range []connector.File{
		{Name: "high.mp4", MediaType: "video/mp4", Duration: 3 * time.Second},
		{Name: "high.mp4", MediaType: "audio/mp4", Duration: 3 * time.Second, Voice: true},
		{Name: "high.mp4", MediaType: "video/mp4", Duration: 3 * time.Second},
		{Name: "a.pdf", MediaType: "application/octet-stream"},
	} {
		m := next[connector.MessageReceived](t, events)
		if len(m.Files) != 1 {
			t.Fatalf("message = %+v", m)
		}
		if f := m.Files[0]; f.Name != want.Name || f.MediaType != want.MediaType || f.Duration != want.Duration || f.Voice != want.Voice {
			t.Errorf("file = %+v, want %+v", f, want)
		}
	}
	for _, want := range []string{"look\n[A file that only the app of X can show]", "https://x.com/post"} {
		if m := next[connector.MessageReceived](t, events); m.Body != want || len(m.Files) > 0 {
			t.Errorf("message = %+v, want %q", m, want)
		}
	}
}

func TestOpenDirect(t *testing.T) {
	t.Parallel()
	s := newSite()
	c := open(t, s)
	for address, want := range map[string]string{alice: chat, "@alice": chat, bob: "", "@nobody": ""} {
		if id, err := c.OpenDirect(t.Context(), address); id != want || (err == nil) != (want != "") {
			t.Errorf("%s = %q, %v", address, id, err)
		}
	}
	s.refusal = `{"errors":[{"code":88}]}`
	s.fail["/typeahead.json"], s.fail["/permissions.json"] = http.StatusTooManyRequests, http.StatusTooManyRequests
	for _, address := range []string{"@alice", alice} {
		if _, err := c.OpenDirect(t.Context(), address); err == nil || !strings.Contains(err.Error(), "15 minutes") {
			t.Errorf("%s = %v", address, err)
		}
	}
}

func TestReactions(t *testing.T) {
	t.Parallel()
	s := newSite()
	c := open(t, s)
	events := run(t, c)
	if err := c.React(t.Context(), connector.Reaction{ConversationID: chat, ExternalID: "5", Emoji: "👍", Remove: true}); err != nil {
		t.Fatal(err)
	}
	if e := next[connector.ReactionChanged](t, events); !e.Removed || e.ExternalID != "5" {
		t.Errorf("reaction = %+v", e)
	}
	if err := c.React(t.Context(), connector.Reaction{ConversationID: chat, Emoji: "❌"}); err == nil {
		t.Error("a refused reaction works")
	}
	s.set(func() { s.fail["AddMutation"], s.refusal = http.StatusUnauthorized, `{"errors":[{"code":32}]}` })
	if err := c.React(t.Context(), connector.Reaction{ConversationID: chat, Emoji: "👍"}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	s := newSite()
	one, two, three := s.id(), s.id(), s.id()
	reacted := text(two, chat, alice, "two", nil)
	reacted["message"].(object)["message_reactions"] = []object{{"id": "1", "emoji_reaction": "👍", "sender_id": alice}}
	s.history = object{"status": "HAS_MORE", "entries": []object{text(three, chat, alice, "three", nil), reacted, text(one, chat, me, "one", nil)}}
	c := open(t, s)
	before := connector.Place{ID: three, At: time.Now().Add(time.Second)}
	page, err := c.Older(t.Context(), chat, before)
	if err != nil || len(page.Events) != 3 || page.Next == nil || page.Next.ID != one {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if e := page.Events[0].(connector.MessageReceived); e.Body != "one" || !e.Seen {
		t.Errorf("the oldest = %+v", e)
	}
	s.history["status"] = "AT_END"
	if page, err := c.Older(t.Context(), chat, before); err != nil || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	s.fail["/100-200.json"], s.refusal = http.StatusNotFound, `{"errors":[{"code":279}]}`
	if page, err := c.Older(t.Context(), chat, before); err != nil || len(page.Events) > 0 {
		t.Errorf("an encrypted chat = %+v, %v", page, err)
	}
	s.refusal = `{"errors":[{"code":32}]}`
	if _, err := c.Older(t.Context(), chat, before); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	s := newSite()
	c := open(t, s)
	p, err := c.Photo(t.Context(), connector.PhotoRequest{Address: alice})
	if err != nil || string(p.Data) != "jpeg" || p.Version != photo {
		t.Errorf("photo = %+v, %v", p, err)
	}
	if p, err := c.Photo(t.Context(), connector.PhotoRequest{ConversationID: "500"}); err != nil || p.Version != "" {
		t.Errorf("the photo of a group = %+v, %v", p, err)
	}
	s.fail["GetUsersByIdsForXChat"], s.refusal = http.StatusUnauthorized, `{"errors":[{"code":32}]}`
	if _, err := c.Photo(t.Context(), connector.PhotoRequest{Address: alice}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
}

func TestRunEnds(t *testing.T) {
	t.Parallel()
	nothing := func(context.Context, connector.Event) error { return nil }
	for _, path := range []string{"/inbox_initial_state.json", "/user_updates.json", "GetInitialXChatPageQuery"} {
		s := newSite()
		s.fail[path], s.refusal = http.StatusUnauthorized, `{"errors":[{"code":32}]}`
		if err := open(t, s).Run(t.Context(), nothing); !errors.Is(err, connector.ErrLogin) {
			t.Errorf("%s = %v", path, err)
		}
	}
	c := open(t, newSite())
	c.save = func(text json.RawMessage) error {
		if !strings.Contains(string(text), `"ct0":"new"`) {
			t.Errorf("saved = %s", text)
		}
		return errors.New("no database")
	}
	if err := c.Run(t.Context(), nothing); err == nil || err.Error() != "no database" {
		t.Errorf("Run = %v", err)
	}
	if w := wait(); w < time.Minute || w > 2*time.Minute {
		t.Errorf("Tutti reads after %s", w)
	}
}

func TestLogin(t *testing.T) {
	t.Parallel()
	s := newSite()
	fields := map[string]string{"request": `curl "https://x.com/home" -b "auth_token=secret; ct0=c; twid=u%3D100; lang=en"`}
	login := func() (connector.Step, error) {
		p, err := driver{s}.Start(t.Context(), fields)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		return p.Next(t.Context(), connector.Step{})
	}
	if step, err := login(); err != nil || step.Kind != connector.StepDone || step.Address != "@me" || string(step.Login) != `{"auth_token":"secret","ct0":"c","twid":"u%3D100"}` {
		t.Errorf("login = %+v, %v", step, err)
	}
	s.fail["GetUsersByIdsForXChat"], s.refusal = http.StatusUnauthorized, `{"errors":[{"code":32}]}`
	if _, err := login(); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
	for _, wrong := range []string{"", "auth_token=a; ct0=c", "auth_token=a; ct0=c; twid=me"} {
		if _, err := (driver{s}).Start(t.Context(), map[string]string{"request": wrong}); err == nil {
			t.Errorf("%v works", wrong)
		}
	}
	if _, err := (driver{s}).Open(json.RawMessage(`1`), nil); err == nil {
		t.Error("a wrong login works")
	}
	if (driver{}).Network() != "x" || (driver{}).Form().Help != "" {
		t.Error("this driver is for a different network")
	}
}
