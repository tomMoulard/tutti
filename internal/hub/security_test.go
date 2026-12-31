package hub_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/connector/bluesky"
	"github.com/tomMoulard/tutti/internal/connector/irc"
	"github.com/tomMoulard/tutti/internal/connector/zulip"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func newestDevice(t *testing.T, e *Env, owner string) (id string) {
	t.Helper()
	if err := e.Pool.QueryRow(t.Context(), "SELECT id FROM session WHERE owner_id = $1 ORDER BY created_at DESC LIMIT 1", owner).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// agent is a device that tells its name.
type agent struct{ name string }

func (a agent) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", a.name)
	return http.DefaultTransport.RoundTrip(r)
}

func TestDevices(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	first, second, _ := setUp(t, e)
	const windows, android = "Mozilla/5.0 (Windows NT 10.0; Win64) Firefox/140.0", "Mozilla/5.0 (Linux; Android 16) Chrome/140.0 Safari/537.36"
	c, phone := browser(t, e)
	c.Transport = agent{android}
	Must(phone.LogIn(ctx, &v1.LogInRequest{Name: "Tom", Password: password}))(t)
	stream := Must(tuttiv1connect.NewTuttiServiceClient(c, e.URL).Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	if !stream.Receive() {
		t.Fatal(stream.Err())
	}
	// Two sessions of an old version: the one of the test, and one that asks now.
	if _, err := e.Pool.Exec(ctx, "UPDATE session SET device = '', seen_at = now() - interval '2 days', created_at = now() - interval '3 days' WHERE device NOT LIKE '%Android'"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE session SET seen_at = now() - interval '2 days'"); err != nil {
		t.Fatal(err)
	}
	mine := tuttiv1connect.NewUserServiceClient(&http.Client{Transport: agent{windows}}, e.URL)
	request := func() context.Context {
		ctx, call := connect.NewClientContext(ctx)
		call.RequestHeader().Set("Authorization", "Bearer "+e.Token)
		return ctx
	}
	list := Must(mine.ListDevices(request(), &v1.ListDevicesRequest{}))(t)
	if len(list.Devices) != 3 || list.PasswordChangedAt == nil {
		t.Fatalf("devices = %v", list)
	}
	now := list.Devices[0]
	if !now.Current || now.Name != "Firefox on Windows" || time.Since(now.LastSeen.AsTime()) > time.Minute || time.Since(now.LoggedInAt.AsTime()) < 48*time.Hour {
		t.Errorf("this device = %v", now)
	}
	var other, lost *v1.Device
	for _, d := range list.Devices[1:] {
		if d.Current {
			t.Errorf("two devices ask: %v", d)
		}
		if d.Name == "Chrome on Android" {
			lost = d
		} else {
			other = d
		}
	}
	// The phone sent no request, but its page is open.
	if lost == nil || time.Since(lost.LastSeen.AsTime()) > time.Minute || other == nil || time.Since(other.LastSeen.AsTime()) < 24*time.Hour {
		t.Errorf("the other devices = %v, %v", lost, other)
	}

	_, err := second.LogOutDevice(ctx, &v1.LogOutDeviceRequest{DeviceId: lost.Id})
	wantCode(t, err, connect.CodeNotFound) // It is a device of a different user.
	Must(mine.LogOutDevice(request(), &v1.LogOutDeviceRequest{DeviceId: lost.Id}))(t)
	for stream.Receive() { //nolint:revive // The events before the end.
	}
	if Must(phone.GetSession(ctx, &v1.GetSessionRequest{}))(t).User != nil {
		t.Error("the phone is logged in")
	}
	if Must(first.GetSession(ctx, &v1.GetSessionRequest{}))(t).User == nil {
		t.Error("a different device is logged out")
	}
	if n := len(Must(mine.ListDevices(request(), &v1.ListDevicesRequest{}))(t).Devices); n != 2 {
		t.Errorf("%d devices", n)
	}
}

// An open page sends no request while no message arrives.
func TestLastSeenOfAnOpenPage(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	first, _, id := setUp(t, e)
	seen := func() time.Duration {
		for _, u := range Must(first.ListUsers(ctx, &v1.ListUsersRequest{}))(t).Users {
			if u.Id == id {
				return time.Since(u.LastSeen.AsTime())
			}
		}
		t.Fatal("no Ana")
		return 0
	}
	wait := func() {
		for _, table := range []string{"session", "owner"} {
			if _, err := e.Pool.Exec(ctx, "UPDATE "+table+" SET seen_at = now() - interval '2 days'"); err != nil {
				t.Fatal(err)
			}
		}
	}
	page, closePage := context.WithCancel(ctx)
	defer closePage()
	stream := Must(e.As(id).Subscribe(page, &v1.SubscribeRequest{}))(t)
	if !stream.Receive() {
		t.Fatal(stream.Err())
	}
	wait()
	if d := seen(); d > time.Minute {
		t.Errorf("last seen with an open page: %v ago", d)
	}
	wait()
	closePage()
	e.Eventually("the end of the page is saved", func() bool {
		return count(t, e, "SELECT count(*) FROM owner WHERE id = $1 AND seen_at > now() - interval '1 minute'", id) == 1
	})
	wait()
	if d := seen(); d < 24*time.Hour {
		t.Errorf("last seen without a page: %v ago", d)
	}
}

func TestRemoveUser(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	e, ctx := w.Env, t.Context()
	first, second, id := setUp(t, e)
	ana := e.As(id)
	Must(ana.Fake.Receive(ctx, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", FromName: "Sam", Body: "for Ana"}))(t)
	e.Eventually("Ana has a message", func() bool { return count(t, e, "SELECT count(*) FROM message WHERE owner_id = $1", id) == 1 })
	bob := Must(first.AddUser(ctx, &v1.AddUserRequest{Name: "Bob", Password: password}))(t).User.Id
	for _, u := range Must(first.ListUsers(ctx, &v1.ListUsersRequest{}))(t).Users {
		if (u.LastSeen == nil) != (u.Id == bob) {
			t.Errorf("last seen of %s = %v", u.Name, u.LastSeen)
		}
	}
	mine := count(t, e, "SELECT count(*) FROM message WHERE owner_id = 'me'")

	_, err := first.RemoveUser(ctx, &v1.RemoveUserRequest{UserId: hub.FirstUser})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = first.RemoveUser(ctx, &v1.RemoveUserRequest{UserId: "nobody"})
	wantCode(t, err, connect.CodeNotFound)
	stream := Must(ana.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	if !stream.Receive() {
		t.Fatal(stream.Err())
	}
	for _, x := range []string{id, bob} { // Bob never logged in.
		Must(first.RemoveUser(ctx, &v1.RemoveUserRequest{UserId: x}))(t)
	}
	for stream.Receive() { //nolint:revive // The events before the end.
	}
	for _, table := range append(hub.OwnedTables(), "session") {
		if n := count(t, e, "SELECT count(*) FROM "+table+" WHERE owner_id = $1", id); n != 0 {
			t.Errorf("%s has %d rows", table, n)
		}
	}
	if n := count(t, e, "SELECT count(*) FROM message WHERE owner_id = 'me'"); n != mine || n == 0 {
		t.Errorf("Tom has %d messages, and had %d", n, mine)
	}
	if Must(second.GetSession(ctx, &v1.GetSessionRequest{}))(t).User != nil {
		t.Error("Ana is logged in")
	}
	_, err = second.LogIn(ctx, &v1.LogInRequest{Name: "Ana", Password: password})
	wantCode(t, err, connect.CodePermissionDenied)
	_, err = ana.ListChats(ctx, &v1.ListChatsRequest{})
	wantCode(t, err, connect.CodeUnauthenticated)
	// The name is free, and a new user gets nothing of the old one.
	next := Must(first.AddUser(ctx, &v1.AddUserRequest{Name: "Ana", Password: password}))(t).User.Id
	if chats := Must(e.As(next).ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats; next == id || len(chats) != 0 {
		t.Errorf("the new Ana has %v", chats)
	}
}

// The keys of a network are files, and not in the database.
func TestDeletedDataHasNoKeys(t *testing.T) {
	d := &keyDriver{}
	e, ctx := StartReal(t, d), t.Context()
	first, _, id := setUp(t, e)
	ana := e.As(id)
	connectKey := func() {
		Must(ana.ConnectAccount(ctx, &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{Form: &v1.FormLogin{
			Network: "slack", Values: map[string]string{"token": "x"},
		}}}))(t)
	}
	connectKey()
	if err := e.Server.Erase(ctx, id); err != nil || d.forgets != 1 {
		t.Errorf("%d keys removed, %v", d.forgets, err)
	}
	connectKey()
	// A deletion that fails keeps all, and the next one finds the keys.
	if err := e.Server.Erase(WithFault(ctx, 3), id); err == nil || d.forgets != 1 {
		t.Errorf("%d keys removed, %v", d.forgets, err)
	}
	d.fail = errors.New("the disk is broken")
	if _, err := first.RemoveUser(ctx, &v1.RemoveUserRequest{UserId: id}); err != nil || d.forgets != 2 {
		t.Errorf("%d keys removed, %v", d.forgets, err)
	}
}

func TestNewPeopleCanJoin(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	first, _, _ := setUp(t, e)
	_, visitor := browser(t, e)
	Must(first.SetSignUp(ctx, &v1.SetSignUpRequest{Closed: true}))(t)
	if !Must(visitor.GetSession(ctx, &v1.GetSessionRequest{}))(t).SignUpClosed || !Must(first.ListUsers(ctx, &v1.ListUsersRequest{}))(t).SignUpClosed {
		t.Error("the sign-up is open")
	}
	_, err := visitor.SignUp(ctx, &v1.SignUpRequest{Name: "Eve", Password: password})
	wantCode(t, err, connect.CodePermissionDenied)
	Must(first.AddUser(ctx, &v1.AddUserRequest{Name: "Bob", Password: password}))(t)
	// The deletion of the data of the first user does not open it.
	Must(first.DeleteMyData(ctx, &v1.DeleteMyDataRequest{Password: password}))(t)
	if !Must(visitor.GetSession(ctx, &v1.GetSessionRequest{}))(t).SignUpClosed {
		t.Error("the sign-up is open after the deletion")
	}
	Must(first.SetSignUp(ctx, &v1.SetSignUpRequest{}))(t)
	Must(visitor.SignUp(ctx, &v1.SignUpRequest{Name: "Eve", Password: password}))(t)
}

func TestOneDeviceCreatesAFewAccounts(t *testing.T) {
	t.Parallel()
	send := publicHub(t)
	call := func(method, name, password, from string) int {
		return send("POST", apiURL+"/tutti.v1.UserService/"+method, `{"name":"`+name+`","password":"`+password+`"}`,
			"Content-Type", "application/json", "X-Forwarded-For", from).status
	}
	call("SetUp", "Tom", password, "203.0.113.1")
	const device = "2001:db8:1:2::"
	for range 10 { // A request that makes no sense needs no hash, and does not count.
		if got := call("SignUp", "Eve", "short", device+"1"); got != http.StatusBadRequest {
			t.Fatalf("a short password = %d", got)
		}
	}
	for i, name := range []string{"a", "b", "c", "Tom", "tom"} {
		want := http.StatusOK
		if i > 2 {
			want = http.StatusConflict
		}
		// A device selects the last half of its address.
		if got := call("SignUp", name, password, device+string(rune('1'+i))); got != want {
			t.Errorf("%s = %d", name, got)
		}
	}
	if got := call("SignUp", "d", password, device+"ffff"); got != http.StatusTooManyRequests {
		t.Errorf("the sixth account = %d", got)
	}
	if got := call("SignUp", "d", password, "2001:db8:1:3::1"); got != http.StatusOK {
		t.Errorf("a different device = %d", got)
	}
}

// On the internet, a user cannot reach the network of the server.
func TestAPublicHubConnectsToPublicAddressesOnly(t *testing.T) {
	t.Parallel()
	_, login := mailServer(t)
	reached := make(chan string, 100)
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached <- r.URL.Path
		_, _ = w.Write([]byte(`{"data":[{"id":"a"}],"choices":[{"message":{"content":"done"}}]}`))
	}))
	t.Cleanup(inside.Close)
	e, ctx := StartReal(t, zulip.Driver{}, irc.Driver{}, bluesky.Driver{}), t.Context()
	zulipLogin, ircLogin := zulipAndIRC(t)
	_, blueskyLogin := startBluesky(t)
	model := &v1.SaveModelRequest{Model: &v1.Model{BaseUrl: strings.Replace(inside.URL, "127.0.0.1", "localhost", 1), Model: "a"}}
	id := Must(e.SaveModel(ctx, model))(t).Model.Id
	calls := map[string]func() error{
		"the list of the models": func() error {
			_, err := e.ListEndpointModels(ctx, &v1.ListEndpointModelsRequest{BaseUrl: inside.URL})
			return err
		},
		"a model":          func() error { _, err := e.TestModel(ctx, &v1.TestModelRequest{ModelId: id}); return err },
		"a web page":       func() error { _, err := e.Hub.ReadPage(ctx, inside.URL); return err },
		"a mail server":    func() error { _, err := e.ConnectAccount(ctx, login); return err },
		"a Zulip server":   func() error { _, err := e.ConnectAccount(ctx, zulipLogin); return err },
		"an IRC server":    func() error { _, err := e.ConnectAccount(ctx, ircLogin); return err },
		"a Bluesky server": func() error { _, err := e.ConnectAccount(ctx, blueskyLogin); return err },
	}
	// At home, all of it works.
	for name, call := range calls {
		if err := call(); err != nil {
			t.Errorf("%s at home = %v", name, err)
		}
	}
	e.Site = Must(hub.ParseSite(appURL, apiURL))(t)
	e.Restart()
	for len(reached) > 0 {
		<-reached
	}
	calls["a calendar"] = func() error {
		_, err := e.AddCalendar(ctx, &v1.AddCalendarRequest{Url: inside.URL + "/a.ics"})
		return err
	}
	const want = "this Tutti server connects to public addresses only"
	for name, call := range calls {
		if err := call(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if len(reached) > 0 {
		t.Errorf("a request reached %s", <-reached)
	}
	// The account that was connected before does not connect now.
	e.Eventually("the saved accounts stop", func() bool {
		stopped := 0
		for _, a := range Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts {
			if strings.Contains(a.Error, want) {
				stopped++
			}
		}
		return stopped == 4
	})
}

func TestLimitOfARequest(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	_, visitor := browser(t, e)
	_, err := visitor.LogIn(ctx, &v1.LogInRequest{Name: strings.Repeat("x", 65<<10)})
	wantCode(t, err, connect.CodeResourceExhausted)
	_, err = e.SaveModel(ctx, &v1.SaveModelRequest{ApiKey: strings.Repeat("x", 33<<20)})
	wantCode(t, err, connect.CodeResourceExhausted)
}

func TestASlowBodyEnds(t *testing.T) {
	t.Parallel()
	left := make(chan error, 1)
	server := httptest.NewServer(hub.Within(200*time.Millisecond, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		err := json.NewDecoder(r.Body).Decode(&in)
		if err != nil {
			left <- err
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = r.Body.Read(make([]byte, 1))
		// An answer can continue for longer than the limit.
		select {
		case <-r.Context().Done():
			left <- r.Context().Err()
		case <-time.After(500 * time.Millisecond):
			left <- nil
		}
	})))
	t.Cleanup(server.Close)
	for body, good := range map[string]bool{`{"name":"Tom"}`: true, `{"name":`: false} {
		conn := Must((&net.Dialer{}).DialContext(t.Context(), "tcp", server.Listener.Addr().String()))(t)
		if _, err := conn.Write([]byte("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 14\r\n\r\n" + body)); err != nil {
			t.Fatal(err)
		}
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if err := <-left; (err == nil) != good || (res.StatusCode == http.StatusOK) != good {
			t.Errorf("%s = %d, %v", body, res.StatusCode, err)
		}
		_ = conn.Close()
	}
}
