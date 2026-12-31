package hub_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// ownPhone is an Android app without Firebase.
type ownPhone struct {
	*pushBrowser

	address string
}

func newOwnPhone(t *testing.T, digit string) *ownPhone {
	t.Helper()
	return &ownPhone{newPushBrowser(t), strings.Repeat(digit, 64)}
}

func (p *ownPhone) save(e *Env) {
	p.t.Helper()
	Must(e.SavePush(p.t.Context(), &v1.SavePushRequest{DirectAddress: p.address, Key: p.key.PublicKey().Bytes(), Auth: make([]byte, 16)}))(p.t)
}

// ownLine is one connection of the phone. Its lines end with the connection.
type ownLine struct {
	*ownPhone

	status int
	lines  chan string
	last   string
}

func (p *ownPhone) connect(e *Env, last string) *ownLine {
	p.t.Helper()
	r := Must(http.NewRequestWithContext(p.t.Context(), http.MethodGet, e.URL+"/phone", nil))(p.t)
	r.Header.Set("Authorization", "Bearer "+p.address)
	r.Header.Set("Last-Event-ID", last)
	res := Must(http.DefaultClient.Do(r))(p.t) //nolint:bodyclose // The goroutine closes it.
	l := &ownLine{p, res.StatusCode, make(chan string, 1000), last}
	go func() {
		defer close(l.lines)
		defer res.Body.Close() //nolint:errcheck // It only reads.
		for s := bufio.NewScanner(res.Body); s.Scan(); {
			if s.Text() != "" {
				l.lines <- s.Text()
			}
		}
	}()
	if l.status == http.StatusOK && l.line() != ":" {
		p.t.Error("the connection does not start with a sign of life")
	}
	return l
}

func (l *ownLine) line() string {
	l.t.Helper()
	select {
	case s, ok := <-l.lines:
		if !ok {
			l.t.Fatal("the connection ended")
		}
		return s
	case <-time.After(10 * time.Second):
		l.t.Fatal("nothing arrived")
		return ""
	}
}

// next returns the next notification, and ignores the signs of life.
func (l *ownLine) next() pushed {
	l.t.Helper()
	s := l.line()
	for s == ":" {
		s = l.line()
	}
	l.last = strings.TrimPrefix(s, "id: ")
	return l.read(Must(base64.StdEncoding.DecodeString(strings.TrimPrefix(l.line(), "data: ")))(l.t))
}

// ends waits for the end of the connection, before which no notification arrives.
func (l *ownLine) ends(why string) {
	l.t.Helper()
	limit := time.After(10 * time.Second)
	for {
		select {
		case s, ok := <-l.lines:
			if !ok {
				return
			}
			if s != ":" {
				l.t.Errorf("%s: %q arrived", why, s)
			}
		case <-limit:
			l.t.Fatalf("%s: the connection is still open", why)
		}
	}
}

func (p *ownPhone) wantGone(e *Env, why string) {
	p.t.Helper()
	if got := p.connect(e, "").status; got != http.StatusGone {
		p.t.Errorf("%s: a new connection = %d", why, got)
	}
}

func TestPhoneKeepsItsOwnConnection(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	phone := newOwnPhone(t, "a")
	phone.save(e)
	if n := count(t, e, "SELECT count(*) FROM push_device WHERE service = 'direct' AND phone AND endpoint <> $1", phone.address); n != 1 {
		t.Error("the database has the secret address")
	}
	// A notification waits for the first connection.
	sam := e.Receive("sms", "+33600000001", "Sam", strings.Repeat("<", 600))
	first := phone.connect(e, "")
	if p := first.next(); p.Title != "Sam" || p.Target != "personId/"+sam || !strings.HasSuffix(p.Body, "<…") {
		t.Errorf("notification = %+v", p)
	}
	phone.save(e) // Each start of the page saves it again, and the connection stays.
	e.Receive("sms", "+33600000001", "Sam", "two")
	if p := first.next(); p.Body != "two" {
		t.Errorf("notification = %+v", p)
	}

	// The phone changes its network. The old connection ends, and what it lost
	// arrives again.
	e.Receive("sms", "+33600000001", "Sam", "three")
	seen := first.last
	first.next()
	second := phone.connect(e, seen)
	first.ends("a newer connection")
	if p := second.next(); p.Body != "three" {
		t.Errorf("after the change = %+v", p)
	}
	e.Receive("sms", "+33600000001", "Sam", "four")
	if p := second.next(); p.Body != "four" {
		t.Errorf("notification = %+v", p)
	}

	// The app takes a new address, for example after its data went away.
	other := newOwnPhone(t, "b")
	other.save(e)
	second.ends("a new address")
	phone.wantGone(e, "a new address")
	third := other.connect(e, "")
	Must(e.RemovePush(ctx, &v1.RemovePushRequest{}))(t)
	third.ends("the user turned it off")
	other.wantGone(e, "the user turned it off")
}

