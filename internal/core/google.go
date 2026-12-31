package core

import "time"

// GoogleClaims is what the ID token of Google tells about a person.
type GoogleClaims struct {
	Issuer   string `json:"iss"`
	Audience string `json:"aud"`
	Expires  int64  `json:"exp"`
	Nonce    string `json:"nonce"`
	// Subject identifies the account. The address can move to another person.
	Subject string `json:"sub"`
	Address string `json:"email"`
	Name    string `json:"name"`
}

// Problem tells why the claims prove nothing to this client, or is empty. The
// nonce makes sure that the token is the answer to the question of this login.
func (c GoogleClaims) Problem(client, nonce string, now time.Time) string {
	switch {
	case c.Issuer != "https://accounts.google.com" && c.Issuer != "accounts.google.com":
		return "it does not come from Google"
	case client == "" || c.Audience != client:
		return "it is for a different app"
	case !now.Before(time.Unix(c.Expires, 0)):
		return "it is too old"
	case nonce == "" || c.Nonce != nonce:
		return "it is for a different login"
	case c.Subject == "" || c.Address == "":
		return "it has no account"
	}
	return ""
}

// GoogleEntry is what a visitor with a Google account can do.
type GoogleEntry int

// The entries of a visitor.
const (
	// GoogleRefused is for a stranger while new people cannot join.
	GoogleRefused GoogleEntry = iota
	// GoogleLogIn is for the user who connected this account.
	GoogleLogIn
	// GoogleFirst creates the first account.
	GoogleFirst
	// GoogleNew creates one more account.
	GoogleNew
)

// EnterWithGoogle decides about a visitor. known tells that a user connected
// this Google account, hasFirst that the first account exists, and closed that
// new people cannot join.
func EnterWithGoogle(known, hasFirst, closed bool) GoogleEntry {
	switch {
	case known:
		return GoogleLogIn
	case !hasFirst:
		return GoogleFirst
	case closed:
		return GoogleRefused
	}
	return GoogleNew
}
