package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/mautrix-gvoice/pkg/libgv"
	"go.mau.fi/mautrix-gvoice/pkg/libgv/gvproto"
	"go.mau.fi/util/pblite"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

const (
	alice   = "+12025550101"
	bob     = "+12025550102"
	own     = "+12025550100"
	picture = "https://lh3.googleusercontent.com/alice"
)

// google is a simulation of the servers of Google, with the same protocol.
type google struct {
	mu       sync.Mutex
	threads  []*gvproto.Thread // The newest first.
	pages    map[string][]*gvproto.Thread
	account  *gvproto.Account
	fail     map[string]int // The status for the end of a path.
	refusal  string         // The body of a refusal.
	break_   bool           // The next message arrives, and its answer does not.
	sends    []*gvproto.ReqSendSMS
	read     []string
	requests []string
	news     chan string
}

var servers sync.Map // A simulated Google for each SID.

type router struct{}

func (router) RoundTrip(r *http.Request) (*http.Response, error) {
	sid, err := r.Cookie("SID")
	if err != nil { // Only a photo needs no session.
		w := httptest.NewRecorder()
		if r.URL.String() != picture {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = w.WriteString("jpeg")
		return w.Result(), nil
	}
	g, ok := servers.Load(sid.Value)
	if !ok {
		return nil, fmt.Errorf("no simulated Google for %s", r.URL)
	}
	return g.(*google).answer(r)
}

// No test speaks to Google. The library has no option for its second client.
func TestMain(m *testing.M) {
	http.DefaultTransport = router{}
	os.Exit(m.Run())
}

func start(t *testing.T) (*google, *gvoice) {
	t.Helper()
	g := &google{account: &gvproto.Account{PrimaryDestinationID: own}, fail: map[string]int{}, pages: map[string][]*gvproto.Thread{}, news: make(chan string, 16)}
	servers.Store(t.Name(), g)
	t.Cleanup(func() { servers.Delete(t.Name()) })
	c, err := driver{}.Open(json.RawMessage(`{"SID":"`+t.Name()+`","SAPISID":"s"}`), func(json.RawMessage) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return g, c.(*gvoice)
}

func (g *google) set(change func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	change()
}

// signal tells the page that something is new. The text is what the page gets.
func (g *google) signal(text string) {
	data, err := pblite.Marshal(&gvproto.WebChannelEvent{ArrayID: 1, DataWrapper: []*gvproto.WebChannelEventDataWrapper{{Data: []*gvproto.WebChannelEventData{{
		EventSource: "1", Event: &gvproto.Event{Sub2: &gvproto.EventSub2{Data: []*gvproto.EventSub2Data{{UnknownBytes: []byte(text)}}}},
	}}}}})
	if err != nil {
		panic(err)
	}
	g.news <- "[" + string(data) + "]"
}

func chunk(s string) string { return strconv.Itoa(len(s)) + "\n" + s }

func (g *google) answer(r *http.Request) (*http.Response, error) {
	path := r.URL.Host + r.URL.Path
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = append(g.requests, path)
	w := httptest.NewRecorder()
	for end, status := range g.fail {
		if strings.HasSuffix(path, end) {
			w.WriteHeader(status)
			_, _ = w.WriteString(g.refusal)
			return w.Result(), nil
		}
	}
	reply := func(m proto.Message) (*http.Response, error) {
		data, err := proto.Marshal(m)
		w.Header().Set("Content-Type", libgv.ContentTypeProtobuf)
		_, _ = w.Write(data)
		return w.Result(), err
	}
	switch "https://" + path {
	case libgv.EndpointGetAccount:
		return reply(&gvproto.RespGetAccount{Account: g.account})
	case libgv.EndpointRotateCookies:
		http.SetCookie(w, &http.Cookie{Name: "__Secure-1PSIDTS", Value: "new"})
		return w.Result(), nil
	case libgv.EndpointRealtimeChooseServer:
		return reply(&gvproto.RespChooseServer{GSessionID: "g"})
	case libgv.EndpointRealtimeChannel:
		if r.Method == http.MethodPost {
			return reply(&gvproto.RespCreateChannel{Data: &gvproto.WebChannelSessionData{Session: &gvproto.WebChannelSession{SessionID: "s"}}})
		}
		out, in := io.Pipe()
		go func() {
			for {
				select {
				case <-r.Context().Done():
					_ = in.CloseWithError(r.Context().Err())
					return
				case e := <-g.news:
					_, _ = io.WriteString(in, chunk(e))
				}
			}
		}()
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: out, Request: r}, nil
	case libgv.EndpointListThreads:
		q := read[*gvproto.ReqListThreads](r)
		res := &gvproto.RespListThreads{Threads: g.threads}
		if q.GetPaginationToken() != "" {
			res.Threads = g.pages[q.GetPaginationToken()]
		} else if len(g.pages) > 0 {
			res.PaginationToken = "2"
		}
		return reply(res)
	case libgv.EndpointGetThread:
		q := read[*gvproto.ReqGetThread](r)
		for _, t := range g.threads {
			if t.GetID() == q.GetThreadID() {
				return reply(&gvproto.RespGetThread{Thread: cut(t, q.GetPaginationToken())})
			}
		}
		w.WriteHeader(http.StatusNotFound)
		return w.Result(), nil
	case libgv.EndpointSendSMS:
		q := read[*gvproto.ReqSendSMS](r)
		g.sends = append(g.sends, q)
		if g.break_ {
			return nil, io.ErrUnexpectedEOF
		}
		m := g.keep(q)
		g.signal("[1]")
		return reply(&gvproto.RespSendSMS{ThreadID: g.threads[0].GetID(), ThreadItemID: m.GetID()})
	case libgv.EndpointUpdateAttributes:
		g.read = append(g.read, read[*gvproto.ReqUpdateAttributes](r).GetAttributes().GetThreadID())
		return reply(&gvproto.RespUpdateAttributes{})
	case libgv.EndpointLookupContacts:
		found := &gvproto.RespLookupContacts_Match{ID: &gvproto.ContactID{Phone: alice}, Autocompletion: &gvproto.PersonWrapper{Person: &gvproto.Person{ContactMethods: []*gvproto.ContactMethod{
			{DisplayInfo: &gvproto.ContactDisplayInfo{Photo: &gvproto.ContactDisplayInfo_Photo{URL: "https://lh3.googleusercontent.com/letter", Type: gvproto.ContactDisplayInfo_Photo_MONOGRAM}}},
			{DisplayInfo: &gvproto.ContactDisplayInfo{Photo: &gvproto.ContactDisplayInfo_Photo{URL: picture, Type: gvproto.ContactDisplayInfo_Photo_USER_SPECIFIED}}},
		}}}}
		return reply(&gvproto.RespLookupContacts{Matches: []*gvproto.RespLookupContacts_Match{found}})
	}
	_, _ = w.WriteString("the content of " + path)
	return w.Result(), nil
}

func read[M proto.Message](r *http.Request) M {
	var m M
	m = m.ProtoReflect().New().Interface().(M)
	data, _ := io.ReadAll(r.Body)
	if err := pblite.Unmarshal(data, m); err != nil {
		panic(err)
	}
	return m
}

// cut returns the messages of a thread from before a time.
func cut(t *gvproto.Thread, token string) *gvproto.Thread {
	out := proto.Clone(t).(*gvproto.Thread)
	if out.PaginationToken = ""; token == "" {
		return out
	}
	limit, _ := strconv.ParseInt(token, 10, 64)
	out.Messages = nil
	for _, m := range t.GetMessages() {
		if m.GetTimestamp() <= limit {
			out.Messages = append(out.Messages, m)
		}
	}
	return out
}

// keep stores a sent message in its thread, as Google does.
func (g *google) keep(q *gvproto.ReqSendSMS) *gvproto.Message {
	m := &gvproto.Message{
		ID: fmt.Sprint("sent", len(g.sends)), Timestamp: time.Now().UnixMilli(), Type: gvproto.Message_SMS_OUT, Text: q.GetText(), TransactionID: q.GetTransactionID().GetID(),
	}
	if q.GetMedia() != nil {
		m.MMS = &gvproto.MMSMessage{Text: q.GetText(), Attachments: []*gvproto.Attachment{{MimeType: "image/png", ID: "p1", Status: gvproto.Attachment_AVAILABLE, MediaType: gvproto.Attachment_PHOTO}}}
	}
	for _, t := range g.threads {
		if t.GetID() == q.GetThreadID() {
			t.Messages = append([]*gvproto.Message{m}, t.GetMessages()...)
			return m
		}
	}
	id := "t." + q.GetRecipients()[0]
	if len(q.GetRecipients()) > 1 {
		id = "g.new"
	}
	g.threads = append([]*gvproto.Thread{{ID: id, IsText: true, Read: true, PhoneNumbers: q.GetRecipients(), Messages: []*gvproto.Message{m}}}, g.threads...)
	return m
}

func incoming(id, from, text string, age time.Duration) *gvproto.Message {
	return &gvproto.Message{ID: id, Timestamp: time.Now().Add(-age).UnixMilli(), Type: gvproto.Message_SMS_IN, Text: text, Contact: &gvproto.Contact{PhoneNumber: from}}
}

func texts(messages ...*gvproto.Message) *gvproto.Thread {
	return &gvproto.Thread{ID: "t." + alice, IsText: true, PhoneNumbers: []string{alice}, Contacts: []*gvproto.Contact{{PhoneNumber: alice, Name: "Alice Martin"}}, Messages: messages}
}

func run(t *testing.T, c *gvoice) <-chan connector.Event {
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
	if _, ok := next(t, events).(connector.Connected); !ok {
		t.Fatal("the first event is not Connected")
	}
	return events
}

func next(t *testing.T, events <-chan connector.Event) connector.Event {
	t.Helper()
	select {
	case e := <-events:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
		return nil
	}
}

func message(t *testing.T, events <-chan connector.Event) connector.MessageReceived {
	t.Helper()
	e, ok := next(t, events).(connector.MessageReceived)
	if !ok {
		t.Fatal("this is not a message")
	}
	return e
}

// noFiles is for the contract, because Google Voice gives no name for a file.
// TestPicture sends one.
type noFiles struct{ *gvoice }

func (n noFiles) Capabilities() connector.Capabilities {
	c := n.gvoice.Capabilities()
	c.Files = false
	return c
}

func TestContract(t *testing.T) {
	t.Parallel()
	_, c := start(t)
	contracttest.Run(t, noFiles{c}, alice)
}

func TestReads(t *testing.T) {
	t.Parallel()
	g, c := start(t)
	first := texts(incoming("2", alice, "two", time.Minute), incoming("1", alice, "one", time.Hour), incoming("0", alice, "too old", 60*24*time.Hour))
	g.threads = []*gvproto.Thread{
		first,
		{ID: "g.Group Message.1", IsText: true, Read: true, PhoneNumbers: []string{bob, alice, "Group Message.1"}, Contacts: []*gvproto.Contact{{PhoneNumber: bob, Name: "Bob"}}, Messages: []*gvproto.Message{
			{ID: "3", Timestamp: time.Now().UnixMilli(), Type: gvproto.Message_SMS_IN, MMS: &gvproto.MMSMessage{SenderPhoneNumber: bob, Subject: "Trip", Text: "to all\n"}},
		}},
		{ID: "empty"},
	}
	events := run(t, c)
	for _, want := range []string{"one", "two"} {
		if m := message(t, events); m.Body != want || m.Seen || m.Conversation.ID != alice || m.Conversation.Peer.Name != "Alice Martin" || m.Sender.Phone != alice {
			t.Errorf("message = %+v, want %q", m, want)
		}
	}
	if m := message(t, events); m.Body != "Trip\nto all" || !m.Seen || m.Conversation.ID != alice+","+bob || m.Conversation.Peer != nil || m.Conversation.Title != "Bob, "+alice || m.Sender.Name != "Bob" {
		t.Errorf("group message = %+v", m)
	}

	// The owner answers and reads on the website.
	g.set(func() {
		first.Read = true
		first.Messages = append([]*gvproto.Message{{ID: "4", Timestamp: time.Now().UnixMilli(), Type: gvproto.Message_SMS_OUT, Text: "mine"}}, first.GetMessages()...)
	})
	g.signal("") // Nothing is new.
	g.signal("[1]")
	if m := message(t, events); m.Body != "mine" || m.Sender != nil {
		t.Errorf("own message = %+v", m)
	}
	if e, ok := next(t, events).(connector.MessagesRead); !ok || !e.ByOwner || e.ExternalID != "4" || e.ConversationID != alice {
		t.Errorf("read = %+v", e)
	}
}

func TestCallsAreInTheChatOfThePerson(t *testing.T) {
	t.Parallel()
	g, c := start(t)
	call := func(id string, kind gvproto.Message_Type) *gvproto.Thread {
		return &gvproto.Thread{ID: id, PhoneNumbers: []string{alice}, Messages: []*gvproto.Message{{ID: id, Timestamp: time.Now().UnixMilli(), Type: kind, DurationSeconds: 12}}}
	}
	mail := call("v", gvproto.Message_VOICEMAIL)
	mail.Messages[0].Transcript = &gvproto.Message_Transcript{Tokens: []*gvproto.Message_TranscriptToken{{Text: []byte("Call")}, {Text: []byte("me")}}}
	hidden := call("h", gvproto.Message_MISSED_CALL)
	hidden.PhoneNumbers = nil
	g.threads = []*gvproto.Thread{
		mail, call("m", gvproto.Message_MISSED_CALL), call("c", gvproto.Message_OUTGOING_CALL_CANCELLED), call("i", gvproto.Message_INCOMING_CALL), call("x", 99), hidden,
	}
	events := run(t, c)
	m := message(t, events)
	if m.Body != "[Voicemail] Call me" || m.Conversation.ID != alice || len(m.Files) != 1 || !m.Files[0].Voice || m.Files[0].Duration != 12*time.Second {
		t.Errorf("voicemail = %+v", m)
	}
	if data, err := c.Download(t.Context(), m.Files[0].Remote); err != nil || string(data) != "the content of voice.google.com/u/0/a/v/v" {
		t.Errorf("sound = %q, %v", data, err)
	}
	for _, want := range []string{"[Missed call]", "[Call without an answer]", "[Call]", "[This message is only in Google Voice]"} {
		if m := message(t, events); m.Body != want || m.Conversation.ID != alice {
			t.Errorf("call = %+v, want %q", m, want)
		}
	}
	if m := message(t, events); m.Conversation.ID != "Unknown" || m.Sender.Address != "Unknown" {
		t.Errorf("a hidden number = %+v", m)
	}
	// One read in Tutti is for all the calls and the texts of the person.
	if err := c.MarkRead(t.Context(), alice, ""); err != nil || len(g.read) != 5 {
		t.Errorf("read = %v, %v", g.read, err)
	}
	if err := c.MarkRead(t.Context(), alice, ""); err != nil || len(g.read) != 5 {
		t.Errorf("read again = %v, %v", g.read, err)
	}
}

func TestReadsMoreAfterAPause(t *testing.T) {
	pageWait = 0
	g, c := start(t)
	long := texts(incoming("3", alice, "three", time.Minute))
	long.PaginationToken = "more" // The list has only the end of the thread.
	g.threads = []*gvproto.Thread{long}
	g.pages = map[string][]*gvproto.Thread{"2": {{ID: "t." + bob, IsText: true, PhoneNumbers: []string{bob}, Messages: []*gvproto.Message{incoming("9", bob, "page two", time.Hour)}}}}
	c.ReadBack(90 * 24 * time.Hour)
	events := run(t, c)
	for _, want := range []string{"three", "page two"} {
		if m := message(t, events); m.Body != want {
			t.Errorf("message = %+v, want %q", m, want)
		}
	}
	g.set(func() { g.fail["thread/get"] = http.StatusBadRequest })
	g.set(func() { long.Messages = []*gvproto.Message{incoming("5", alice, "five", 0)} })
	if err := c.read(t.Context(), nil); err == nil {
		t.Error("a part of the messages is missing, without an error")
	}
}

func TestPicture(t *testing.T) {
	t.Parallel()
	g, c := start(t)
	events := run(t, c)
	send := func(files ...connector.File) error {
		_, err := c.Send(t.Context(), connector.Outgoing{Ref: "r", ConversationID: alice, Body: "look", Files: files})
		return err
	}
	good := connector.File{Name: "a.png", MediaType: "image/png", Data: []byte("data")}
	if err := send(good); err != nil {
		t.Fatal(err)
	}
	if q := g.sends[0]; q.GetMedia().GetType() != gvproto.ReqSendSMS_Media_PNG || string(q.GetMedia().GetData()) != "data" || q.GetText() != "look" || q.GetThreadID() != "" || q.GetRecipients()[0] != alice {
		t.Errorf("request = %+v", q)
	}
	m := message(t, events)
	if m.Ref != "r" || m.Body != "look" || len(m.Files) != 1 || m.Files[0].Name != "photo.png" {
		t.Fatalf("echo = %+v", m)
	}
	if data, err := c.Download(t.Context(), m.Files[0].Remote); err != nil || string(data) != "the content of voice.google.com/u/0/a/i/p1" {
		t.Errorf("content = %q, %v", data, err)
	}
	for _, files := range [][]connector.File{{good, good}, {{MediaType: "application/pdf"}}, {{MediaType: "image/png", Data: make([]byte, maxUpload+1)}}} {
		if send(files...) == nil {
			t.Errorf("Tutti sends %d files of %s", len(files), files[0].MediaType)
		}
	}
	if len(g.sends) != 1 {
		t.Errorf("Google got %d messages, not 1", len(g.sends))
	}
}

func TestFiles(t *testing.T) {
	t.Parallel()
	g, c := start(t)
	address := libgv.DownloadURLPrefix + "film"
	text, files := content(&gvproto.Message{MMS: &gvproto.MMSMessage{Attachments: []*gvproto.Attachment{
		{ID: "1", MimeType: "video/3gpp", MediaType: gvproto.Attachment_VIDEO, DownloadURL: address},
		{ID: "2", MimeType: "audio/amr", MediaType: gvproto.Attachment_AUDIO},
		{ID: "3", MimeType: "text/x-vcard", MediaType: gvproto.Attachment_VCARD, Status: gvproto.Attachment_NOT_SUPPORTED},
		{ID: "4"},
		{ID: "5", Status: gvproto.Attachment_NOT_SUPPORTED},
	}}})
	if text != "[A file that Google Voice cannot show]" || len(files) != 4 {
		t.Fatalf("content = %q, %+v", text, files)
	}
	for i, want := range []string{"video.mp4", "sound.mp3", "contact.vcf", "file"} {
		if files[i].Name != want {
			t.Errorf("name = %q, want %q", files[i].Name, want)
		}
	}
	if data, err := c.Download(t.Context(), files[0].Remote); err != nil || string(data) != "the content of voice.usercontent.google.com/film" {
		t.Errorf("film = %q, %v", data, err)
	}
	g.fail["/film"] = http.StatusForbidden // The address is too old.
	if data, err := c.Download(t.Context(), files[0].Remote); err != nil || string(data) != "the content of voice.google.com/u/0/a/vi/1" {
		t.Errorf("old film = %q, %v", data, err)
	}
	if _, err := c.Download(t.Context(), "nothing"); err == nil {
		t.Error("a wrong file works")
	}
}

func TestSendsOnlyOnce(t *testing.T) {
	t.Parallel()
	g, c := start(t)
	send := func() error {
		_, err := c.Send(t.Context(), connector.Outgoing{Ref: "r", ConversationID: alice, Body: "hello"})
		return err
	}
	g.break_ = true
	if err := send(); !errors.Is(err, errLost) || len(g.sends) != 1 {
		t.Errorf("a lost answer = %v, and %d requests", err, len(g.sends))
	}
	g.break_ = false
	count := func() (n int) {
		for _, r := range g.requests {
			if strings.HasSuffix(r, "/sendsms") {
				n++
			}
		}
		return n
	}
	for status, want := range map[int]string{http.StatusBadGateway: errLost.Error(), http.StatusTooManyRequests: "too many messages", http.StatusUnauthorized: "copy the request again", http.StatusBadRequest: "400"} {
		g.requests, g.fail["/sendsms"] = nil, status
		if err := send(); err == nil || !strings.Contains(err.Error(), want) || count() != 1 {
			t.Errorf("status %d = %v, and %d requests", status, err, count())
		}
	}
	delete(g.fail, "/sendsms")
	g.fail["thread/get"] = http.StatusForbidden
	if err := send(); !errors.Is(err, connector.ErrLogin) || len(g.sends) != 1 {
		t.Errorf("no session = %v", err)
	}
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: alice, Body: strings.Repeat("é", maxText+1)}); err == nil {
		t.Error("a text that is too long works")
	}
}