func TestOwnConnectionEndsWithTheSession(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, _, id := setUp(t, e)
	phone := newOwnPhone(t, "a")
	ana := e.As(id)
	phone.save(ana)
	line := phone.connect(e, "")
	e.Receive("sms", "+33600000001", "Sam", "for Tom")
	ana.Receive("sms", "+33600000001", "Sam", "for Ana")
	if p := line.next(); p.Body != "for Ana" {
		t.Errorf("notification = %+v", p)
	}
	Must(tuttiv1connect.NewUserServiceClient(ana.HTTP, ana.URL).LogOut(ctx, &v1.LogOutRequest{}))(t)
	line.ends("a log out")
	phone.wantGone(e, "a log out")

	phone.save(e)
	if _, err := e.Pool.Exec(ctx, "UPDATE session SET created_at = now() - interval '366 days'"); err != nil {
		t.Fatal(err)
	}
	phone.wantGone(e, "an old session")
}

// The signs of life show the phone that the connection works. At each one, the
// hub makes sure that the phone still belongs to the same user.
func TestSignsOfLife(t *testing.T) {
	t.Parallel()
	e := Start(t)
	e.SignOfLife = 300 * time.Millisecond
	e.Restart()
	_, _, id := setUp(t, e)
	phone := newOwnPhone(t, "a")
	phone.save(e)
	line := phone.connect(e, "")
	for range 3 {
		if s := line.line(); s != ":" {
			t.Errorf("line = %q", s)
		}
	}
	// A different user logs in with the same app, without a log out.
	ana := e.As(id)
	phone.save(ana)
	e.Receive("sms", "+33600000001", "Sam", "for Tom")
	line.ends("a different user")
	line = phone.connect(e, "")
	ana.Receive("sms", "+33600000001", "Sam", "for Ana")
	if p := line.next(); p.Body != "for Ana" {
		t.Errorf("notification = %+v", p)
	}
}

// A phone that is only connected is not a person who uses Tutti.
func TestOwnConnectionIsNotAnOpenPage(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	first, _, id := setUp(t, e)
	phone := newOwnPhone(t, "a")
	phone.save(e.As(id))
	phone.connect(e, "")
	for _, table := range []string{"session", "owner"} {
		if _, err := e.Pool.Exec(ctx, "UPDATE "+table+" SET seen_at = now() - interval '2 days'"); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range Must(first.ListUsers(ctx, &v1.ListUsersRequest{}))(t).Users {
		if u.Id == id && time.Since(u.LastSeen.AsTime()) < 24*time.Hour {
			t.Errorf("last seen at %v", u.LastSeen.AsTime())
		}
	}
}

// A phone that was away for a night shows only what the user did not read
// elsewhere: with Tutti, or with the native app.
func TestReadMessagesDoNotArriveLater(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	phone := newOwnPhone(t, "a")
	phone.save(e)
	first := phone.connect(e, "")
	write := func(address, body string) (id string, at *v1.ReceiveResponse) {
		t.Helper()
		id, at = receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: address, FromName: body, Body: body})
		first.next() // Now the letter waits too.
		return id, at
	}
	ingest := func(event connector.Event) {
		t.Helper()
		if err := e.Hub.Ingest(ctx, "whatsapp", event); err != nil {
			t.Fatal(err)
		}
	}
	read, _ := write("+33600000001", "read here")
	_, seen := write("+33600000002", "read there")
	write("+33600000003", "answered there")
	write("+33600000005", "read in the list")
	write("+33600000004", "not read")
	Must(e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: personOf(t, e, "read here")}, LastMessageId: read}))(t)
	Must(e.MarkChatsRead(ctx, &v1.MarkChatsReadRequest{PersonIds: []string{personOf(t, e, "read in the list")}, Until: timestamppb.Now()}))(t)
	ingest(connector.MessagesRead{ConversationID: seen.ConversationId, ExternalID: seen.ExternalId, ByOwner: true})
	ingest(connector.MessageReceived{
		Conversation: connector.Conversation{ID: "direct:+33600000003", Peer: &connector.Contact{Address: "+33600000003"}}, ExternalID: "answer", Body: "yes", At: time.Now(),
	})
	write("+33600000001", "a later one")
	second := phone.connect(e, "")
	for _, want := range []string{"not read", "a later one"} {
		if p := second.next(); p.Body != want {
			t.Errorf("the phone shows %q, not %q", p.Body, want)
		}
	}
}

