package email

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-sasl"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// mailScope permits IMAP and SMTP. Google has no smaller one for them.
const mailScope = "https://mail.google.com/"

var errGoogleEnded = fmt.Errorf("%w. Google ended the permission: sign in with Google again", connector.ErrLogin)

// Google is the registration of this hub at Google. The person who operates
// the hub creates it one time, and each user then signs in on a page of Google.
type Google struct {
	ID, Secret string
	// Redirect is the page of this hub that Google opens after the sign-in.
	Redirect string
	// The addresses of Google. A test replaces them.
	AuthURL, TokenURL, IMAP, SMTP string
}

// NewGoogle returns nil when the hub has no registration.
func NewGoogle(id, secret, redirect string) *Google {
	if id == "" || secret == "" {
		return nil
	}
	return &Google{ //nolint:gosec // These are addresses, and the secret is a value of the caller.
		ID: id, Secret: secret, Redirect: redirect, IMAP: gmail.imap, SMTP: gmail.smtp,
		AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token",
	}
}

// Page returns the address where the user permits the access. Google gives
// state back, and a permission that does not end only after a consent.
func (g *Google) Page(state, address string) string {
	q := url.Values{
		"client_id": {g.ID}, "redirect_uri": {g.Redirect}, "response_type": {"code"}, "scope": {"openid email " + mailScope},
		"access_type": {"offline"}, "prompt": {"select_account consent"}, "state": {state},
	}
	if address != "" {
		q.Set("login_hint", address)
	}
	return g.AuthURL + "?" + q.Encode()
}

type tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Seconds int    `json:"expires_in"`
	Scope   string `json:"scope"`
	ID      string `json:"id_token"`
	Error   string `json:"error"`
	Detail  string `json:"error_description"`
}

func (g *Google) ask(ctx context.Context, values url.Values) (tokens, error) {
	var out tokens
	values.Set("client_id", g.ID)
	values.Set("client_secret", g.Secret)
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, g.TokenURL, strings.NewReader(values.Encode()))
	if err != nil {
		return out, err
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return out, fmt.Errorf("Google does not answer: %w", err) //nolint:staticcheck,revive // Google is a name.
	}
	defer func() { _ = res.Body.Close() }()
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	if out.Error == "invalid_grant" {
		return out, errGoogleEnded
	}
	if err != nil || res.StatusCode != http.StatusOK || out.Access == "" {
		return out, fmt.Errorf("Google refused the request (%s): %s %s", res.Status, out.Error, out.Detail) //nolint:staticcheck,revive // Google is a name.
	}
	return out, nil
}

// Finish changes the code that Google gave to the browser into a login.
func (g *Google) Finish(ctx context.Context, code, name string) (Login, error) {
	t, err := g.ask(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {g.Redirect}})
	if err != nil {
		return Login{}, err
	}
	// The user can remove a permission on the page of Google.
	if !slices.Contains(strings.Fields(t.Scope), mailScope) {
		return Login{}, errors.New("Tutti needs the permission to read and send your mail: sign in again, and select it") //nolint:staticcheck,revive // Tutti is a name.
	}
	if t.Refresh == "" {
		return Login{}, errors.New("Google gave no lasting permission: sign in again") //nolint:staticcheck,revive // Google is a name.
	}
	address, err := addressOf(t.ID)
	if err != nil {
		return Login{}, err
	}
	return Login{Address: normalize(address), Name: name, IMAP: g.IMAP, SMTP: g.SMTP, Refresh: t.Refresh}, nil
}

// LoginPage returns the address where a person proves a Google account to
// Tutti. The person selects the account each time.
func (g *Google) LoginPage(state, nonce, verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return g.AuthURL + "?" + url.Values{
		"client_id": {g.ID}, "redirect_uri": {g.Redirect}, "response_type": {"code"}, "scope": {"openid email profile"},
		"prompt": {"select_account"}, "state": {state}, "nonce": {nonce},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}.Encode()
}

// Who changes the code that Google gave to the browser into the person. The
// nonce and the verifier are those of LoginPage.
func (g *Google) Who(ctx context.Context, code, nonce, verifier string) (core.GoogleClaims, error) {
	t, err := g.ask(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {g.Redirect}, "code_verifier": {verifier}})
	if err != nil {
		return core.GoogleClaims{}, err
	}
	who := claimsOf(t.ID)
	if problem := who.Problem(g.ID, nonce, time.Now()); problem != "" {
		return core.GoogleClaims{}, fmt.Errorf("Tutti cannot trust the answer of Google: %s", problem) //nolint:staticcheck,revive // Tutti is a name.
	}
	return who, nil
}

// claimsOf reads an ID token. The token comes directly from Google with HTTPS,
// so its signature needs no test. A token that nobody can read has no claims.
func claimsOf(token string) (claims core.GoogleClaims) {
	if parts := strings.Split(token, "."); len(parts) == 3 {
		if text, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			_ = json.Unmarshal(text, &claims)
		}
	}
	return claims
}

func addressOf(token string) (string, error) {
	address := claimsOf(token).Address
	if !strings.Contains(address, "@") {
		return "", errors.New("Google did not tell the address of the account") //nolint:staticcheck,revive // Google is a name.
	}
	return address, nil
}

// Use returns the login with what it needs to ask for access. A login with a
// password stays as it is.
func (g *Google) Use(l Login) Login {
	if l.Refresh != "" {
		l.google = &access{google: g, refresh: l.Refresh}
	}
	return l
}

// access keeps the token of the present hour.
type access struct {
	google  *Google
	refresh string

	mu    sync.Mutex
	token string
	ends  time.Time
}

// get returns a token that works for some more minutes, and its end.
func (a *access) get(ctx context.Context) (string, time.Time, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Until(a.ends) > 10*time.Minute {
		return a.token, a.ends, nil
	}
	if a.google == nil {
		return "", time.Time{}, errors.New("this hub has no registration at Google now, so it cannot use this account")
	}
	t, err := a.google.ask(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {a.refresh}})
	if err != nil {
		return "", time.Time{}, err
	}
	a.token, a.ends = t.Access, time.Now().Add(time.Duration(t.Seconds)*time.Second)
	return a.token, a.ends, nil
}

// xoauth2 is the login of Gmail with a token.
type xoauth2 struct{ address, token string }

var _ sasl.Client = xoauth2{}

// Start implements sasl.Client.
func (x xoauth2) Start() (string, []byte, error) {
	return "XOAUTH2", []byte("user=" + x.address + "\x01auth=Bearer " + x.token + "\x01\x01"), nil
}

// Next implements sasl.Client. The server asks more only after a problem.
func (xoauth2) Next(problem []byte) ([]byte, error) {
	var detail struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(problem, &detail)
	if strings.HasPrefix(detail.Status, "4") {
		return nil, fmt.Errorf("%w. Google refused the account (%s): sign in with Google again, and make sure that IMAP is on in Gmail", connector.ErrLogin, detail.Status)
	}
	return nil, fmt.Errorf("Google has a problem (%s)", detail.Status) //nolint:staticcheck,revive // Google is a name.
}