func TestGroup(t *testing.T) {
	t.Parallel()
	g, c := start(t)
	id, err := c.CreateGroup(t.Context(), "Trip", []string{bob, alice, bob})
	if err != nil || id != alice+","+bob {
		t.Fatalf("group = %q, %v", id, err)
	}
	send := func(want string) {
		t.Helper()
		if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: id, Body: "hello"}); err != nil {
			t.Fatal(err)
		}
		if got := g.sends[len(g.sends)-1]; got.GetThreadID() != want || (want == "") != (len(got.GetRecipients()) == 2) {
			t.Errorf("request = %+v, want the thread %q", got, want)
		}
	}
	send("")
	send("g.new")
	c.texts = map[string]string{} // After a start, Tutti finds the group again.
	send("g.new")
	g.threads = nil
	c.texts = map[string]string{}
	g.fail["thread/list"] = http.StatusForbidden
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: id, Body: "hello"}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
	if _, err := c.CreateGroup(t.Context(), "", make([]string, maxGroup+1)); err == nil {
		t.Error("a group that is too large works")
	}
	if _, err := c.CreateGroup(t.Context(), "", []string{alice, "+33600000001"}); err == nil {
		t.Error("a French number works")
	}
}

func TestOnlyNorthAmerica(t *testing.T) {
	t.Parallel()
	_, c := start(t)
	for number, good := range map[string]bool{alice: true, "22000": true, "+33600000001": false} {
		_, open := c.OpenDirect(t.Context(), number)
		_, find := c.FindNumber(t.Context(), number)
		if (open == nil) != good || (find == nil) != good {
			t.Errorf("%s = %v, %v", number, open, find)
		}
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	g, c := start(t)
	third := incoming("3", alice, "three", time.Hour)
	g.threads = []*gvproto.Thread{texts(incoming("4", alice, "four", 0), third, incoming("2", alice, "two", 2*time.Hour), incoming("1", alice, "one", 3*time.Hour))}
	page, err := c.Older(t.Context(), alice, connector.Place{ID: "3", At: timeOf(third)})
	if err != nil || len(page.Events) != 2 || page.Next != nil {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if e := page.Events[0].(connector.MessageReceived); e.Body != "one" || !e.Seen {
		t.Errorf("the oldest = %+v", e)
	}
	if page, err := c.Older(t.Context(), bob, connector.Place{At: time.Now()}); err != nil || len(page.Events) > 0 {
		t.Errorf("a chat without a thread = %+v, %v", page, err)
	}
	g.fail["thread/get"] = http.StatusUnauthorized
	if _, err := c.Older(t.Context(), alice, connector.Place{At: time.Now()}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
	c.texts[alice] = "t." + alice
	if _, err := c.Older(t.Context(), alice, connector.Place{At: time.Now()}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	g, c := start(t)
	p, err := c.Photo(t.Context(), connector.PhotoRequest{Address: alice})
	if err != nil || string(p.Data) != "jpeg" || p.Version != picture {
		t.Errorf("photo = %+v, %v", p, err)
	}
	for _, r := range []connector.PhotoRequest{{Address: alice, Version: picture}, {Address: bob}, {ConversationID: "g"}} {
		if p, err := c.Photo(t.Context(), r); err != nil || len(p.Data) > 0 {
			t.Errorf("%+v = %+v, %v", r, p, err)
		}
	}
	if _, err := c.picture(t.Context(), "https://lh3.googleusercontent.com/nothing"); err == nil {
		t.Error("a missing photo works")
	}
	g.fail["/Lookup"] = http.StatusUnauthorized
	if _, err := c.Photo(t.Context(), connector.PhotoRequest{Address: alice}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
}

func TestSavesTheCookies(t *testing.T) {
	t.Parallel()
	_, c := start(t)
	saved := make(chan string, 1)
	c.save = func(text json.RawMessage) error {
		saved <- string(text)
		return errors.New("no database")
	}
	if err := c.client.RotateCookies(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := c.Run(t.Context(), func(context.Context, connector.Event) error { return nil }); err == nil || err.Error() != "no database" {
		t.Errorf("Run = %v", err)
	}
	if got := <-saved; !strings.Contains(got, `"__Secure-1PSIDTS":"new"`) {
		t.Errorf("saved = %s", got)
	}
}

func TestReadStateThatGoogleRefuses(t *testing.T) {
	t.Parallel()
	g, c := start(t)
	g.threads = []*gvproto.Thread{texts(incoming("1", alice, "one", 0))}
	run(t, c)
	g.set(func() { g.fail["updateattributes"] = http.StatusUnauthorized })
	c.mu.Lock()
	c.threads["t."+alice] = thread{conversation: alice, unread: true}
	c.mu.Unlock()
	if err := c.MarkRead(t.Context(), alice, "1"); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
}

func TestRunStopsInTheMiddle(t *testing.T) {
	t.Parallel()
	for refused, first := range map[string]connector.Event{"the first event": connector.Connected{}, "a message": connector.MessageReceived{}} {
		t.Run(refused, func(t *testing.T) {
			t.Parallel()
			g, c := start(t)
			g.threads = []*gvproto.Thread{texts(incoming("1", alice, "one", 0))}
			ctx, stop := context.WithCancel(t.Context())
			err := c.Run(ctx, func(_ context.Context, e connector.Event) error {
				if fmt.Sprintf("%T", e) != fmt.Sprintf("%T", first) {
					return nil
				}
				stop()
				return errors.New("the hub stops")
			})
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run = %v", err)
			}
			if c.threads["t."+alice].conversation != "" {
				t.Error("the program forgets a message that the hub did not get")
			}
		})
	}
}

func TestRunEnds(t *testing.T) {
	t.Parallel()
	for path, kind := range map[string]error{"account/get": connector.ErrLogin, "/chooseServer": connector.ErrLogin, "thread/list": connector.ErrLogin} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			g, c := start(t)
			g.fail[path] = http.StatusUnauthorized
			if err := c.Run(t.Context(), func(context.Context, connector.Event) error { return nil }); !errors.Is(err, kind) {
				t.Errorf("Run = %v", err)
			}
		})
	}
}

const copied = `curl 'https://voice.google.com/u/0/messages' -H 'accept: */*' -b 'SID=%s; HSID=h; SSID=s; APISID=a; SAPISID=p; OSID=o' --compressed`

func TestLogin(t *testing.T) {
	t.Parallel()
	g, _ := start(t)
	login := func() (connector.Step, error) {
		p, err := driver{}.Start(t.Context(), map[string]string{"request": fmt.Sprintf(copied, t.Name())})
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		return p.Next(t.Context(), connector.Step{})
	}
	step, err := login()
	if err != nil || step.Kind != connector.StepDone || step.Address != own || !strings.Contains(string(step.Login), `"OSID":"o"`) {
		t.Errorf("login = %+v, %v", step, err)
	}
	g.account = &gvproto.Account{Phones: []*gvproto.Phone{{}, {AccountPhone: &gvproto.AccountPhone{Branding: gvproto.AccountPhone_GOOGLE_VOICE, PhoneNumber: &gvproto.PhoneNumber{E164: own}}}}}
	if step, err := login(); err != nil || step.Address != own {
		t.Errorf("login = %+v, %v", step, err)
	}
	g.account = nil
	if _, err := login(); err == nil || !strings.Contains(err.Error(), "no Google Voice number") {
		t.Errorf("no number = %v", err)
	}
	g.fail["account/get"] = http.StatusUnauthorized
	if _, err := login(); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no session = %v", err)
	}
	for _, command := range []string{"", "SID=1", `curl 'https://voice.google.com/' -b 'SID=1'`} {
		if _, err := (driver{}).Start(t.Context(), map[string]string{"request": command}); err == nil {
			t.Errorf("%q works", command)
		}
	}
	if _, err := (driver{}).Open(json.RawMessage(`1`), nil); err == nil {
		t.Error("a wrong login works")
	}
	if (driver{}).Network() != "gvoice" || (driver{}).Form().Help != "" {
		t.Error("this driver is for a different network")
	}
}
