package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/core"
)

const (
	me       = "11111111-1111-4111-8111-111111111111"
	alice    = "22222222-2222-4222-8222-222222222222"
	carol    = "33333333-3333-4333-8333-333333333333" // Her number is hidden.
	stranger = "44444444-4444-4444-8444-444444444444"
	group    = groupPrefix + "R3JvdXA="
)

// The test program is also signal-cli, so no test speaks to Signal.
func TestMain(m *testing.M) {
	if i := slices.Index(os.Args, "--config"); i > 0 && slices.Contains(os.Args, "jsonRpc") {
		os.Exit(program(os.Args[i+1]))
	}
	os.Exit(m.Run())
}

// program is a signal-cli with a scenario, from a file next to the accounts.
func program(folder string) int {
	scenario, err := os.ReadFile(filepath.Join(folder, "..", "scenario"))
	if err != nil {
		scenario, _ = os.ReadFile(filepath.Join(folder, "..", "..", "scenario"))
	}
	event := func(text string) {
		fmt.Printf(`{"jsonrpc":"2.0","method":"receive","params":{"envelope":{"sourceUuid":%q,"dataMessage":{"timestamp":5,"message":%q}}}}`+"\n", alice, text)
	}
	switch string(scenario) {
	case "removed":
		fmt.Fprintln(os.Stderr, "WARN: a line before\nUser <phone> is not registered.")
		return 1
	case "no java":
		fmt.Fprintln(os.Stderr, "ERROR: JAVA_HOME is not set and no 'java' command could be found in your PATH.")
		return 1
	case "noise":
		fmt.Println("this is not JSON")
	}
	f := &fakeCLI{link: string(scenario)}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var r struct {
			ID     int
			Method string
			Params map[string]any
		}
		if err := json.Unmarshal(in.Bytes(), &r); err != nil {
			return 2
		}
		if string(scenario) == "crash" && r.Method == "send" {
			fmt.Fprintln(os.Stderr, "out of memory")
			return 3
		}
		result, err := f.handle(r.Method, r.Params)
		out := map[string]any{"jsonrpc": "2.0", "id": r.ID, "result": result}
		if p := (*problem)(nil); errors.As(err, &p) {
			delete(out, "result")
			out["error"] = p
		}
		text, _ := json.Marshal(out)
		fmt.Println(string(text))
		if string(scenario) == "events" && r.Method == "listDevices" {
			event("first")
		}
	}
	if string(scenario) == "events" {
		event("last") // signal-cli gives its last events after the end of its input.
	}
	return 0
}

type call struct {
	method string
	params map[string]any
}

// fakeCLI answers like signal-cli.
type fakeCLI struct {
	link  string
	ended chan struct{}

	mu    sync.Mutex
	calls []call
	links int
	fail  map[string]error
	// What the owner changed.
	timer   float64
	blocked bool
	profile map[string]any
	avatar  string // The content of the file with the new photo.
}

func (f *fakeCLI) wait() <-chan struct{} { return f.ended }
func (*fakeCLI) reason() error           { return errors.New("signal-cli stopped: test") }

func (f *fakeCLI) call(ctx context.Context, method string, params, result any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	text, err := json.Marshal(params)
	if err != nil {
		return err
	}
	var values map[string]any
	if err := json.Unmarshal(text, &values); err != nil {
		return err
	}
	answered, err := f.handle(method, values)
	if err != nil || result == nil {
		return err
	}
	if text, err = json.Marshal(answered); err != nil {
		return err
	}
	return json.Unmarshal(text, result)
}

