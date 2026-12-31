package hub_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/connector/email"
	"github.com/tomMoulard/tutti/internal/connector/email/mailtest"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// googleDevice is a browser or an app with its own cookies.
type googleDevice struct {
	t   *testing.T
	e   *Env
	web *http.Client
	api tuttiv1connect.UserServiceClient
}

// loginHub starts a hub with a registration at a simulated Google.
func loginHub(t *testing.T) (*Env, *mailtest.Google, func() googleDevice) {
	t.Helper()
	e := StartReal(t)
	mail := Must(mailtest.Start("maya@example.com", "secret"))(t)
	t.Cleanup(mail.Close)
	page := mail.Google()
	server := httptest.NewServer(page)
	t.Cleanup(server.Close)
	e.Google = email.NewGoogle("id", "secret", "http://localhost/google")
	e.Google.AuthURL, e.Google.TokenURL = server.URL+"/auth", server.URL+"/token"
	e.Restart()
	return e, page, func() googleDevice {
		web, api := browser(t, e)
		return googleDevice{t, e, web, api}
	}
}

// start opens the page of Google, and returns the state that comes back.
func (d googleDevice) start(password string) string {
	d.t.Helper()
	page := Must(d.api.StartGoogle(d.t.Context(), &v1.StartGoogleRequest{Password: password}))(d.t).Url
	if code := status(d.t, d.web, page, ""); code != http.StatusOK {
		d.t.Fatalf("the page of Google = %d", code)
	}
	return Must(url.Parse(page))(d.t).Query().Get("state")
}

