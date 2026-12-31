package apple_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tomMoulard/tutti/internal/apple"
	"github.com/tomMoulard/tutti/internal/apple/appletest"
)

const redirect = "https://api.example.com/apple"

func TestAppleTellsWhoItIs(t *testing.T) {
	t.Parallel()
	s, ctx := appletest.StartLogin(t, redirect), t.Context()
	page := s.Login.LoginPage("state", "nonce", "")
	u, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(u.RawQuery, "scope=name%20email") {
		t.Errorf("Apple does not know this scope: %s", u.RawQuery)
	}
	for key, want := range map[string]string{
		"client_id": "app.example.login", "redirect_uri": redirect, "response_type": "code", "response_mode": "form_post",
		"scope": "name email", "state": "state", "nonce": "nonce",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q", key, got)
		}
	}
	res, err := http.Get(page)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	who, err := s.Login.Who(ctx, "right", "nonce", "")
	if err != nil || who.Subject != "001234.abc" || who.Address != "maya@privaterelay.example" {
		t.Errorf("who = %+v, %v", who, err)
	}
	s.Change.Store(map[string]any{"email": ""})
	if who, err := s.Login.Who(ctx, "right", "nonce", ""); err != nil || who.Address != "Your Apple account" {
		t.Errorf("without an address = %+v, %v", who, err)
	}
	fails := func(what, code, nonce, want string) {
		t.Helper()
		if _, err := s.Login.Who(ctx, code, nonce, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v", what, err)
		}
	}
	fails("a different login", "right", "other", "it is for a different login")
	s.Change.Store(map[string]any{"iss": "https://accounts.google.com"})
	fails("a token of Google", "right", "nonce", "it does not come from Apple")
	fails("a wrong code", "wrong", "nonce", "invalid_grant")
	s.Login.Team = "OTHER"
	fails("a wrong team", "right", "nonce", "invalid_client")
	s.Login.TokenURL = "http://127.0.0.1:1/"
	fails("no answer", "right", "nonce", "does not answer")
	s.Login.TokenURL = "http://\x00"
	fails("a wrong address", "right", "nonce", "invalid")
}

func TestNewLogin(t *testing.T) {
	t.Parallel()
	good := appletest.StartLogin(t, redirect).Login.Registration
	with := func(change func(*apple.Registration)) apple.Registration {
		r := good
		change(&r)
		return r
	}
	if l, err := apple.NewLogin(with(func(r *apple.Registration) { r.Key = " " })); l != nil || err != nil {
		t.Errorf("without a key = %v, %v", l, err)
	}
	for name, r := range map[string]apple.Registration{
		"no Services ID": with(func(r *apple.Registration) { r.ID = "" }),
		"no team":        with(func(r *apple.Registration) { r.Team = "" }),
		"no key ID":      with(func(r *apple.Registration) { r.KeyID = "" }),
		"a wrong key":    with(func(r *apple.Registration) { r.Key = "a secret!" }),
	} {
		if l, err := apple.NewLogin(r); l != nil || err == nil || strings.Contains(err.Error(), "a secret") {
			t.Errorf("%s = %v, %v", name, l, err)
		}
	}
}

func TestNameIn(t *testing.T) {
	t.Parallel()
	for user, want := range map[string]string{
		appletest.Form("", "", "Maya", "Lind").Get("user"): "Maya Lind",
		appletest.Form("", "", "Maya", "").Get("user"):     "Maya",
		"":         "",
		"not JSON": "",
	} {
		if got := apple.NameIn(user); got != want {
			t.Errorf("NameIn(%q) = %q", user, got)
		}
	}
}