func (f *fakeCLI) handle(method string, params map[string]any) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{method, params})
	if err := f.fail[method]; err != nil {
		return nil, err
	}
	switch method {
	case "startLink":
		f.links++
		return map[string]any{"deviceLinkUri": fmt.Sprint("sgnl://linkdevice?uuid=", f.links)}, nil
	case "finishLink":
		switch {
		case f.link == "slow" || f.link == "second" && f.links == 1:
			return nil, &problem{Code: -1, Message: "Link request timed out, please try again."}
		case f.link == "full":
			return nil, &problem{Code: -3, Message: "Link request error: Account has reached its linked device limit (IOException)"}
		case f.link == "no number":
			return map[string]any{"number": nil, "aci": me}, nil
		}
		return map[string]any{"number": "+33700000000", "aci": me}, nil
	case "getUserStatus":
		if fmt.Sprint(params["recipient"]) == "[+33600000001]" {
			return []any{map[string]any{"uuid": alice, "number": "+33600000001", "isRegistered": true}}, nil
		}
		return []any{map[string]any{"uuid": nil, "isRegistered": false}}, nil
	case "listContacts":
		var out []any
		ids, _ := params["recipient"].([]any)
		if params["blocked"] == true && f.blocked {
			ids = []any{alice}
		}
		for _, id := range ids {
			switch id {
			case me:
				out = append(out, map[string]any{"uuid": me, "profile": f.profile})
			case alice:
				out = append(out, map[string]any{"uuid": alice, "number": "+33600000001", "name": "Alice", "messageExpirationTime": f.timer})
			case carol:
				out = append(out, map[string]any{"uuid": carol, "number": nil, "profile": map[string]any{"givenName": "Carol", "familyName": nil}})
			}
		}
		return out, nil
	case "listGroups":
		if fmt.Sprint(params["groupId"]) != "[R3JvdXA=]" {
			return []any{}, nil
		}
		return []any{map[string]any{"id": "R3JvdXA=", "name": "Climbing", "messageExpirationTime": f.timer, "members": []any{
			map[string]any{"uuid": me, "number": "+33700000000"}, map[string]any{"uuid": alice, "number": "+33600000001"}, map[string]any{"uuid": carol},
		}}}, nil
	case "updateContact":
		f.timer = params["expiration"].(float64)
	case "block", "unblock":
		f.blocked = method == "block"
	case "updateProfile":
		f.profile = params
		if file, ok := params["avatar"].(string); ok {
			data, err := os.ReadFile(file) //nolint:gosec // A file of the test.
			if err != nil {
				return nil, err
			}
			f.avatar = string(data)
		}
	case "updateGroup":
		if timer, ok := params["expiration"].(float64); ok {
			f.timer = timer
		}
		if params["name"] == "unknown" {
			return map[string]any{}, nil
		}
		return map[string]any{"groupId": "R3JvdXA="}, nil
	case "getAvatar":
		if params["contact"] == alice || params["groupId"] == "R3JvdXA=" {
			return map[string]any{"data": []byte("jpeg")}, nil
		}
		if params["profile"] == carol {
			return nil, &problem{Code: -1, Message: "Failed"}
		}
		return nil, &problem{Code: -1, Message: "Could not find avatar"}
	case "getAttachment", "getSticker":
		return map[string]any{"data": []byte(fmt.Sprint(method, " ", params["id"], " ", params["packId"], " ", params["stickerId"]))}, nil
	}
	return map[string]any{"timestamp": params["timestamp"]}, nil
}

// params returns the parameters of the last call of a method.
func (f *fakeCLI) params(method string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range slices.Backward(f.calls) {
		if c.method == method {
			return c.params
		}
	}
	return nil
}

func start(t *testing.T) (*signal, *fakeCLI) {
	t.Helper()
	db, err := openStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.db.Close() })
	f := &fakeCLI{fail: map[string]error{}}
	s := newConnector(me, db, func(ctx context.Context, _ func([]byte) error) (cli, error) {
		f.ended = make(chan struct{})
		go func() { <-ctx.Done(); close(f.ended) }()
		return f, nil
	})
	return s, f
}

// connected returns a connector that translates without Run.
func connected(t *testing.T) (*signal, *fakeCLI) {
	s, f := start(t)
	s.set(f)
	return s, f
}

func TestContract(t *testing.T) {
	t.Parallel()
	s, _ := start(t)
	contracttest.Run(t, s, "+33600000001")
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	s, _ := connected(t)
	for _, x := range []struct {
		r    connector.PhotoRequest
		want string
	}{{connector.PhotoRequest{Address: alice}, "jpeg"}, {connector.PhotoRequest{ConversationID: group}, "jpeg"}, {connector.PhotoRequest{Address: me}, ""}} {
		p, err := s.Photo(t.Context(), x.r)
		if err != nil || string(p.Data) != x.want || (p.Version == "") != (x.want == "") {
			t.Errorf("%+v: %+v, %v", x.r, p, err)
		}
	}
	if _, err := s.Photo(t.Context(), connector.PhotoRequest{Address: carol}); err == nil {
		t.Error("no error")
	}
}

func (s *signal) line(t *testing.T, text string) []connector.Event {
	t.Helper()
	var e envelope
	if err := json.Unmarshal([]byte(text), &e); err != nil {
		t.Fatal(err)
	}
	return s.translate(t.Context(), e)
}

func one[E connector.Event](t *testing.T, all []connector.Event) E {
	t.Helper()
	if len(all) == 1 {
		if e, ok := all[0].(E); ok {
			return e
		}
	}
	var none E
	t.Errorf("events = %+v, want one %T", all, none)
	return none
}

func from(id, message string) string {
	return fmt.Sprintf(`{"sourceUuid":%q,"timestamp":1000,"dataMessage":%s}`, id, message)
}

