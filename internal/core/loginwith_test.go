package core

import (
	"testing"
	"time"
)

func TestLoginClaims(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	good := LoginClaims{Issuer: "https://accounts.google.com", Audience: "id", Expires: now.Unix() + 1, Nonce: "n", Subject: "1", Address: "me@example.com"}
	for name, x := range map[string]struct {
		change func(*LoginClaims)
		want   string
	}{
		"good":                 {func(*LoginClaims) {}, ""},
		"the old issuer":       {func(c *LoginClaims) { c.Issuer = "accounts.google.com" }, ""},
		"a different issuer":   {func(c *LoginClaims) { c.Issuer = "https://accounts.google.com.evil.example" }, "it does not come from Google"},
		"a different app":      {func(c *LoginClaims) { c.Audience = "other" }, "it is for a different app"},
		"no app":               {func(c *LoginClaims) { c.Audience = "" }, "it is for a different app"},
		"the end of its life":  {func(c *LoginClaims) { c.Expires = now.Unix() }, "it is too old"},
		"no end":               {func(c *LoginClaims) { c.Expires = 0 }, "it is too old"},
		"a different question": {func(c *LoginClaims) { c.Nonce = "x" }, "it is for a different login"},
		"no question":          {func(c *LoginClaims) { c.Nonce = "" }, "it is for a different login"},
		"no subject":           {func(c *LoginClaims) { c.Subject = "" }, "it has no account"},
		"no address":           {func(c *LoginClaims) { c.Address = "" }, "it has no account"},
	} {
		c := good
		x.change(&c)
		if got := c.problem(Google, "id", "n", now); got != x.want {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
	empty := good
	empty.Audience, empty.Nonce = "", ""
	if empty.problem(Google, "", "n", now) == "" || good.problem(Google, "id", "", now) == "" {
		t.Error("an empty value is a proof")
	}
	if who, err := good.Check(Google, "id", "n", now); err != nil || who != good {
		t.Errorf("check = %+v, %v", who, err)
	}
	if who, err := empty.Check(Google, "id", "n", now); who != (LoginClaims{}) || err == nil || err.Error() != "Tutti cannot trust the answer of Google: it is for a different app" {
		t.Errorf("check of a wrong token = %+v, %v", who, err)
	}
	apple := good
	apple.Issuer = "https://appleid.apple.com"
	if got := apple.problem(Apple, "id", "n", now); got != "" {
		t.Errorf("a token of Apple: %q", got)
	}
	if got := good.problem(Apple, "id", "n", now); got != "it does not come from Apple" {
		t.Errorf("a token of Google at Apple: %q", got)
	}
}

func TestEnterWithService(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		known, hasFirst, closed bool
		want                    LoginEntry
	}{
		{true, true, false, EntryLogIn},
		{true, true, true, EntryLogIn},
		{false, false, false, EntryFirst},
		{false, false, true, EntryFirst},
		{false, true, false, EntryNew},
		{false, true, true, EntryRefused},
	} {
		if got := EnterWithService(x.known, x.hasFirst, x.closed); got != x.want {
			t.Errorf("%+v = %v", x, got)
		}
	}
}
