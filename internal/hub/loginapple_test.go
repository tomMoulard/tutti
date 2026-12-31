package hub_test

import (
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/apple/appletest"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const withApple = v1.LoginWith_LOGIN_WITH_APPLE

// appleDevice is a browser that logs in with Apple.
type appleDevice struct{ googleDevice }

// appleHub starts a hub with a registration at a simulated Google and Apple.
func appleHub(t *testing.T) (*appletest.Login, func() appleDevice) {
	t.Helper()
	e, _, device := loginHub(t)
	page := appletest.StartLogin(t, "http://localhost/apple")
	e.AppleLogin = page.Login
	e.Restart()
	return page, func() appleDevice { return appleDevice{device()} }
}

func (d appleDevice) start(password string) string {
	d.t.Helper()
	page := Must(d.api.StartLogin(d.t.Context(), &v1.StartLoginRequest{With: withApple, Password: password}))(d.t).Url
	if code := status(d.t, d.web, page, ""); code != http.StatusOK {
		d.t.Fatalf("the page of Apple = %d", code)
	}
	return Must(url.Parse(page))(d.t).Query().Get("state")
}

var formField = regexp.MustCompile(`name="(\w+)" value="([^"]*)"`)

// back is the return from Apple in this browser: the form of Apple, then the
// same values from the page of the hub.
func (d appleDevice) back(form url.Values) string {
	d.t.Helper()
	page := d.send("/apple", form, "Origin", "https://appleid.apple.com", "Sec-Fetch-Site", "cross-site")
	if !strings.Contains(page, `action="/apple/back"`) {
		d.t.Fatalf("the page after Apple = %s", page)
	}
	again := url.Values{}
	for _, field := range formField.FindAllStringSubmatch(page, -1) {
		again.Set(field[1], field[2])
	}
	return d.send("/apple/back", again)
}

func (d appleDevice) send(path string, form url.Values, headers ...string) string {
	d.t.Helper()
	r := Must(http.NewRequestWithContext(d.t.Context(), http.MethodPost, d.e.URL+path, strings.NewReader(form.Encode())))(d.t)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	res, err := d.web.Do(r)
	if err != nil {
		d.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	return string(Must(io.ReadAll(res.Body))(d.t))
}

// enter does a complete login in one browser.
func (d appleDevice) enter(password, name string) *v1.User {
	d.t.Helper()
	d.back(appletest.Form(d.start(password), "right", "", ""))
	return Must(d.finish("", name))(d.t).User
}

func (d appleDevice) account() *v1.ListDevicesResponse {
	d.t.Helper()
	return Must(d.api.ListDevices(d.t.Context(), &v1.ListDevicesRequest{}))(d.t)
}

func TestAppleCreatesTheFirstAccount(t *testing.T) {
	t.Parallel()
	_, device := appleHub(t)
	d := device()
	if s := d.session(); !s.Apple || !s.Google || !s.NeedsSetUp {
		t.Fatalf("session = %v", s)
	}
	text := d.back(appletest.Form(d.start(""), "right", "Maya", "Lind"))
	if !strings.Contains(text, "Tutti continues with maya@privaterelay.example") {
		t.Errorf("the page after the login = %s", text)
	}
	if got := Must(d.finish("", ""))(t); got.Next != v1.EntryStep_ENTRY_STEP_NAME || got.Name != "Maya Lind" {
		t.Fatalf("step = %v", got)
	}
	if u := Must(d.finish("", "Maya"))(t).User; !u.GetAdmin() {
		t.Errorf("user = %v", u)
	}
	other := device()
	if other.session().NeedsSetUp {
		t.Error("a visitor can take the first account")
	}
	if u := other.enter("", ""); u.GetName() != "Maya" {
		t.Errorf("Apple logs in %v", u)
	}
	if a := d.account(); !a.NoPassword || a.AppleAddress != "maya@privaterelay.example" || a.GoogleAddress != "" {
		t.Errorf("account = %v", a)
	}
}

// The browser of a different person gets a code, and never the session.
func TestAppleInADifferentBrowser(t *testing.T) {
	t.Parallel()
	_, device := appleHub(t)
	app, outside := device(), device()
	shown := shownCode.FindStringSubmatch(outside.back(appletest.Form(app.start(""), "right", "", "")))
	if shown == nil {
		t.Fatal("no code for a different browser")
	}
	if got := Must(app.finish("", ""))(t); got.Next != v1.EntryStep_ENTRY_STEP_CODE {
		t.Fatalf("step = %v", got)
	}
	if u := Must(app.finish(shown[1], "Maya"))(t).User; u.GetName() != "Maya" {
		t.Errorf("user = %v", u)
	}
	if u := outside.session().User; u != nil {
		t.Errorf("the browser outside is %v", u)
	}
}

func TestUserConnectsGoogleAndApple(t *testing.T) {
	t.Parallel()
	page, device := appleHub(t)
	ctx, d := t.Context(), device()
	Must(d.api.SetUp(ctx, &v1.SetUpRequest{Name: "Tom", Password: password}))(t)
	_, err := d.api.StartLogin(ctx, &v1.StartLoginRequest{With: withApple, Password: "wrong"})
	wantCode(t, err, connect.CodePermissionDenied)
	d.enter(password, "")
	d.googleDevice.enter(password, "")
	if a := d.account(); a.AppleAddress != "maya@privaterelay.example" || a.GoogleAddress != "maya@example.com" {
		t.Errorf("account = %v", a)
	}

	// The same ID at the other service is a different person.
	page.Subject.Store("1234567890")
	stranger := device()
	stranger.back(appletest.Form(stranger.start(""), "right", "", ""))
	if got := Must(stranger.finish("", ""))(t); got.Next != v1.EntryStep_ENTRY_STEP_NAME {
		t.Errorf("the ID of Google at Apple = %v", got)
	}
	// The connected account confirms the user, and no other one does.
	d.back(appletest.Form(d.start(""), "right", "", ""))
	_, err = d.finish("", "")
	wantCode(t, err, connect.CodePermissionDenied)
	if !strings.Contains(err.Error(), "this is not your Apple account") {
		t.Errorf("error = %v", err)
	}
	page.Subject.Store("001234.abc")

	// One Apple account logs in one user only.
	guest := device()
	Must(guest.api.SignUp(ctx, &v1.SignUpRequest{Name: "Guest", Password: password}))(t)
	guest.back(appletest.Form(guest.start(password), "right", "", ""))
	_, err = guest.finish("", "")
	wantCode(t, err, connect.CodeAlreadyExists)

	// One service goes, and the other one stays.
	Must(d.api.DisconnectLogin(ctx, &v1.DisconnectLoginRequest{With: withApple, Password: password}))(t)
	if a := d.account(); a.AppleAddress != "" || a.GoogleAddress == "" {
		t.Errorf("without Apple = %v", a)
	}
	d.enter(password, "")
	Must(d.api.ChangePassword(ctx, &v1.ChangePasswordRequest{Current: password, New: password, DisconnectApple: true}))(t)
	if a := d.account(); a.AppleAddress != "" || a.GoogleAddress == "" {
		t.Errorf("after the new password = %v", a)
	}
}

func TestAppleConfirmsAUserWithoutAPassword(t *testing.T) {
	t.Parallel()
	page, device := appleHub(t)
	ctx, d := t.Context(), device()
	d.enter("", "Maya")
	set := &v1.ChangePasswordRequest{New: password}
	_, err := d.api.ChangePassword(ctx, set)
	wantCode(t, err, connect.CodePermissionDenied)
	d.enter("", "")
	Must(d.api.ChangePassword(ctx, set))(t)

	// A password that the first user gives also disconnects Apple.
	page.Subject.Store("a guest")
	guest := device()
	id := guest.enter("", "Guest").Id
	Must(d.api.ResetPassword(ctx, &v1.ResetPasswordRequest{UserId: id, Password: password}))(t)
	late := device()
	late.back(appletest.Form(late.start(""), "right", "", ""))
	if got := Must(late.finish("", ""))(t); got.Next != v1.EntryStep_ENTRY_STEP_NAME {
		t.Errorf("Apple still logs in after ResetPassword: %v", got)
	}
}

func TestAppleLoginFails(t *testing.T) {
	t.Parallel()
	_, device := appleHub(t)
	d := device()
	_, err := d.api.StartLogin(t.Context(), &v1.StartLoginRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
	form := appletest.Form(d.start(""), "", "", "")
	form.Set("error", "user_cancelled_authorize")
	if text := d.back(form); !strings.Contains(text, "you did not permit the access") {
		t.Errorf("a refusal = %s", text)
	}
	// Only the form of Apple comes from a different site.
	if text := d.send("/apple/back", form, "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"); !strings.Contains(text, "cross-origin") {
		t.Errorf("a different site = %s", text)
	}
}