const inGroup = `"groupInfo":{"groupId":"R3JvdXA=","type":"DELIVER"}`

func TestMessages(t *testing.T) {
	t.Parallel()
	s, f := connected(t)
	first := one[connector.MessageReceived](t, s.line(t, from(alice, `{"timestamp":1000,"message":"hi"}`)))
	if first.Conversation.ID != alice || first.ExternalID != "1000/"+alice || first.Sender.Address != "+33600000001" || first.Sender.Name != "Alice" ||
		first.Conversation.Peer.Phone != "+33600000001" || !first.At.Equal(time.UnixMilli(1000)) || first.Body != "hi" {
		t.Errorf("message = %+v", first)
	}
	hidden := one[connector.MessageReceived](t, s.line(t, from(carol, `{"timestamp":1001,"message":"hi"}`)))
	if hidden.Sender.Address != carol || hidden.Sender.Phone != "" || hidden.Sender.Name != "Carol" {
		t.Errorf("a person without a number = %+v", hidden.Sender)
	}
	if e := one[connector.MessageReceived](t, s.line(t, from(stranger, `{"timestamp":1002,"message":"hi"}`))); e.Sender.Name != "Signal user" {
		t.Errorf("an unknown person = %+v", e.Sender)
	}
	if id, err := s.OpenDirect(t.Context(), "+33600000001"); err != nil || id != alice || f.params("getUserStatus") != nil {
		t.Errorf("a known number = %q, %v", id, err)
	}
	if c, err := s.FindNumber(t.Context(), "+33600000001"); err != nil || c.Name != "Alice" || c.Address != "+33600000001" || c.Phone != "+33600000001" {
		t.Errorf("the person of a number = %+v, %v", c, err)
	}

	// Signal counts the smiley as two units.
	in := one[connector.MessageReceived](t, s.line(t, from(carol, `{"timestamp":1003,"message":"😀 \ufffc and \ufffc",
		"mentions":[{"uuid":"`+alice+`","start":3,"length":1},{"uuid":"`+me+`","start":9,"length":1},{"uuid":"x","start":90,"length":1}],
		"quote":{"id":1000,"authorUuid":"`+alice+`","text":"hi"},`+inGroup+`}`)))
	if in.Conversation.Title != "Climbing" || len(in.Conversation.Members) != 2 || in.Body != "😀 @Alice and @Signal user" || !in.Mentioned || in.ReplyTo != first.ExternalID ||
		len(in.Mentions) != 2 || in.Mentions[0].Address != "+33600000001" || !in.Mentions[1].Owner || in.Mentions[1].Start != 14 {
		t.Errorf("group = %+v", in)
	}
	if *in.Quote != (connector.Quote{Body: "hi", Author: "Alice"}) {
		t.Errorf("quote = %+v", in.Quote)
	}
	in = one[connector.MessageReceived](t, s.line(t, from(alice, `{"timestamp":1004,"message":"yes","quote":{"id":9,"authorUuid":"`+me+`"},"groupInfo":{"groupId":"other"}}`)))
	// A group that Signal cannot describe has no member list. A list with only
	// the author makes the hub remove all the other members of a known group.
	if in.Conversation.Title != "Signal group" || len(in.Conversation.Members) != 0 || in.Sender == nil || !in.Mentioned {
		t.Errorf("an unknown group = %+v", in)
	}
	// The message has the name of a group that Signal does not describe.
	in = one[connector.MessageReceived](t, s.line(t, from(alice, `{"timestamp":1006,"message":"yes","groupInfo":{"groupId":"other","groupName":"Old friends"}}`)))
	if in.Conversation.Title != "Old friends" || len(in.Conversation.Members) != 0 || in.Sender.Name != "Alice" {
		t.Errorf("an unknown group with a name = %+v", in)
	}
	// A change of the group is possibly a new picture.
	f.timer = 3600
	changed := s.line(t, from(alice, `{"timestamp":1005,"groupInfo":{"groupId":"R3JvdXA=","type":"UPDATE"}}`))
	if want := []connector.Event{
		connector.PhotoChanged{ConversationID: group}, connector.TimerChanged{ConversationID: group, Timer: time.Hour, At: time.UnixMilli(1005)},
	}; !slices.Equal(changed, want) || len(s.groups) != 0 {
		t.Errorf("a change of the group = %+v, %v", changed, s.groups)
	}

	for body, message := range map[string]string{
		"[Contact: Bob B]":                                `{"contacts":[{"name":{"given":"Bob","family":"B"}}]}`,
		"[Poll in Signal: When?]":                         `{"pollCreate":{"question":"When?"}}`,
		"[Payment in Signal]":                             `{"payment":{}}`,
		"[Open Signal on the phone to see this one time]": `{"viewOnce":true,"attachments":[{"id":"a"}]}`,
	} {
		if e := one[connector.MessageReceived](t, s.line(t, from(alice, message))); e.Body != body || e.Files != nil {
			t.Errorf("message = %q %v, want %q", e.Body, e.Files, body)
		}
	}
	for name, text := range map[string]string{
		"no author":          `{"dataMessage":{"message":"x"}}`,
		"a delivery":         `{"sourceUuid":"` + alice + `","receiptMessage":{"isDelivery":true,"timestamps":[1]}}`,
		"an unknown receipt": `{"sourceUuid":"` + alice + `","receiptMessage":{"isRead":true,"timestamps":[1]}}`,
		"an old signal":      `{"sourceUuid":"` + alice + `","timestamp":1,"typingMessage":{"action":"STARTED"}}`,
		"an empty edit":      `{"sourceUuid":"` + alice + `","editMessage":{}}`,
		"a call":             `{"sourceUuid":"` + alice + `","callMessage":{}}`,
	} {
		if got := s.line(t, text); len(got) != 0 {
			t.Errorf("%s = %+v", name, got)
		}
	}
	now := fmt.Sprint(time.Now().UnixMilli())
	for chat, info := range map[string]string{alice: "", group: `,"groupId":"R3JvdXA="`} {
		e := one[connector.Typing](t, s.line(t, `{"sourceUuid":"`+alice+`","timestamp":`+now+`,"typingMessage":{"action":"STARTED"`+info+`}}`))
		if e.ConversationID != chat || e.From.Name != "Alice" {
			t.Errorf("typing = %+v", e)
		}
	}
}

