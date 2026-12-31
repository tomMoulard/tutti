package hub_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/apple/appletest"
	"github.com/tomMoulard/tutti/internal/firebase/firebasetest"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// pushed is what a browser shows.
type pushed struct {
	ID, Title, Body, Target string
	Silent, Local, Public   bool
	Test                    bool
	Actions                 []struct{ Action, Title string }
}

// pushBrowser is a browser with its push service.
type pushBrowser struct {
	t    *testing.T
	url  string
	key  *ecdh.PrivateKey
	got  chan pushed
	code atomic.Int32
}

func newPushBrowser(t *testing.T) *pushBrowser {
	t.Helper()
	b := &pushBrowser{t: t, key: Must(ecdh.P256().GenerateKey(rand.Reader))(t), got: make(chan pushed, 20)}
	b.code.Store(http.StatusCreated)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		w.WriteHeader(int(b.code.Load()))
		b.got <- b.read(body)
	}))
	t.Cleanup(server.Close)
	b.url = server.URL + "/secret"
	return b
}

func (b *pushBrowser) read(body []byte) (p pushed) {
	b.t.Helper()
	sender := Must(ecdh.P256().NewPublicKey(body[21:86]))(b.t)
	shared, own := Must(b.key.ECDH(sender))(b.t), b.key.PublicKey().Bytes()
	secret := Must(hkdf.Key(sha256.New, shared, make([]byte, 16), "WebPush: info\x00"+string(own)+string(body[21:86]), 32))(b.t)
	key := Must(hkdf.Key(sha256.New, secret, body[:16], "Content-Encoding: aes128gcm\x00", 16))(b.t)
	nonce := Must(hkdf.Key(sha256.New, secret, body[:16], "Content-Encoding: nonce\x00", 12))(b.t)
	aead := Must(cipher.NewGCM(Must(aes.NewCipher(key))(b.t)))(b.t)
	text := Must(aead.Open(nil, nonce, body[86:], nil))(b.t)
	if err := json.Unmarshal(text[:len(text)-1], &p); err != nil {
		b.t.Error(err)
	}
	return p
}

func (b *pushBrowser) save(e *Env, phone bool) {
	b.t.Helper()
	Must(e.SavePush(b.t.Context(), &v1.SavePushRequest{Endpoint: b.url, Key: b.key.PublicKey().Bytes(), Auth: make([]byte, 16), Phone: phone}))(b.t)
}

func (b *pushBrowser) next() pushed {
	b.t.Helper()
	select {
	case p := <-b.got:
		return p
	case <-time.After(10 * time.Second):
		b.t.Fatal("no notification arrived")
		return pushed{}
	}
}

// quiet makes sure that the browser got nothing.
func (b *pushBrowser) quiet() {
	b.t.Helper()
	time.Sleep(200 * time.Millisecond)
	select {
	case p := <-b.got:
		b.t.Errorf("a notification arrived: %+v", p)
	default:
	}
}

