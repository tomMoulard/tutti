package core

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// LoginIssuer is a service that knows who a person is.
type LoginIssuer struct {
	Name string
	// URLs are the names of the service in its ID tokens.
	URLs []string
}

// The services that can log in a person.
var (
	Google = LoginIssuer{"Google", []string{"https://accounts.google.com", "accounts.google.com"}}
	Apple  = LoginIssuer{"Apple", []string{"https://appleid.apple.com"}}
)

// LoginClaims is what an ID token tells about a person.
type LoginClaims struct {
	Issuer   string `json:"iss"`
	Audience string `json:"aud"`
	Expires  int64  `json:"exp"`
	Nonce    string `json:"nonce"`
	// Subject identifies the account. The address can move to another person.
	Subject string `json:"sub"`
	Address string `json:"email"`
	Name    string `json:"name"`
}

// ReadLoginClaims reads an ID token. The token comes directly from the service
// with HTTPS, so its signature needs no test. A token that nobody can read has
// no claims.
func ReadLoginClaims(token string) (claims LoginClaims) {
	if parts := strings.Split(token, "."); len(parts) == 3 {
		if text, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			_ = json.Unmarshal(text, &claims)
		}
	}
	return claims
}

// Problem tells why the claims prove nothing to this client, or is empty. The
// nonce makes sure that the token is the answer to the question of this login.
func (c LoginClaims) Problem(from LoginIssuer, client, nonce string, now time.Time) string {
	switch {
	case !slices.Contains(from.URLs, c.Issuer):
		return "it does not come from " + from.Name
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

// LoginEntry is what a visitor with an account of a service can do.
type LoginEntry int

// The entries of a visitor.
const (
	// EntryRefused is for a stranger while new people cannot join.
	EntryRefused LoginEntry = iota
	// EntryLogIn is for the user who connected this account.
	EntryLogIn
	// EntryFirst creates the first account.
	EntryFirst
	// EntryNew creates one more account.
	EntryNew
)

// EnterWithService decides about a visitor. known tells that a user connected
// this account of the service, hasFirst that the first account exists, and
// closed that new people cannot join.
func EnterWithService(known, hasFirst, closed bool) LoginEntry {
	switch {
	case known:
		return EntryLogIn
	case !hasFirst:
		return EntryFirst
	case closed:
		return EntryRefused
	}
	return EntryNew
}