func TestChanges(t *testing.T) {
	t.Parallel()
	s, _ := connected(t)
	s.line(t, from(alice, `{"timestamp":1000,"message":"helo"}`))
	edit := `{"sourceUuid":"` + alice + `","editMessage":{"targetSentTimestamp":%d,"dataMessage":{"timestamp":%d,"message":"hello"}}}`
	// The second edit names the first one, and still changes the same message.
	for i, text := range []string{fmt.Sprintf(edit, 1000, 1001), fmt.Sprintf(edit, 1001, 1002)} {
		if e := one[connector.MessageEdited](t, s.line(t, text)); e.ExternalID != "1000/"+alice || e.Body != "hello" || e.ConversationID != alice {
			t.Errorf("edit %d = %+v", i, e)
		}
	}
	r := one[connector.ReactionChanged](t, s.line(t, from(alice, `{"timestamp":1003,"reaction":{"emoji":"👍","targetAuthorUuid":"`+alice+`","targetSentTimestamp":1002}}`)))
	if r.ExternalID != "1000/"+alice || r.From.Name != "Alice" || r.Removed || r.Emoji != "👍" {
		t.Errorf("reaction = %+v", r)
	}
	if e := one[connector.MessageDeleted](t, s.line(t, from(alice, `{"timestamp":1004,"remoteDelete":{"targetTimestamp":1001}}`))); e.ExternalID != "1000/"+alice {
		t.Errorf("deletion = %+v", e)
	}
	if e := one[connector.MessageDeleted](t, s.line(t, from(alice, `{"timestamp":1005,"adminDelete":{"targetTimestamp":7,"targetAuthorUuid":"`+carol+`"},`+inGroup+`}`))); e.ExternalID != "7/"+carol || e.ConversationID != group {
		t.Errorf("deletion of an administrator = %+v", e)
	}
}