func devices(t *testing.T, e *Env) (n int) {
	t.Helper()
	if err := e.Pool.QueryRow(t.Context(), "SELECT count(*) FROM push_device").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPushWithoutAPage(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	if key := Must(e.GetPushKey(ctx, &v1.GetPushKeyRequest{}))(t).Key; len(key) != 65 {
		t.Errorf("the key has %d bytes", len(key))
	}
	computer, phone := newPushBrowser(t), newPushBrowser(t)
	computer.save(e, false)
	phone.save(e.As("me"), true)
	changeSettings(t, e, func(s *v1.Settings) {
		no := false
		s.Notifications = &v1.NotificationSettings{
			Buttons: []v1.BannerButton{v1.BannerButton_BANNER_BUTTON_READ},
			Ways:    map[string]*v1.NotifyWay{"reaction": {Banner: true, Phone: &no}},
		}
	})

	sam := e.Receive("sms", "+33600000001", "Sam", strings.Repeat("é", 600))
	p := computer.next()
	if p.Title != "Sam" || p.Target != "personId/"+sam || p.Silent || p.ID == "" || len([]rune(p.Body)) != 500 || !strings.HasSuffix(p.Body, "é…") {
		t.Errorf("notification = %+v", p)
	}
	if p.Local || p.Public {
		t.Error("a browser gets the options of the app")
	}
	if len(p.Actions) != 1 || p.Actions[0].Action != "read" {
		t.Errorf("actions = %+v", p.Actions)
	}
	if other := phone.next(); other.ID != p.ID {
		t.Errorf("the phone got %+v", other)
	}

	// The name and the text of a hidden chat do not leave.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: sam}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", Body: "a secret"})
	if p = computer.next(); p.Title != "Tutti" || p.Body != "New message" || p.Target != "" || p.Actions != nil {
		t.Errorf("hidden = %+v", p)
	}
	phone.next()

	// A device that had enough goes away, but not one with a short problem.
	phone.code.Store(http.StatusGone)
	computer.code.Store(http.StatusInternalServerError)
	e.Receive("sms", "+33600000002", "Bob", "one")
	computer.next()
	phone.next()
	e.Eventually("the phone goes away", func() bool { return devices(t, e) == 1 })

	Must(e.RemovePush(ctx, &v1.RemovePushRequest{}))(t)
	e.Receive("sms", "+33600000002", "Bob", "two")
	computer.quiet()
}

// pushList tells for each device in the list whether it asks.
func pushList(t *testing.T, e *Env) (out []bool) {
	t.Helper()
	for _, d := range Must(e.ListPushDevices(t.Context(), &v1.ListPushDevicesRequest{}))(t).Devices {
		if d.LastSeen == nil || d.Id == "" {
			t.Errorf("device = %v", d)
		}
		out = append(out, d.Current)
	}
	return out
}

func TestPushDevices(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	other := e.As("me")
	computer, phone := newPushBrowser(t), newPushBrowser(t)
	phone.save(other, true)
	if got := pushList(t, e); !slices.Equal(got, []bool{false}) {
		t.Errorf("without this device = %v", got)
	}
	computer.save(e, false)
	if got := pushList(t, e); !slices.Equal(got, []bool{true, false}) {
		t.Errorf("this device is not the first one: %v", got)
	}
	id := Must(e.ListPushDevices(ctx, &v1.ListPushDevicesRequest{}))(t).Devices[1].Id

	// A test goes to one device only.
	Must(e.TestPush(ctx, &v1.TestPushRequest{DeviceId: id}))(t)
	if p := phone.next(); p.Title != "Tutti" || !p.Test || p.Target != "" {
		t.Errorf("test = %+v", p)
	}
	computer.quiet()
	phone.code.Store(http.StatusInternalServerError)
	if _, err := e.TestPush(ctx, &v1.TestPushRequest{DeviceId: id}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("a test that did not arrive = %v", err)
	}
	phone.next()

	// The next start of a removed device does not bring it back, but its user can.
	phone.code.Store(http.StatusCreated)
	Must(e.RemovePush(ctx, &v1.RemovePushRequest{DeviceId: id}))(t)
	save := &v1.SavePushRequest{Endpoint: phone.url, Key: phone.key.PublicKey().Bytes(), Auth: make([]byte, 16), Phone: true}
	if !Must(other.SavePush(ctx, save))(t).Removed || len(pushList(t, e)) != 1 {
		t.Error("the removed device is back")
	}
	save.Asked = true
	if Must(other.SavePush(ctx, save))(t).Removed || len(pushList(t, e)) != 2 {
		t.Error("the user cannot bring the device back")
	}
	save.Asked = false
	if Must(other.SavePush(ctx, save))(t).Removed {
		t.Error("the next start removes the device")
	}

	// A device that is gone leaves the list.
	phone.code.Store(http.StatusGone)
	if _, err := e.TestPush(ctx, &v1.TestPushRequest{DeviceId: id}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("a test for a device that is gone = %v", err)
	}
	if got := pushList(t, e); len(got) != 1 {
		t.Errorf("the devices are %v", got)
	}
}

func TestPushDevicesOfADifferentUser(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, _, id := setUp(t, e)
	ana := e.As(id)
	browser := newPushBrowser(t)
	browser.save(e, false)
	device := Must(e.ListPushDevices(ctx, &v1.ListPushDevicesRequest{}))(t).Devices[0].Id
	if got := pushList(t, ana); len(got) != 0 {
		t.Errorf("Ana sees %v", got)
	}
	if _, err := ana.TestPush(ctx, &v1.TestPushRequest{DeviceId: device}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("Ana tests a device of Tom: %v", err)
	}
	if _, err := ana.RemovePush(ctx, &v1.RemovePushRequest{DeviceId: device}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("Ana removes a device of Tom: %v", err)
	}
	if n := devices(t, e); n != 1 {
		t.Errorf("%d devices stay", n)
	}
}

func TestPushDevicesWithADatabaseProblem(t *testing.T) {
	t.Parallel()
	e := Start(t)
	browser := newPushBrowser(t)
	browser.save(e, false)
	device := Must(e.ListPushDevices(t.Context(), &v1.ListPushDevicesRequest{}))(t).Devices[0].Id
	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.TestPush, &v1.TestPushRequest{DeviceId: device})
	})
}

