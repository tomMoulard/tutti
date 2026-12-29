package hub_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/email"
	"github.com/tomMoulard/tutti/internal/connector/email/mailtest"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func googleHub(t *testing.T) (*Env, *mailtest.Google) {
	t.Helper()
	e := StartReal(t)
	_, err := e.ConnectAccount(t.Context(), &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Google{Google: &v1.GoogleLogin{}}})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if Must(e.ListAccounts(t.Context(), &v1.ListAccountsRequest{}))(t).Google {
		t.Error("a sign-in without a registration")
	}
	s, _ := mailServer(t)
	page := s.Google()
	server := httptest.NewServer(page)
	t.Cleanup(server.Close)
	e.Google = email.NewGoogle("id", "secret", "http://localhost/google")
	e.Google.AuthURL, e.Google.TokenURL, e.Google.IMAP, e.Google.SMTP = server.URL+"/auth", server.URL+"/token", s.IMAP, s.SMTP
	page.Scope.Store("https://mail.google.com/")
	e.Restart()
	if !Must(e.ListAccounts(t.Context(), &v1.ListAccountsRequest{}))(t).Google {
		t.Error("no sign-in with a registration")
	}
	return e, page
}

func TestGoogleSignIn(t *testing.T) {
	t.Parallel()
	e, page := googleHub(t)
	do := func(in *v1.GoogleLogin) (*v1.ConnectAccountResponse, error) {
		return e.ConnectAccount(t.Context(), &v1.ConnectAccountRequest{AccountName: "Side project", Login: &v1.ConnectAccountRequest_Google{Google: in}})
	}
	wait := &v1.GoogleLogin{Wait: true}
	start := func() string {
		t.Helper()
		step := Must(do(&v1.GoogleLogin{Name: "Tom"}))(t)
		u, err := url.Parse(step.Url)
		if err != nil || step.Next != v1.LoginStep_LOGIN_STEP_BROWSER {
			t.Fatalf("step = %v", step)
		}
		return u.Query().Get("state")
	}
	back := func(client *http.Client, state, code, problem string) string {
		t.Helper()
		res, err := client.PostForm(e.URL+"/google", url.Values{"state": {state}, "code": {code}, "error": {problem}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		text, _ := io.ReadAll(res.Body)
		if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("answer = %d %v", res.StatusCode, res.Header)
		}
		return string(text)
	}
	contains := func(text, want string) {
		t.Helper()
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in %q", want, text)
		}
	}
	stranger := http.DefaultClient

	_, err := do(wait)
	wantCode(t, err, connect.CodeFailedPrecondition)
	contains(back(e.HTTP, "unknown", "right", ""), "This sign-in ended")

	// The first visit has no session, and it repeats nothing as HTML.
	res, err := stranger.Get(e.URL + `/google?state=%22%3E%3Cb%3E&code=x`)
	if err != nil {
		t.Fatal(err)
	}
	text, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	contains(string(text), `value="&#34;&gt;&lt;b&gt;"`)

	contains(back(e.HTTP, start(), "", "access_denied"), "not connected")
	_, err = do(wait)
	wantCode(t, err, connect.CodeInvalidArgument)

	page.Scope.Store("openid")
	contains(back(e.HTTP, start(), "right", ""), "permission to read and send")
	page.Scope.Store("https://mail.google.com/")
	if _, err = do(wait); err == nil {
		t.Error("a login without the permission")
	}

	// A browser without the session of the user gets a code. It connects nothing.
	code := regexp.MustCompile(`(\d{3} \d{3})<`)
	state := start()
	shown := code.FindStringSubmatch(back(stranger, state, "right", ""))
	if shown == nil {
		t.Fatal("no code")
	}
	contains(back(stranger, state, "right", ""), "did its work already")
	if step := Must(do(wait))(t); step.Next != v1.LoginStep_LOGIN_STEP_CODE {
		t.Fatalf("step = %v", step)
	}
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_DISCONNECTED)
	_, err = do(&v1.GoogleLogin{Code: "wrong"})
	wantCode(t, err, connect.CodeInvalidArgument)
	Must(do(&v1.GoogleLogin{Code: shown[1]}))(t)
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_CONNECTED)
	_, err = do(&v1.GoogleLogin{Code: shown[1]})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// Nobody can try all the codes.
	back(stranger, start(), "right", "")
	for range 4 {
		_, err = do(&v1.GoogleLogin{Code: "x"})
		wantCode(t, err, connect.CodeInvalidArgument)
	}
	for range 2 {
		_, err = do(&v1.GoogleLogin{Code: "x"})
		wantCode(t, err, connect.CodeFailedPrecondition)
	}

	// The browser of the user needs no code, and a different user is a stranger.
	Must(e.DisconnectAccount(t.Context(), &v1.DisconnectAccountRequest{Network: "email"}))(t)
	contains(back(e.HTTP, start(), "right", ""), "me@example.com is in Tutti now")
	if step := Must(do(wait))(t); step.Next != v1.LoginStep_LOGIN_STEP_UNSPECIFIED {
		t.Fatalf("step = %v", step)
	}
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_CONNECTED)
	if _, err := e.Pool.Exec(t.Context(), "INSERT INTO owner (id, name) VALUES ('second', 'Zoé')"); err != nil {
		t.Fatal(err)
	}
	if text := back(e.As("second").HTTP, start(), "right", ""); !code.MatchString(text) {
		t.Errorf("a different user gets %q", text)
	}

	// The permission stays after a restart, until Google ends it.
	e.Restart()
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_CONNECTED)
	page.Ended.Store(true)
	e.Restart()
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_FAILED)
	contains(emailAccount(t, e).Error, "sign in with Google again")
}