func TestOtherDevices(t *testing.T) {
	t.Parallel()
	s, _ := connected(t)
	sync := func(text string) []connector.Event {
		return s.line(t, `{"sourceUuid":"`+me+`","timestamp":2000,"syncMessage":`+text+`}`)
	}
	sent := one[connector.MessageReceived](t, sync(`{"sentMessage":{"destinationUuid":"`+alice+`","destinationNumber":"+33600000001","timestamp":1500,"message":"from the phone"}}`))
	if sent.Sender != nil || sent.Conversation.ID != alice || sent.Conversation.Peer.Name != "Alice" || sent.ExternalID != "1500/"+me || sent.Body != "from the phone" {
		t.Errorf("sent = %+v", sent)
	}
	if e := one[connector.MessageReceived](t, sync(`{"sentMessage":{"timestamp":1501,"message":"all",`+inGroup+`}}`)); e.Conversation.ID != group || e.Sender != nil || e.Mentioned {
		t.Errorf("sent to a group = %+v", e)
	}
	if e := one[connector.MessageReceived](t, sync(`{"sentMessage":{"destinationUuid":"`+me+`","timestamp":1502,"message":"milk"}}`)); e.Conversation.Peer.Name != "Note to Self" {
		t.Errorf("a note = %+v", e)
	}
	if e := one[connector.MessageEdited](t, sync(`{"sentMessage":{"destinationUuid":"`+alice+`","editMessage":{"targetSentTimestamp":1500,"dataMessage":{"timestamp":1503,"message":"new"}}}}`)); e.ExternalID != "1500/"+me || e.ConversationID != alice {
		t.Errorf("edit = %+v", e)
	}
	s.line(t, from(alice, `{"timestamp":1600,"message":"a"}`))
	s.line(t, from(alice, `{"timestamp":1601,"message":"b"}`))
	read := one[connector.MessagesRead](t, sync(`{"readMessages":[{"senderUuid":"`+alice+`","timestamp":1601},{"senderUuid":"`+alice+`","timestamp":1600}]}`))
	if !read.ByOwner || read.ExternalID != "1601/"+alice || !read.At.Equal(time.UnixMilli(2000)) {
		t.Errorf("read = %+v", read)
	}
	if left, err := s.store.unseen(t.Context(), alice, time.Now()); err != nil || len(left) != 0 {
		t.Errorf("unseen = %v, %v", left, err)
	}
	if read = one[connector.MessagesRead](t, s.line(t, `{"sourceUuid":"`+alice+`","receiptMessage":{"when":3000,"isRead":true,"timestamps":[1500]}}`)); read.ByOwner || read.ConversationID != alice || read.ExternalID != "1500/"+me {
		t.Errorf("read by the other person = %+v", read)
	}
	if read.From.Name != "Alice" {
		t.Errorf("the reader is %+v", read.From)
	}
	arrival := `{"sourceUuid":"` + alice + `","receiptMessage":{"when":2500,"%s":true,"timestamps":[1500,1]}}`
	if e := one[connector.MessagesArrived](t, s.line(t, fmt.Sprintf(arrival, "isDelivery"))); e.ConversationID != alice || e.ExternalID != "1500/"+me || !e.Only || e.From.Name != "Alice" || !e.At.Equal(time.UnixMilli(2500)) {
		t.Errorf("arrived = %+v", e)
	}
	if got := s.line(t, fmt.Sprintf(arrival, "isViewed")); len(got) != 0 {
		t.Errorf("a viewed photo = %+v", got)
	}
	if got := sync(`{"type":"CONTACTS_SYNC"}`); len(got) != 0 || len(s.people) != 0 {
		t.Errorf("contacts = %v, %v", got, s.people)
	}
}