func TestPushEndsWithTheSession(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, _, id := setUp(t, e)
	browser := newPushBrowser(t)
	browser.save(e, false)
	browser.save(e, false) // Each start of the page saves it again.

	// A different user logs in with the same browser, without a log out.
	ana := e.As(id)
	browser.save(ana, false)
	e.Receive("sms", "+33600000001", "Sam", "for Tom")
	browser.quiet()
	ana.Receive("sms", "+33600000001", "Sam", "for Ana")
	if p := browser.next(); p.Body != "for Ana" {
		t.Errorf("notification = %+v", p)
	}
	Must(tuttiv1connect.NewUserServiceClient(ana.HTTP, ana.URL).LogOut(ctx, &v1.LogOutRequest{}))(t)
	if n := devices(t, e); n != 0 {
		t.Errorf("%d devices stay", n)
	}
}

// A browser whose session is too old gets no notification, also before the hub
// deletes the session at its next start.
func TestPushEndsWithAnOldSession(t *testing.T) {
	t.Parallel()
	e := Start(t)
	old, other := newPushBrowser(t), newPushBrowser(t)
	old.save(e.As("me"), false)
	other.save(e, false)
	e.Receive("sms", "+33600000001", "Sam", "one")
	if a, b := old.next(), other.next(); a.Body != "one" || b.Body != "one" {
		t.Fatalf("notifications = %+v, %+v", a, b)
	}
	const age = "UPDATE session SET created_at = now() - interval '366 days' WHERE token_hash = (SELECT session_hash FROM push_device WHERE endpoint = $1)"
	if _, err := e.Pool.Exec(t.Context(), age, old.url); err != nil {
		t.Fatal(err)
	}
	e.Receive("sms", "+33600000001", "Sam", "two")
	if p := other.next(); p.Body != "two" {
		t.Errorf("the other browser got %+v", p)
	}
	old.quiet()
}