func TestQuickMessagesKeepTheirOrder(t *testing.T) {
	t.Parallel()
	e := Start(t)
	phone := newOwnPhone(t, "a")
	phone.save(e)
	line := phone.connect(e, "")
	for i := range 30 {
		e.Receive("sms", "+33600000001", "Sam", strconv.Itoa(i))
	}
	for i := range 30 {
		if p := line.next(); p.Body != strconv.Itoa(i) {
			t.Errorf("message %d is %q", i, p.Body)
		}
	}
}

func TestOwnConnectionWithADatabaseProblem(t *testing.T) {
	t.Parallel()
	e := Start(t)
	phone := newOwnPhone(t, "a")
	phone.save(e)
	h := hub.Handler(e.Server, "", "", hub.Site{})
	for at := 1; at <= 2; at++ {
		r := httptest.NewRequestWithContext(WithFault(t.Context(), at), http.MethodGet, "http://localhost/phone", nil)
		r.Header.Set("Authorization", "Bearer "+phone.address)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("without query %d = %d", at, w.Code)
		}
	}
}

// compileAndroid returns the directory of the classes of the Android app that use
// nothing of Android. The Java of this computer runs them.
func compileAndroid(t *testing.T) string {
	t.Helper()
	const app = "../../apps/android"
	classes := t.TempDir()
	args := []string{"-d", classes}
	for _, file := range []string{"src/app/tutti/Secret.java", "src/app/tutti/Keeper.java", "src/app/tutti/Line.java", "src/app/tutti/SmsOrders.java", "test/LineTest.java", "test/KeeperTest.java", "test/PostTest.java", "test/SmsOrdersTest.java"} {
		args = append(args, filepath.Join(app, file))
	}
	if out, err := exec.CommandContext(t.Context(), "javac", args...).CombinedOutput(); err != nil {
		t.Fatalf("the Android app needs a JDK: %v\n%s", err, out)
	}
	return classes
}

func TestTheAndroidAppConnectsAgain(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	out, err := exec.CommandContext(ctx, "java", "-cp", compileAndroid(t), "app.tutti.KeeperTest").CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// The code of the Android app connects to this hub.
func TestTheAndroidAppConnects(t *testing.T) {
	t.Parallel()
	classes := compileAndroid(t)
	e := Start(t)
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	phone := exec.CommandContext(ctx, "java", "-cp", classes, "app.tutti.LineTest", e.URL)
	in, stdout := Must(phone.StdinPipe())(t), Must(phone.StdoutPipe())(t)
	if err := phone.Start(); err != nil {
		t.Fatal(err)
	}
	said := bufio.NewScanner(stdout)
	next := func() string {
		t.Helper()
		if !said.Scan() {
			t.Fatalf("the phone stopped: %v", said.Err())
		}
		return said.Text()
	}
	want := func(text string) {
		t.Helper()
		if got := next(); got != text {
			t.Errorf("the phone says %q, not %q", got, text)
		}
	}
	tell := func(text string) { _ = Must(io.WriteString(in, text+"\n"))(t) }
	address := strings.Repeat("0a", 32)
	key, auth := next(), next()
	Must(e.SavePush(ctx, &v1.SavePushRequest{
		DirectAddress: address, Key: Must(base64.StdEncoding.DecodeString(key))(t), Auth: Must(base64.StdEncoding.DecodeString(auth))(t),
	}))(t)
	news := func(body string) (id string) {
		t.Helper()
		id, text, _ := strings.Cut(next(), " ")
		var p pushed
		if err := json.Unmarshal([]byte(text), &p); err != nil || p.Body != body {
			t.Errorf("the phone shows %q, not %q: %v", text, body, err)
		}
		return id
	}

	tell(address + " ")
	want("lives")
	e.Receive("sms", "+33600000001", "Sam", "Zoé 🎉")
	last := news("Zoé 🎉")
	tell(address + " " + last) // The phone has a new network.
	if both := []string{next(), next()}; !slices.Contains(both, "ended") || !slices.Contains(both, "lives") {
		t.Errorf("after a new connection, the phone says %q", both)
	}
	e.Receive("sms", "+33600000001", "Sam", "on the new network")
	news("on the new network")
	Must(e.RemovePush(ctx, &v1.RemovePushRequest{}))(t)
	want("ended")
	tell(address + " " + last)
	want("gone")
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := phone.Wait(); err != nil {
		t.Error(err)
	}
}