// back is the return from Google in this browser.
func (d googleDevice) back(state, code string) string {
	d.t.Helper()
	res, err := d.web.PostForm(d.e.URL+"/google", url.Values{"state": {state}, "code": {code}})
	if err != nil {
		d.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	return string(Must(io.ReadAll(res.Body))(d.t))
}

func (d googleDevice) finish(code, name string) (*v1.FinishGoogleResponse, error) {
	return d.api.FinishGoogle(d.t.Context(), &v1.FinishGoogleRequest{Code: code, Name: name})
}

// enter does a complete login in one browser.
func (d googleDevice) enter(password, name string) *v1.User {
	d.t.Helper()
	d.back(d.start(password), "right")
	return Must(d.finish("", name))(d.t).User
}

func (d googleDevice) session() *v1.GetSessionResponse {
	d.t.Helper()
	return Must(d.api.GetSession(d.t.Context(), &v1.GetSessionRequest{}))(d.t)
}

// key returns the cookie of the login with Google.
func (d googleDevice) key() string {
	for _, c := range d.web.Jar.Cookies(Must(url.Parse(d.e.URL))(d.t)) {
		if strings.HasSuffix(c.Name, "_google") {
			return c.Value
		}
	}
	return ""
}

var shownCode = regexp.MustCompile(`<h1>(\d{4} \d{4})</h1>`)

func TestGoogleLoginNeedsARegistration(t *testing.T) {
	t.Parallel()
	e := StartReal(t)
	_, api := browser(t, e)
	if Must(api.GetSession(t.Context(), &v1.GetSessionRequest{}))(t).Google {
		t.Error("a visitor sees Google")
	}
	_, err := api.StartGoogle(t.Context(), &v1.StartGoogleRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestGoogleCreatesTheFirstAccount(t *testing.T) {
	t.Parallel()
	_, page, device := loginHub(t)
	ctx, d := t.Context(), device()
	if s := d.session(); !s.NeedsSetUp || !s.Google {
		t.Fatalf("session = %v", s)
	}
	d.back(d.start(""), "right")
	if got := Must(d.finish("", ""))(t); got.Next != v1.GoogleStep_GOOGLE_STEP_NAME || got.Name != "Maya Google" || got.User != nil {
		t.Fatalf("step = %v", got)
	}
	_, err := d.finish("", strings.Repeat("a", 65))
	wantCode(t, err, connect.CodeInvalidArgument)
	if u := Must(d.finish("", "Maya"))(t).User; !u.GetAdmin() || u.Name != "Maya" {
		t.Errorf("user = %v", u)
	}
	if u := d.session().User; u.GetName() != "Maya" {
		t.Errorf("session of %v", u)
	}
	_, err = d.finish("", "Again")
	wantCode(t, err, connect.CodeFailedPrecondition)

	// Without a password, the account still belongs to somebody.
	stranger := device()
	if stranger.session().NeedsSetUp {
		t.Error("a visitor can take the first account")
	}
	_, err = stranger.api.SetUp(ctx, &v1.SetUpRequest{Name: "Eve", Password: password})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = stranger.api.LogIn(ctx, &v1.LogInRequest{Name: "Maya"})
	wantCode(t, err, connect.CodePermissionDenied)

	// Google logs in on a second device, also when the sign-up is closed.
	Must(d.api.SetSignUp(ctx, &v1.SetSignUpRequest{Closed: true}))(t)
	devices := func() int { return len(Must(d.api.ListDevices(ctx, &v1.ListDevicesRequest{}))(t).Devices) }
	before, second := devices(), device()
	if u := second.enter("", ""); u.GetName() != "Maya" {
		t.Errorf("second device = %v", u)
	}
	if n := devices(); n != before+1 {
		t.Errorf("%d devices, and %d before", n, before)
	}
	page.Subject.Store("a stranger")
	stranger.back(stranger.start(""), "right")
	_, err = stranger.finish("", "Eve")
	wantCode(t, err, connect.CodePermissionDenied)
	if !strings.Contains(err.Error(), "connect Google in the settings") {
		t.Errorf("error = %v", err)
	}
}

// The return in a different browser gives no session to the browser that
// started, because a stranger can start a login and send its page to a person.
func TestGoogleLoginInADifferentBrowser(t *testing.T) {
	t.Parallel()
	_, _, device := loginHub(t)
	device().enter("", "Maya")

	attacker, victim := device(), device()
	state := attacker.start("")
	shown := shownCode.FindStringSubmatch(victim.back(state, "right"))
	if shown == nil {
		t.Fatal("no code for a different browser")
	}
	if got := Must(attacker.finish("", ""))(t); got.Next != v1.GoogleStep_GOOGLE_STEP_CODE || got.User != nil {
		t.Fatalf("step = %v", got)
	}
	if u := attacker.session().User; u != nil {
		t.Fatalf("the attacker is %v", u)
	}
	// A right code from a browser that did not start the login is worth nothing.
	_, err := victim.finish(shown[1], "")
	wantCode(t, err, connect.CodeFailedPrecondition)
	for range 4 {
		_, err = attacker.finish("wrong", "")
		wantCode(t, err, connect.CodeInvalidArgument)
	}
	_, err = attacker.finish("wrong", "")
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = attacker.finish(shown[1], "")
	wantCode(t, err, connect.CodeFailedPrecondition)

	// The person with an app enters the code, and it counts for the later steps.
	app, outside := device(), device()
	shown = shownCode.FindStringSubmatch(outside.back(app.start(""), "right"))
	if u := Must(app.finish(shown[1], ""))(t).User; u.GetName() != "Maya" {
		t.Errorf("user = %v", u)
	}
	if u := outside.session().User; u != nil {
		t.Errorf("the browser outside is %v", u)
	}
}

func TestGoogleNeverTakesAUser(t *testing.T) {
	t.Parallel()
	e, page, device := loginHub(t)
	ctx := t.Context()
	first := device()
	Must(first.api.SetUp(ctx, &v1.SetUpRequest{Name: "Maya Google", Password: password}))(t)

	// The same name, and later the same address, are not the same user.
	d := device()
	d.back(d.start(""), "right")
	if got := Must(d.finish("", ""))(t); got.Next != v1.GoogleStep_GOOGLE_STEP_NAME {
		t.Fatalf("step = %v", got)
	}
	_, err := d.finish("", "Maya Google")
	wantCode(t, err, connect.CodeAlreadyExists)
	u := Must(d.finish("", "Second"))(t).User
	if u.GetAdmin() {
		t.Errorf("user = %v", u)
	}
	page.Subject.Store("other")
	third := device()
	third.back(third.start(""), "right")
	if got := Must(third.finish("", ""))(t); got.Next != v1.GoogleStep_GOOGLE_STEP_NAME {
		t.Errorf("the same address = %v", got)
	}

	// One Google account logs in one user only.
	page.Subject.Store("1234567890")
	first.back(first.start(password), "right")
	_, err = first.finish("", "")
	wantCode(t, err, connect.CodeAlreadyExists)

	// A removed user leaves nothing.
	Must(first.api.RemoveUser(ctx, &v1.RemoveUserRequest{UserId: u.Id}))(t)
	if got := device().enter("", "Third"); got.GetId() == u.Id || got.GetName() != "Third" {
		t.Errorf("after the removal = %v", got)
	}

	// The person at the computer of the hub removes each login of the first user.
	if err := hub.ForgetFirstPassword(ctx, e.Pool); err != nil {
		t.Fatal(err)
	}
	if !device().session().NeedsSetUp {
		t.Error("the first account still has a login")
	}
}

func TestUserConnectsGoogle(t *testing.T) {
	t.Parallel()
	_, _, device := loginHub(t)
	ctx := t.Context()
	d := device()
	Must(d.api.SetUp(ctx, &v1.SetUpRequest{Name: "Tom", Password: password}))(t)
	account := func() *v1.ListDevicesResponse { return Must(d.api.ListDevices(ctx, &v1.ListDevicesRequest{}))(t) }
	if a := account(); a.NoPassword || !a.Google || a.GoogleAddress != "" || a.PasswordChangedAt == nil {
		t.Errorf("account = %v", a)
	}
	_, err := d.api.StartGoogle(ctx, &v1.StartGoogleRequest{Password: "wrong"})
	wantCode(t, err, connect.CodePermissionDenied)
	d.enter(password, "")
	if a := account(); a.GoogleAddress != "maya@example.com" {
		t.Errorf("account = %v", a)
	}
	other := device()
	if u := other.enter("", ""); u.GetName() != "Tom" {
		t.Errorf("Google logs in %v", u)
	}

	// The user of the visit changed in the meantime.
	d.back(d.start(""), "right")
	Must(d.api.LogOut(ctx, &v1.LogOutRequest{}))(t)
	_, err = d.finish("", "")
	wantCode(t, err, connect.CodeUnauthenticated)
	Must(d.api.SignUp(ctx, &v1.SignUpRequest{Name: "Ana", Password: password}))(t)
	_, err = d.finish("", "")
	wantCode(t, err, connect.CodeFailedPrecondition)
	Must(d.api.LogIn(ctx, &v1.LogInRequest{Name: "Tom", Password: password}))(t)

	_, err = d.api.DisconnectGoogle(ctx, &v1.DisconnectGoogleRequest{Password: "wrong"})
	wantCode(t, err, connect.CodePermissionDenied)
	Must(d.api.DisconnectGoogle(ctx, &v1.DisconnectGoogleRequest{Password: password}))(t)
	if a := account(); a.GoogleAddress != "" {
		t.Errorf("account = %v", a)
	}
	late := device()
	late.back(late.start(""), "right")
	if got := Must(late.finish("", ""))(t); got.Next != v1.GoogleStep_GOOGLE_STEP_NAME {
		t.Errorf("a disconnected account = %v", got)
	}

	// Two devices connect at the same time, and the first one wins.
	one, two := d.start(password), other.start(password)
	other.back(two, "right")
	Must(other.finish("", ""))(t)
	d.back(one, "right")
	_, err = d.finish("", "")
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestUserWithoutAPassword(t *testing.T) {
	t.Parallel()
	e, page, device := loginHub(t)
	ctx, d := t.Context(), device()
	d.enter("", "Maya")
	a := Must(d.api.ListDevices(ctx, &v1.ListDevicesRequest{}))(t)
	if !a.NoPassword || a.PasswordChangedAt != nil {
		t.Errorf("account = %v", a)
	}
	_, err := d.api.DisconnectGoogle(ctx, &v1.DisconnectGoogleRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
	set := &v1.ChangePasswordRequest{New: password}
	_, err = d.api.ChangePassword(ctx, set)
	wantCode(t, err, connect.CodePermissionDenied)
	_, err = d.api.DeleteMyData(ctx, &v1.DeleteMyDataRequest{})
	wantCode(t, err, connect.CodePermissionDenied)

	// A different Google account confirms nothing.
	page.Subject.Store("other")
	d.back(d.start(""), "right")
	_, err = d.finish("", "")
	wantCode(t, err, connect.CodeInvalidArgument)
	page.Subject.Store("1234567890")

	// The confirmation is for one session, and for some minutes.
	second := device()
	second.enter("", "")
	d.enter("", "")
	_, err = second.api.ChangePassword(ctx, set)
	wantCode(t, err, connect.CodePermissionDenied)
	e.Server.EndGoogleVisits()
	_, err = d.api.ChangePassword(ctx, set)
	wantCode(t, err, connect.CodePermissionDenied)
	d.enter("", "")
	Must(d.api.DeleteMyData(ctx, &v1.DeleteMyDataRequest{}))(t)
	Must(d.api.ChangePassword(ctx, set))(t)
	Must(d.api.DisconnectGoogle(ctx, &v1.DisconnectGoogleRequest{Password: password}))(t)
	Must(device().api.LogIn(ctx, &v1.LogInRequest{Name: "Maya", Password: password}))(t)

	// The first user gives a password to a person who lost the Google account.
	guest := device()
	id := guest.enter("", "Guest").Id
	Must(d.api.ResetPassword(ctx, &v1.ResetPasswordRequest{UserId: id, Password: password}))(t)
	Must(device().api.LogIn(ctx, &v1.LogInRequest{Name: "Guest", Password: password}))(t)
}

func TestGoogleLoginFails(t *testing.T) {
	t.Parallel()
	e, page, device := loginHub(t)
	d := device()
	_, err := d.finish("", "")
	wantCode(t, err, connect.CodeFailedPrecondition)

	fails := func(what, code string) {
		t.Helper()
		if text := d.back(d.start(""), code); !strings.Contains(text, "You are not logged in") {
			t.Errorf("%s: %s", what, text)
		}
		if _, err := d.finish("", "Maya"); err == nil {
			t.Errorf("%s: no error", what)
		}
		if _, err := d.finish("", "Maya"); connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("%s: a second try = %v", what, err)
		}
	}
	fails("a refusal", "")
	fails("a wrong code", "wrong")
	for key, bad := range map[string]any{"iss": "https://evil.example", "aud": "other", "exp": 1, "nonce": "other", "sub": ""} {
		page.Change.Store(map[string]any{key: bad})
		fails(key, "right")
	}
	page.Change.Store(map[string]any{})

	// Too old, and a second return.
	state := d.start("")
	e.Server.EndGoogleVisits()
	if text := d.back(state, "right"); !strings.Contains(text, "This sign-in ended") {
		t.Errorf("an old login = %s", text)
	}
	state = d.start("")
	d.back(state, "right")
	if text := d.back(state, "right"); !strings.Contains(text, "did its work already") {
		t.Errorf("a second return = %s", text)
	}
}

func TestGoogleLoginsAreLimited(t *testing.T) {
	t.Parallel()
	e, _, device := loginHub(t)
	d := device()
	for range 12 { // A new try of one browser replaces the last one.
		d.start("")
	}
	for range 9 {
		device().start("")
	}
	_, err := device().api.StartGoogle(t.Context(), &v1.StartGoogleRequest{})
	wantCode(t, err, connect.CodeResourceExhausted)
	e.Server.EndGoogleVisits()
	device().start("")
}

func TestGoogleLoginTellsAProblem(t *testing.T) {
	t.Parallel()
	e, page, device := loginHub(t)
	ctx, api := t.Context(), e.Server.Users()
	first := device()
	Must(first.api.SetUp(ctx, &v1.SetUpRequest{Name: "Tom", Password: password}))(t)
	session := func(id string) string { return Must(e.Server.OpenSession(ctx, id))(t) }
	n := 0
	finish := func(id, name string) func() func(context.Context) error {
		return func() func(context.Context) error {
			n++
			e.Server.EndGoogleVisits()
			page.Subject.Store(strings.Repeat("s", n))
			token, d := session(hub.FirstUser), device()
			if id == "" {
				token = ""
			} else {
				Must(first.api.DisconnectGoogle(ctx, &v1.DisconnectGoogleRequest{Password: password}))(t)
				Must(d.api.LogIn(ctx, &v1.LogInRequest{Name: "Tom", Password: password}))(t)
			}
			d.back(d.start(password), "right")
			return func(ctx context.Context) error {
				_, err := api.FinishGoogle(hub.WithGoogle(ctx, d.key(), token), &v1.FinishGoogleRequest{Name: strings.Repeat(name, n)})
				return err
			}
		}
	}
	t.Run("a new user", func(t *testing.T) { EachFault(t, finish("", "x")) })
	t.Run("connect", func(t *testing.T) { EachFault(t, finish(hub.FirstUser, "")) })
	t.Run("confirm", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			e.Server.EndGoogleVisits()
			d := device()
			Must(d.api.LogIn(ctx, &v1.LogInRequest{Name: "Tom", Password: password}))(t)
			d.back(d.start(""), "right")
			token := session(hub.FirstUser)
			return func(ctx context.Context) error {
				_, err := api.FinishGoogle(hub.WithGoogle(ctx, d.key(), token), &v1.FinishGoogleRequest{})
				return err
			}
		})
	})
	t.Run("log in", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			e.Server.EndGoogleVisits()
			d := device()
			d.back(d.start(""), "right")
			return func(ctx context.Context) error {
				_, err := api.FinishGoogle(hub.WithGoogle(ctx, d.key(), ""), &v1.FinishGoogleRequest{})
				return err
			}
		})
	})
	t.Run("start", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			token := session(hub.FirstUser)
			return func(ctx context.Context) error {
				_, err := api.StartGoogle(hub.WithSession(ctx, token), &v1.StartGoogleRequest{Password: password})
				return err
			}
		})
	})
	t.Run("disconnect", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			token := session(hub.FirstUser)
			return func(ctx context.Context) error {
				_, err := api.DisconnectGoogle(hub.WithSession(ctx, token), &v1.DisconnectGoogleRequest{Password: password})
				return err
			}
		})
	})
	t.Run("the end of the request", func(t *testing.T) {
		d := device()
		d.start("")
		short, stop := context.WithCancel(ctx)
		stop()
		if _, err := api.FinishGoogle(hub.WithGoogle(short, d.key(), ""), &v1.FinishGoogleRequest{}); err == nil {
			t.Error("no error")
		}
	})
}