func TestPushToTheAndroidApp(t *testing.T) {
	t.Parallel()
	server := firebasetest.Start(t)
	e, ctx := Start(t), t.Context()
	e.Firebase = server.Sender
	e.Restart()
	if r := Must(e.GetPushKey(ctx, &v1.GetPushKeyRequest{}))(t); !r.Firebase || r.FirebaseProject != "tutti-test" {
		t.Errorf("the server has Firebase and tells %v", r)
	}
	const id = "installation-ID_1"
	app := newPushBrowser(t) // Its keys only.
	save := &v1.SavePushRequest{FirebaseId: id, Key: app.key.PublicKey().Bytes(), Auth: make([]byte, 16)}
	Must(e.SavePush(ctx, save))(t)
	next := func() pushed {
		t.Helper()
		select {
		case m := <-server.Got:
			if m.FID != id || len(m.Data) != 1 {
				t.Errorf("message = %+v", m)
			}
			return app.read(Must(base64.RawURLEncoding.DecodeString(m.Data["text"]))(t))
		case <-time.After(10 * time.Second):
			t.Fatal("no notification arrived")
			return pushed{}
		}
	}

	// A long text is shorter here than in a browser. In JSON, a "<" has 6 bytes.
	sam := e.Receive("sms", "+33600000001", "Sam", strings.Repeat("<", 600))
	if p := next(); p.Title != "Sam" || p.Target != "personId/"+sam || p.ID == "" || len(p.Body) < 300 || !strings.HasSuffix(p.Body, "<…") {
		t.Errorf("notification = %+v", p)
	}

	// The app is a phone, so it follows the column of the phone.
	no := false
	changeSettings(t, e, func(s *v1.Settings) {
		s.Notifications = &v1.NotificationSettings{Ways: map[string]*v1.NotifyWay{"person": {Banner: true, Phone: &no}}}
	})
	e.Receive("sms", "+33600000001", "Sam", "not on the phone")

	// The watch and the locked screen follow the options of now, for each event.
	// The phone does nothing for them, because its app is closed.
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "Climbing", Members: []*v1.FakeContact{{Address: "+33600000002", Name: "Alice"}}}))(t).GroupId
	for _, x := range []struct{ person, mention, locked bool }{{true, false, true}, {false, true, false}} {
		changeSettings(t, e, func(s *v1.Settings) {
			s.Notifications = &v1.NotificationSettings{ShowWhenLocked: x.locked, Ways: map[string]*v1.NotifyWay{
				"person": {Banner: true, Watch: &x.person}, "mention": {Banner: true, Watch: &x.mention},
			}}
		})
		e.Receive("sms", "+33600000001", "Sam", "hello")
		if p := next(); p.Body != "hello" || p.Local == x.person || p.Public != x.locked {
			t.Errorf("%+v: a person = %+v", x, p)
		}
		receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", GroupId: group, Body: "look", Mentioned: true})
		if p := next(); p.Body != "Alice: look" || p.Local == x.mention || p.Public != x.locked {
			t.Errorf("%+v: a mention = %+v", x, p)
		}
	}

	// The user can press a button hours later. It has the time of the
	// notification, so that "Mark as read" does not read the later messages.
	changeSettings(t, e, func(s *v1.Settings) {
		s.Notifications = &v1.NotificationSettings{Buttons: []v1.BannerButton{v1.BannerButton_BANNER_BUTTON_REPLY, v1.BannerButton_BANNER_BUTTON_READ}}
	})
	before := time.Now().UnixMilli()
	e.Receive("sms", "+33600000001", "Sam", "read me later")
	actions := next().Actions
	if len(actions) != 2 || actions[0].Action != "reply" {
		t.Fatalf("actions = %+v", actions)
	}
	name, at, _ := strings.Cut(actions[1].Action, "@")
	if ms := Must(strconv.ParseInt(at, 10, 64))(t); name != "read" || ms < before || ms > time.Now().UnixMilli() {
		t.Errorf("the button is %q", actions[1].Action)
	}
	changeSettings(t, e, func(s *v1.Settings) {
		s.Notifications = &v1.NotificationSettings{Buttons: []v1.BannerButton{v1.BannerButton_BANNER_BUTTON_MUTE_HOUR, v1.BannerButton_BANNER_BUTTON_ONLY_NAMED}}
	})
	e.Receive("sms", "+33600000001", "Sam", "nobody is named here")
	if a := next().Actions; len(a) != 1 || a[0].Title != "Mute 1 hour" {
		t.Errorf("the buttons of a person = %+v", a)
	}
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", GroupId: group, Body: "look", Mentioned: true})
	if a := next().Actions; len(a) != 2 || a[1].Title != "Only when named" {
		t.Errorf("the buttons of a team = %+v", a)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.Notifications = nil })

	// The name and the text of a hidden chat do not leave.
	open := unlocked(t, e)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: sam}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", Body: "a secret"})
	if p := next(); p.Title != "Tutti" || p.Body != "New message" || p.Target != "" {
		t.Errorf("hidden = %+v", p)
	}
	setOptions(open, t, e, func(s *v1.Settings) { s.HiddenNameOnly = true })
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", Body: "a secret"})
	if p := next(); p.Title != "Sam" || p.Body != "New message" || p.Target != "" {
		t.Errorf("hidden, with the name = %+v", p)
	}
	// "Not sent" is not a name.
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", SendError: "no network"}))(t)
	Must(e.SendMessage(open, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "a secret"}))(t)
	if p := next(); p.Title != "Tutti" || p.Body != "New message" || p.Target != "" {
		t.Errorf("a hidden message that failed = %+v", p)
	}

	// A phone without the app goes away, but not one with a short problem.
	server.Refuse.Store("INTERNAL")
	e.Receive("sms", "+33600000002", "Bob", "one")
	next()
	server.Refuse.Store("UNREGISTERED")
	if n := devices(t, e); n != 1 {
		t.Fatalf("%d devices", n)
	}
	e.Receive("sms", "+33600000002", "Bob", "two")
	next()
	e.Eventually("the phone goes away", func() bool { return devices(t, e) == 0 })

	for name, r := range map[string]*v1.SavePushRequest{
		"a wrong address": {FirebaseId: "https://push.example", Key: save.Key, Auth: save.Auth},
		"no key":          {FirebaseId: id},
	} {
		if _, err := e.SavePush(ctx, r); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPushToTheIPhoneApp(t *testing.T) {
	t.Parallel()
	server := appletest.Start(t)
	e, ctx := Start(t), t.Context()
	app := newPushBrowser(t) // Its keys only.
	save := &v1.SavePushRequest{AppleToken: strings.Repeat("0a", 32), Key: app.key.PublicKey().Bytes(), Auth: make([]byte, 16)}
	if _, err := e.SavePush(ctx, save); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "no key of Apple") {
		t.Errorf("without a key of Apple: %v", err)
	}
	e.Apple = server.Sender
	e.Restart()
	if !Must(e.GetPushKey(ctx, &v1.GetPushKeyRequest{}))(t).Apple {
		t.Error("the server has a key of Apple and does not tell it")
	}
	Must(e.SavePush(ctx, save))(t)
	next := func() (appletest.Message, pushed) {
		t.Helper()
		select {
		case m := <-server.Got:
			return m, app.read(Must(base64.StdEncoding.DecodeString(m.Text))(t))
		case <-time.After(10 * time.Second):
			t.Fatal("no notification arrived")
			return appletest.Message{}, pushed{}
		}
	}
	sam := e.Receive("sms", "+33600000001", "Sam", strings.Repeat("<", 600))
	one, p := next()
	if one.Device != save.AppleToken || p.Title != "Sam" || p.Target != "personId/"+sam || !strings.HasSuffix(p.Body, "<…") {
		t.Errorf("notification = %+v, %+v", one, p)
	}
	// The second notification of a chat takes the place of the first.
	e.Receive("sms", "+33600000001", "Sam", "again")
	if two, _ := next(); two.Tag != one.Tag {
		t.Errorf("the tags are %q and %q", one.Tag, two.Tag)
	}
	server.Refuse.Store("Unregistered")
	e.Receive("sms", "+33600000001", "Sam", "gone")
	next()
	e.Eventually("the phone goes away", func() bool { return devices(t, e) == 0 })
	save.AppleToken = "not hex"
	if _, err := e.SavePush(ctx, save); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a wrong address: %v", err)
	}
}

