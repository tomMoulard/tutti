package mailtest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

const xoauth2 = "XOAUTH2"

// Google is the sign-in page of Google for a mail server. It accepts each client.
type Google struct {
	// Seconds is the life of a new token.
	Seconds atomic.Int64
	// Ended makes the permission of the user invalid.
	Ended atomic.Bool
	// Scope is what the user permits, or empty for all that the client asks.
	Scope atomic.Value
	// Subject is the ID of the account.
	Subject atomic.Value
	// Change replaces values of the next ID tokens. It is a map[string]any.
	Change atomic.Value

	server *Server
	asked  atomic.Value // The url.Values of the last visit.
	proven sync.Map     // The url.Values of the visits with PKCE, by challenge.
	number atomic.Int64
}

// Google returns the page. Use it as an HTTP handler.
func (s *Server) Google() *Google {
	g := &Google{server: s}
	g.Seconds.Store(3600)
	g.Subject.Store("1234567890")
	return g
}

// Tokens returns how many tokens the page gave.
func (g *Google) Tokens() int64 { return g.number.Load() }

func (g *Google) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/auth" {
		q := r.URL.Query()
		g.asked.Store(q)
		g.proven.Store(q.Get("code_challenge"), q)
		link := func(key, value string) string {
			return html.EscapeString(q.Get("redirect_uri") + "?" + url.Values{"state": {q.Get("state")}, key: {value}}.Encode())
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, `<title>Simulated Google</title><a href="%s">Allow</a> <a href="%s">Refuse</a>`, //nolint:gosec // The links are escaped.
			link("code", "right"), link("error", "access_denied"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	asked, proven := g.visit(r)
	answer := map[string]any{}
	switch {
	case r.FormValue("client_secret") != "secret":
		answer["error"] = "invalid_client"
		w.WriteHeader(http.StatusUnauthorized)
	case g.Ended.Load(), r.FormValue("code") != "right" && r.FormValue("refresh_token") != "lasting", !proven:
		answer["error"] = "invalid_grant"
		w.WriteHeader(http.StatusBadRequest)
	default:
		scope := asked.Get("scope")
		if s, _ := g.Scope.Load().(string); s != "" {
			scope = s
		}
		answer = map[string]any{
			"access_token": fmt.Sprintf("token-%d", g.number.Add(1)), "expires_in": g.Seconds.Load(), "scope": scope, "token_type": "Bearer",
		}
		if r.FormValue("grant_type") == "authorization_code" {
			answer["refresh_token"] = "lasting"
			answer["id_token"] = g.idToken(r.FormValue("client_id"), asked.Get("nonce"))
		}
	}
	_ = json.NewEncoder(w).Encode(answer)
}

// visit returns the visit of the page that a request for a token belongs to. A
// client with PKCE proves that it opened the page. A client without it gets the
// last visit.
func (g *Google) visit(r *http.Request) (asked url.Values, proven bool) {
	if verifier := r.FormValue("code_verifier"); verifier != "" {
		sum := sha256.Sum256([]byte(verifier))
		found, ok := g.proven.Load(base64.RawURLEncoding.EncodeToString(sum[:]))
		asked, _ = found.(url.Values)
		return asked, ok
	}
	asked, _ = g.asked.Load().(url.Values)
	return asked, r.FormValue("grant_type") != "authorization_code" || asked.Get("code_challenge") == ""
}

func (g *Google) idToken(client, nonce string) string {
	claims := map[string]any{
		"iss": "https://accounts.google.com", "aud": client, "sub": g.Subject.Load(), "nonce": nonce,
		"exp": time.Now().Add(time.Hour).Unix(), "email": g.server.address, "name": "Maya Google",
	}
	change, _ := g.Change.Load().(map[string]any)
	maps.Copy(claims, change)
	text, _ := json.Marshal(claims)
	return "e30." + base64.RawURLEncoding.EncodeToString(text) + ".sig"
}

// imapSession adds the login with a token.
type imapSession struct {
	imapserver.Session
	s *Server
}

func (*imapSession) AuthenticateMechanisms() []string { return []string{xoauth2} }

func (x *imapSession) Authenticate(string) (sasl.Server, error) {
	return &tokenLogin{s: x.s, done: func() error { return x.Login(x.s.address, x.s.password) }}, nil
}

// tokenLogin is the side of the server. It tells the problem first, as Google does.
type tokenLogin struct {
	s      *Server
	done   func() error
	failed bool
}

func (t *tokenLogin) Next(response []byte) ([]byte, bool, error) {
	if t.failed {
		return nil, false, smtp.ErrAuthFailed
	}
	if response == nil {
		return []byte{}, false, nil
	}
	if strings.HasPrefix(string(response), "user="+t.s.address+"\x01auth=Bearer token-") && !t.s.RefuseTokens.Load() {
		return nil, true, t.done()
	}
	t.failed = true
	return []byte(`{"status":"400","schemes":"Bearer","scope":"https://mail.google.com/"}`), false, nil
}

var _ imapserver.SessionSASL = (*imapSession)(nil)