func TestSending(t *testing.T) {
	t.Parallel()
	s, f := connected(t)
	ctx := t.Context()
	s.line(t, from(alice, `{"timestamp":1000,"message":"question",`+inGroup+`}`))
	s.line(t, from(carol, `{"timestamp":1001,"message":"b",`+inGroup+`}`))
	s.line(t, from(alice, `{"timestamp":1002,"message":"c",`+inGroup+`}`))
	id, err := s.Send(ctx, connector.Outgoing{Ref: "r", ConversationID: group, Body: "@Al answer", ReplyTo: "1000/" + alice, Mentions: []connector.Mention{
		{Part: core.Part{Length: 3}, Address: "+33600000001"},
	}, Files: []connector.File{
		{Name: "a b;c.ogg", MediaType: "audio/ogg; codecs=opus", Data: []byte("data"), Voice: true}, {Name: "x", Data: []byte("data")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := f.params("send")
	if fmt.Sprint(p["groupId"]) != "[R3JvdXA=]" || p["quoteAuthor"] != alice || p["quoteTimestamp"] != 1000.0 || p["quoteMessage"] != "question" || p["voiceNote"] != true ||
		fmt.Sprint(p["mention"]) != "[0:3:+33600000001]" ||
		fmt.Sprint(p["attachment"]) != "[data:audio/ogg;filename=a+b%3Bc.ogg;base64,ZGF0YQ== data:application/octet-stream;filename=x;base64,ZGF0YQ==]" {
		t.Errorf("send = %v", p)
	}
	if id != idOf(me, int64(p["timestamp"].(float64))) {
		t.Errorf("ID = %s, want the time %v", id, p["timestamp"])
	}
	if again, err := s.Send(ctx, connector.Outgoing{ConversationID: alice, Body: "x"}); err != nil || again == id {
		t.Errorf("second ID = %s, %v", again, err)
	}
	if err := s.MarkRead(ctx, group, "1001/"+carol); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRead(ctx, group, "1002/"+alice); err != nil {
		t.Fatal(err)
	}
	if p := f.params("sendReceipt"); p["recipient"] != alice || fmt.Sprint(p["targetTimestamp"]) != "[1002]" || p["type"] != "read" {
		t.Errorf("receipt = %v", p)
	}
	if err := s.React(ctx, connector.Reaction{ConversationID: alice, ExternalID: "1000/" + alice, Emoji: "👍", Remove: true}); err != nil {
		t.Fatal(err)
	}
	if p := f.params("sendReaction"); p["remove"] != true || p["targetAuthor"] != alice || p["targetTimestamp"] != 1000.0 || fmt.Sprint(p["recipient"]) != "["+alice+"]" {
		t.Errorf("reaction = %v", p)
	}
	// The second change names the first one, and the event has the first ID.
	_, first, _ := parseID(id)
	for i, want := range []float64{float64(first), 0} {
		change := connector.Edit{ConversationID: group, ExternalID: id, Body: "@Al new", Mentions: []connector.Mention{{Part: core.Part{Length: 3}, Address: "+33600000001"}}}
		if i > 0 {
			want = f.params("send")["timestamp"].(float64)
		}
		if err := s.Edit(ctx, change); err != nil {
			t.Fatal(err)
		}
		if p := f.params("send"); p["editTimestamp"] != want || p["message"] != "@Al new" || fmt.Sprint(p["mention"]) != "[0:3:+33600000001]" {
			t.Errorf("edit %d = %v, want the time %v", i, p, want)
		}
	}
	if err := s.Delete(ctx, group, id); err != nil {
		t.Fatal(err)
	}
	if p := f.params("remoteDelete"); p["targetTimestamp"] != float64(first) || fmt.Sprint(p["groupId"]) != "[R3JvdXA=]" {
		t.Errorf("deletion = %v", p)
	}
	if _, err := s.CreateGroup(ctx, strings.Repeat("é", 40), []string{carol, "+33600000001"}); err != nil {
		t.Fatal(err)
	}
	if p := f.params("updateGroup"); p["name"] != strings.Repeat("é", 32) || fmt.Sprint(p["member"]) != "["+carol+" "+alice+"]" {
		t.Errorf("group = %v", p)
	}

	files := one[connector.MessageReceived](t, s.line(t, from(alice, `{"timestamp":1100,"sticker":{"packId":"ab","stickerId":3},"attachments":[
		{"contentType":"image/jpeg","id":"1.jpg","size":4},{"contentType":"audio/ogg; x","id":"2","isVoiceNote":true},{"contentType":"","filename":"a.pdf","id":"3"},{"contentType":"text/plain","id":"4"}]}`))).Files
	var names []string
	for _, file := range files {
		data, err := s.Download(ctx, file.Remote)
		names = append(names, fmt.Sprint(file.Name, " ", file.Voice, " ", string(data), " ", err))
	}
	want := "picture.jpeg false getAttachment 1.jpg <nil> <nil> <nil>|sound.ogg true getAttachment 2 <nil> <nil> <nil>|a.pdf false getAttachment 3 <nil> <nil> <nil>|" +
		"file.plain false getAttachment 4 <nil> <nil> <nil>|sticker.webp false getSticker <nil> ab 3 <nil>"
	if got := strings.Join(names, "|"); got != want {
		t.Errorf("files = %s\nwant    %s", got, want)
	}
}

func second[T any](_ T, err error) error { return err }

func TestProblems(t *testing.T) {
	t.Parallel()
	s, f := connected(t)
	ctx := t.Context()
	s.line(t, from(alice, `{"timestamp":1000,"message":"x"}`))
	for name, err := range map[string]error{
		"a wrong question": second(s.Send(ctx, connector.Outgoing{ConversationID: alice, ReplyTo: "none"})),
		"a wrong message":  s.React(ctx, connector.Reaction{ConversationID: alice, ExternalID: "1000"}),
		"a wrong edit":     s.Edit(ctx, connector.Edit{ConversationID: alice, ExternalID: "x"}),
		"a wrong deletion": s.Delete(ctx, alice, "x"),
		"a wrong receipt":  s.MarkRead(ctx, alice, "x/y"),
		"no Signal":        second(s.OpenDirect(ctx, "+1")),
		"no number":        second(s.FindNumber(ctx, "+1")),
		"a wrong member":   second(s.CreateGroup(ctx, "x", []string{"+1"})),
		"no answer":        second(s.CreateGroup(ctx, "unknown", nil)),
	} {
		if err == nil {
			t.Errorf("%s works", name)
		}
	}
	boom := errors.New("boom")
	for _, method := range []string{"send", "remoteDelete", "sendReaction", "sendReceipt", "getUserStatus", "listDevices"} {
		f.fail[method] = boom
	}
	for name, err := range map[string]error{
		"send":    second(s.Send(ctx, connector.Outgoing{ConversationID: alice, Body: "x"})),
		"react":   s.React(ctx, connector.Reaction{ConversationID: alice, ExternalID: "1000/" + alice}),
		"edit":    s.Edit(ctx, connector.Edit{ConversationID: alice, ExternalID: "1/" + me}),
		"delete":  s.Delete(ctx, alice, "1/"+me),
		"receipt": s.MarkRead(ctx, alice, "1000/"+alice),
		"direct":  second(s.OpenDirect(ctx, "+1")),
		"run":     s.Run(ctx, nil),
	} {
		if !errors.Is(err, boom) {
			t.Errorf("%s = %v", name, err)
		}
	}
	// A message that failed does not come back as a sent one.
	if len(s.echoes) != 0 {
		t.Errorf("echoes = %v", s.echoes)
	}
	for want, r := range map[string]sendResult{
		"a proof": {Type: "RATE_LIMIT_FAILURE", Token: "x"}, "does not use": {Type: "UNREGISTERED_FAILURE"}, "too many": {Type: "RATE_LIMIT_FAILURE"},
		"did not reach": {Type: "NETWORK_FAILURE"}, "Signal: text": {Type: "IDENTITY_FAILURE"},
	} {
		p := &problem{Message: "text"}
		p.Data.Response.Results = []sendResult{{Type: "SUCCESS"}, r}
		if !strings.Contains(p.Error(), want) {
			t.Errorf("%+v = %q, want %q", r, p, want)
		}
	}
	if err := s.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"a message without the database": second(s.Send(ctx, connector.Outgoing{ConversationID: alice, Body: "x"})),
		"a receipt without the database": s.MarkRead(ctx, alice, "1000/"+alice),
	} {
		if err == nil {
			t.Errorf("%s works", name)
		}
	}
	delete(f.fail, "send")
	if err := s.Edit(ctx, connector.Edit{ConversationID: alice, ExternalID: "1/" + me}); err == nil {
		t.Error("an edit without the database works")
	}
	delete(f.fail, "listDevices")
	if err := s.Run(ctx, func(context.Context, connector.Event) error { return nil }); err == nil {
		t.Error("Run without the database works")
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	s.set(nil)
	if err := s.Typing(stopped, alice); !errors.Is(err, context.Canceled) {
		t.Errorf("typing = %v", err)
	}
}

// drivers returns a driver whose signal-cli is this test program.
func drivers(t *testing.T, scenario string) *driver {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d := &driver{program: self, data: t.TempDir()}
	play(t, d, scenario)
	return d
}

func play(t *testing.T, d *driver, scenario string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d.data, "scenario"), []byte(scenario), 0o600); err != nil {
		t.Fatal(err)
	}
}

// connect runs a login to its end, and returns the codes that it showed.
func connect(t *testing.T, d *driver) (done connector.Step, codes []string, err error) {
	t.Helper()
	p, err := d.Start(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for {
		if done, err = p.Next(t.Context(), done); err != nil || done.Kind == connector.StepDone {
			return done, codes, err
		}
		codes = append(codes, done.Text)
	}
}

func TestLogin(t *testing.T) {
	t.Parallel()
	for scenario, want := range map[string]string{
		"": "+33700000000", "second": "+33700000000", "no number": me, "slow": "no phone", "full": "device limit", "no java": "Java 25", "noise": "not valid",
	} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			d := drivers(t, scenario)
			step, codes, err := connect(t, d)
			left, _ := filepath.Glob(filepath.Join(d.data, "link-*"))
			if len(left) != 0 {
				t.Errorf("the login leaves %v", left)
			}
			if err != nil {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %v, want %q", err, want)
				}
				return
			}
			if step.Address != want || len(codes) == 0 && scenario == "second" {
				t.Errorf("step = %+v after %q", step, codes)
			}
			var l login
			if err := json.Unmarshal(step.Login, &l); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(filepath.Join(d.data, l.Folder))
			if err != nil || info.Mode().Perm() != 0o700 {
				t.Errorf("folder = %v, %v", info, err)
			}
		})
	}
}

