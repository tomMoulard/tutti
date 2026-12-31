package apple

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/core"
)

// Registration is what the operator of the hub creates at Apple for the login.
type Registration struct {
	// ID is the Services ID, for example "app.example.tutti.login".
	ID, Team, KeyID string
	// Key is the text of the file .p8, or its base64.
	Key string
	// Redirect is the page of this hub that Apple opens after the sign-in.
	Redirect string
}

// Login logs in a person with an Apple account.
type Login struct {
	Registration

	// The addresses of Apple. A test replaces them.
	AuthURL, TokenURL string

	key    *ecdsa.PrivateKey
	client *http.Client
}

// NewLogin returns nil for a registration without a key. An error never has a
// part of the key.
func NewLogin(r Registration) (*Login, error) {
	if strings.TrimSpace(r.Key) == "" {
		return nil, nil //nolint:nilnil // A server without a registration at Apple is normal.
	}
	if r.ID == "" || r.Team == "" || r.KeyID == "" {
		return nil, errors.New("the login with Apple needs the Services ID, the ID of the team, and the ID of the key")
	}
	key, err := readKey(r.Key)
	if err != nil {
		return nil, err
	}
	return &Login{ //nolint:gosec // The addresses are public.
		Registration: r, AuthURL: "https://appleid.apple.com/auth/authorize", TokenURL: "https://appleid.apple.com/auth/token",
		key: key, client: &http.Client{Timeout: limit},
	}, nil
}

// LoginPage returns the address where a person proves an Apple account. Apple
// describes no verifier (PKCE), so the nonce alone ties the answer to this login.
// With the name and the address, Apple answers only with a form.
func (l *Login) LoginPage(state, nonce, _ string) string {
	return l.AuthURL + "?" + url.Values{
		"client_id": {l.ID}, "redirect_uri": {l.Redirect}, "response_type": {"code"}, "response_mode": {"form_post"},
		"scope": {"name email"}, "state": {state}, "nonce": {nonce},
	}.Encode()
}

// Who changes the code that Apple gave to the browser into the person. An
// account of a company or a school can have no address.
func (l *Login) Who(ctx context.Context, code, nonce, _ string) (core.LoginClaims, error) {
	token, err := l.idToken(ctx, code)
	if err != nil {
		return core.LoginClaims{}, err
	}
	who := core.ReadLoginClaims(token)
	who.Address = cmp.Or(who.Address, "Your Apple account")
	if problem := who.Problem(core.Apple, l.ID, nonce, time.Now()); problem != "" {
		return core.LoginClaims{}, fmt.Errorf("Tutti cannot trust the answer of Apple: %s", problem) //nolint:staticcheck,revive // Tutti is a name.
	}
	return who, nil
}

func (l *Login) idToken(ctx context.Context, code string) (string, error) {
	now := time.Now()
	secret, err := sign(l.key, l.KeyID, map[string]any{
		"iss": l.Team, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "aud": "https://appleid.apple.com", "sub": l.ID,
	})
	if err != nil {
		return "", err
	}
	values := url.Values{
		"client_id": {l.ID}, "client_secret": {secret}, "code": {code}, "grant_type": {"authorization_code"}, "redirect_uri": {l.Redirect},
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, l.TokenURL, strings.NewReader(values.Encode()))
	if err != nil {
		return "", err
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := l.client.Do(r)
	if err != nil {
		return "", fmt.Errorf("Apple does not answer: %w", err) //nolint:staticcheck,revive // Apple is a name.
	}
	defer func() { _ = res.Body.Close() }()
	var answer struct {
		ID    string `json:"id_token"`
		Error string `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&answer)
	if err != nil || res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Apple refused the request (%s): %.100q", res.Status, answer.Error) //nolint:staticcheck,revive // Apple is a name.
	}
	return answer.ID, nil
}

// NameIn reads the name of a person from the form that Apple sends with the
// browser. Apple gives it one time only, at the first login of this person. The
// browser can change it, so it proves nothing.
func NameIn(user string) string {
	var person struct {
		Name struct {
			First string `json:"firstName"`
			Last  string `json:"lastName"`
		} `json:"name"`
	}
	_ = json.Unmarshal([]byte(user), &person)
	return strings.TrimSpace(person.Name.First + " " + person.Name.Last)
}