// Without an account at Firebase, the hub tells it, and a phone from before
// gets nothing.
func TestPushWithoutFirebase(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	if r := Must(e.GetPushKey(ctx, &v1.GetPushKeyRequest{}))(t); r.Firebase || r.FirebaseProject != "" {
		t.Errorf("the server has no Firebase and tells %v", r)
	}
	browser := newPushBrowser(t)
	r := &v1.SavePushRequest{FirebaseId: "installation-ID_1", Key: browser.key.PublicKey().Bytes(), Auth: make([]byte, 16)}
	if _, err := e.SavePush(ctx, r); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "no Firebase") {
		t.Errorf("save = %v", err)
	}
	browser.save(e, true)
	if _, err := e.Pool.Exec(ctx, "UPDATE push_device SET service = 'firebase'"); err != nil {
		t.Fatal(err)
	}
	e.Receive("sms", "+33600000001", "Sam", "hello")
	device := Must(e.ListPushDevices(ctx, &v1.ListPushDevicesRequest{}))(t).Devices[0].Id
	if _, err := e.TestPush(ctx, &v1.TestPushRequest{DeviceId: device}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("a test that nothing can carry = %v", err)
	}
	browser.quiet()
	if n := devices(t, e); n != 1 {
		t.Errorf("%d devices", n)
	}
}
