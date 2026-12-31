package email

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/email/mailtest"
)

func startGoogle(t *testing.T) (*mailtest.Server, *mailtest.Google, *Google) {
	t.Helper()
	s, _ := start(t)
	page := s.Google()
	server := httptest.NewServer(page)
	t.Cleanup(server.Close)
	g := NewGoogle("id", "secret", "https://hub.example/google")
	g.AuthURL, g.TokenURL, g.IMAP, g.SMTP = server.URL+"/auth", server.URL+"/token", s.IMAP, s.SMTP
	page.Scope.Store("openid " + mailScope)
	return s, page, g
}

func TestGooglePage(t *testing.T) {
	t.Parallel()
	if NewGoogle("id", "", "x") != nil {
		t.Error("a registration without a secret")
	}
	u, err := url.Parse(NewGoogle("id", "secret", "https://hub.example/google").Page("state", "me@example.com"))
	if err != nil || u.Host != "accounts.google.com" {
		t.Fatalf("%v, %v", u, err)
	}
	for key, want := range map[string]string{
		"client_id": "id", "redirect_uri": "https://hub.example/google", "response_type": "code", "access_type": "offline",
		"prompt": "select_account consent", "state": "state", "login_hint": "me@example.com", "scope": "openid email https://mail.google.com/",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q", key, got)
		}
	}
	if strings.Contains(u.String(), "secret") {
		t.Error("the page has the secret")
	}
}

func TestGoogleLogin(t *testing.T) {
	t.Parallel()
	s, page, g := startGoogle(t)
	ctx := t.Context()
	login, err := g.Finish(ctx, "right", "Tom")
	must(t, err)
	if login.Address != "me@example.com" || login.Refresh != "lasting" || login.Name != "Tom" {
		t.Errorf("login = %+v", login)
	}
	must(t, Check(ctx, g.Use(login)))

	c := New(g.Use(login))
	next := listen(t, c)
	must(t, s.Receive("Sam <sam@example.com>", "Lunch", "Are you free?", ""))
	if m := next(); !strings.Contains(m.Body, "Are you free?") {
		t.Errorf("message = %+v", m)
	}
	if _, err := c.Send(ctx, connector.Outgoing{Ref: "r", ConversationID: "direct:sam@example.com", Body: "Yes"}); err != nil {
		t.Fatal(err)
	}
	if n := page.Tokens(); n != 3 {
		t.Errorf("%d tokens, want one for each of Finish, Check, and the connector", n)
	}

	page.Ended.Store(true)
	if err := Check(ctx, g.Use(login)); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("an ended permission = %v", err)
	}
	page.Ended.Store(false)
	s.RefuseTokens.Store(true)
	c = New(g.Use(login))
	if err := c.Run(ctx, func(context.Context, connector.Event) error { return nil }); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a refused token = %v", err)
	}
	if _, err := g.Use(login).dialSMTP(ctx); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a refused token for SMTP = %v", err)
	}
	// The hub lost its registration.
	if err := Check(ctx, (*Google)(nil).Use(login)); err == nil || errors.Is(err, connector.ErrLogin) {
		t.Errorf("without a registration = %v", err)
	}
	if err := (xoauth2{}); func() bool { _, err := err.Next([]byte("{")); return errors.Is(err, connector.ErrLogin) }() {
		t.Error("an unknown problem ends the login")
	}
}

// A connection ends before its token, and the next one reads only the new mail.
func TestGoogleRenewsTheConnection(t *testing.T) {
	t.Parallel()
	s, page, g := startGoogle(t)
	page.Seconds.Store(1)
	login, err := g.Finish(t.Context(), "right", "")
	must(t, err)
	must(t, s.Receive("Sam <sam@example.com>", "One", "First", ""))
	c := New(g.Use(login))
	c.renew = 300 * time.Millisecond
	next := listen(t, c)
	if m := next(); !strings.Contains(m.Body, "First") {
		t.Errorf("message = %+v", m)
	}
	for start, before := time.Now(), page.Tokens(); page.Tokens() < before+4; time.Sleep(20 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatal("no new connection")
		}
	}
	must(t, s.Receive("Sam <sam@example.com>", "Two", "Second", ""))
	if m := next(); !strings.Contains(m.Body, "Second") {
		t.Errorf("the message after a renewal = %+v", m)
	}
}

func TestGoogleRefuses(t *testing.T) {
	t.Parallel()
	_, page, g := startGoogle(t)
	ctx := t.Context()
	fails := func(what, want string) {
		t.Helper()
		if _, err := g.Finish(ctx, "right", ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v", what, err)
		}
	}
	if _, err := g.Finish(ctx, "wrong", ""); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a wrong code = %v", err)
	}
	page.Scope.Store("openid email")
	fails("no permission for the mail", "permission to read and send")
	g.Secret = "old"
	fails("a wrong secret", "invalid_client")
	g.TokenURL = "http://127.0.0.1:1/"
	fails("no answer", "does not answer")
	g.TokenURL = "http://\x00"
	fails("a wrong address", "invalid")
	for _, bad := range []string{"", "a.b.c", "a.e30.c"} {
		if a, err := addressOf(bad); err == nil {
			t.Errorf("addressOf(%q) = %q", bad, a)
		}
	}
}

func TestGoogleTellsWhoItIs(t *testing.T) {
	t.Parallel()
	_, page, g := startGoogle(t)
	ctx := t.Context()
	address := g.LoginPage("state", "nonce", "verifier")
	u, err := url.Parse(address)
	must(t, err)
	for key, want := range map[string]string{
		"scope": "openid email profile", "state": "state", "nonce": "nonce", "prompt": "select_account", "code_challenge_method": "S256",
		"code_challenge": "iMnq5o6zALKXGivsnlom_0F5_WYda32GHkxlV7mq7hQ", "access_type": "", "redirect_uri": "https://hub.example/google",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q", key, got)
		}
	}
	res, err := http.Get(address)
	must(t, err)
	must(t, res.Body.Close())
	who, err := g.Who(ctx, "right", "nonce", "verifier")
	must(t, err)
	if who.Subject != "1234567890" || who.Address != "me@example.com" || who.Name == "" {
		t.Errorf("who = %+v", who)
	}
	for name, call := range map[string]func() error{
		"a wrong verifier": func() error { _, err := g.Who(ctx, "right", "nonce", "other"); return err },
		"no verifier":      func() error { _, err := g.Who(ctx, "right", "nonce", ""); return err },
		"a wrong nonce":    func() error { _, err := g.Who(ctx, "right", "other", "verifier"); return err },
		"a token for a different app": func() error {
			page.Change.Store(map[string]any{"aud": "other"})
			_, err := g.Who(ctx, "right", "nonce", "verifier")
			return err
		},
	} {
		if call() == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