func TestDriver(t *testing.T) {
	t.Parallel()
	d := drivers(t, "events")
	if d.Network() != "signal" || d.Form().Action != "" {
		t.Error("driver")
	}
	old, _, err := connect(t, d)
	if err != nil {
		t.Fatal(err)
	}
	step, _, err := connect(t, d)
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.Open(step.Login, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.(*signal).store.db.Close() })
	// Another user can have the same account, so the first login still works.
	first, err := d.Open(old.Login, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = first.(*signal).store.db.Close()
	if err := d.Forget(old.Login); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Open(old.Login, nil); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("the keys of the old device = %v", err)
	}

	var got []string
	run := func(until string) error {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		return c.Run(ctx, func(_ context.Context, e connector.Event) error {
			m, ok := e.(connector.MessageReceived)
			if ok {
				got = append(got, m.Body)
			}
			if m.Body == until {
				stop()
			}
			return nil
		})
	}
	if err := run("first"); !errors.Is(err, context.Canceled) {
		t.Errorf("run = %v", err)
	}
	// This event arrived after the end of the first run.
	if err := run("last"); !errors.Is(err, context.Canceled) {
		t.Errorf("run = %v", err)
	}
	if !slices.Contains(got, "last") {
		t.Errorf("events = %q", got)
	}

	play(t, d, "crash")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- c.Run(ctx, func(context.Context, connector.Event) error { return nil }) }()
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: alice, Body: "x"}); err == nil || !strings.Contains(err.Error(), "out of memory") {
		t.Errorf("send = %v", err)
	}
	if err := <-ended; err == nil || !strings.Contains(err.Error(), "signal-cli stopped") {
		t.Errorf("run = %v", err)
	}
	play(t, d, "removed")
	if err := run(""); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a removed device = %v", err)
	}

	if err := d.Forget(step.Login); err != nil {
		t.Fatal(err)
	}
	if left, err := filepath.Glob(filepath.Join(d.data, me+"*")); err != nil || len(left) != 0 {
		t.Errorf("the keys are still here: %v, %v", left, err)
	}
	for _, wrong := range []string{"[", `{"Account":""}`, `{"Account":".."}`, `{"Account":"` + me + `"}`, `{"Account":"` + me + `","Folder":"` + me + `-/../.."}`} {
		if d.Forget(json.RawMessage(wrong)) == nil {
			t.Errorf("forget %s works", wrong)
		}
	}
	if _, err := d.Open(json.RawMessage("["), nil); err == nil {
		t.Error("a wrong login opens")
	}
	if _, err := os.Stat(d.data); err != nil {
		t.Error(err)
	}
}

