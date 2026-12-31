package core

import (
	"testing"
	"time"
)

func TestGoogleClaims(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	good := GoogleClaims{Issuer: "https://accounts.google.com", Audience: "id", Expires: now.Unix() + 1, Nonce: "n", Subject: "1", Address: "me@example.com"}
	for name, x := range map[string]struct {
		change func(*GoogleClaims)
		want   string
	}{
		"good":                 {func(*GoogleClaims) {}, ""},
		"the old issuer":       {func(c *GoogleClaims) { c.Issuer = "accounts.google.com" }, ""},
		"a different issuer":   {func(c *GoogleClaims) { c.Issuer = "https://accounts.google.com.evil.example" }, "it does not come from Google"},
		"a different app":      {func(c *GoogleClaims) { c.Audience = "other" }, "it is for a different app"},
		"no app":               {func(c *GoogleClaims) { c.Audience = "" }, "it is for a different app"},
		"the end of its life":  {func(c *GoogleClaims) { c.Expires = now.Unix() }, "it is too old"},
		"no end":               {func(c *GoogleClaims) { c.Expires = 0 }, "it is too old"},
		"a different question": {func(c *GoogleClaims) { c.Nonce = "x" }, "it is for a different login"},
		"no question":          {func(c *GoogleClaims) { c.Nonce = "" }, "it is for a different login"},
		"no subject":           {func(c *GoogleClaims) { c.Subject = "" }, "it has no account"},
		"no address":           {func(c *GoogleClaims) { c.Address = "" }, "it has no account"},
	} {
		c := good
		x.change(&c)
		if got := c.Problem("id", "n", now); got != x.want {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
	empty := good
	empty.Audience, empty.Nonce = "", ""
	if empty.Problem("", "n", now) == "" || good.Problem("id", "", now) == "" {
		t.Error("an empty value is a proof")
	}
}

func TestEnterWithGoogle(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		known, hasFirst, closed bool
		want                    GoogleEntry
	}{
		{true, true, false, GoogleLogIn},
		{true, true, true, GoogleLogIn},
		{false, false, false, GoogleFirst},
		{false, false, true, GoogleFirst},
		{false, true, false, GoogleNew},
		{false, true, true, GoogleRefused},
	} {
		if got := EnterWithGoogle(x.known, x.hasFirst, x.closed); got != x.want {
			t.Errorf("%+v = %v", x, got)
		}
	}
}