func TestInstallation(t *testing.T) {
	t.Parallel()
	d := &driver{program: filepath.Join(t.TempDir(), "signal-cli"), data: t.TempDir()}
	if _, _, err := connect(t, d); err == nil || !strings.Contains(err.Error(), "make run") {
		t.Errorf("login = %v", err)
	}
	d.data = filepath.Join(d.data, "missing")
	if _, _, err := connect(t, d); err == nil {
		t.Error("a login without a folder works")
	}
}

// An event that signal-cli could not read must not stop the next ones.
func TestInbox(t *testing.T) {
	t.Parallel()
	s, _ := connected(t)
	for _, line := range []string{"[", `{"exception":{"type":"InvalidMessageException"},"envelope":{"sourceUuid":"` + alice + `"}}`, `{"envelope":` + from(alice, `{"timestamp":1,"message":"good"}`) + `}`} {
		if err := s.store.keep([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	var got []connector.Event
	for more := true; more; {
		var err error
		if more, err = s.deliver(t.Context(), func(_ context.Context, e connector.Event) error { got = append(got, e); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if e := one[connector.MessageReceived](t, got); e.Body != "good" {
		t.Errorf("events = %+v", got)
	}
}

// The hub closes the input, and the program ends.
func TestServe(t *testing.T) {
	t.Setenv(bridge.DataVariable, t.TempDir())
	var out strings.Builder
	if err := serve(t.Context(), strings.NewReader(""), io.Writer(&out)); err != nil || out.Len() != 0 {
		t.Errorf("serve = %v, %q", err, out.String())
	}
}

func TestChangeGroup(t *testing.T) {
	t.Parallel()
	s, f := connected(t)
	const group = groupPrefix + "R3JvdXA="
	for _, tt := range []struct {
		change     connector.GroupChange
		method     string
		key, value string
	}{
		{connector.GroupChange{Rename: strings.Repeat("é", 40)}, "updateGroup", "name", strings.Repeat("é", 32)},
		{connector.GroupChange{Add: "+33600000001"}, "updateGroup", "member", "[" + alice + "]"},
		{connector.GroupChange{Remove: carol}, "updateGroup", "removeMember", "[" + carol + "]"},
		{connector.GroupChange{Leave: true}, "quitGroup", "member", "<nil>"},
	} {
		tt.change.ConversationID = group
		if err := s.ChangeGroup(t.Context(), tt.change); err != nil {
			t.Error(err)
		}
		if p := f.params(tt.method); fmt.Sprint(p[tt.key]) != tt.value || p["groupId"] != "R3JvdXA=" {
			t.Errorf("%s = %v", tt.method, p)
		}
	}
	if err := s.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: group, Add: "+1"}); err == nil {
		t.Error("a person without Signal is in the group")
	}
}
