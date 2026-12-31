// Package firebase sends a notification to the Android app while it is closed.
// Firebase Cloud Messaging carries it. The text is encrypted for the app as for
// a browser (package webpush), so Google cannot read it.
package firebase

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/tomMoulard/tutti/internal/webpush"
)

// MaxText is the longest text that Firebase accepts. A message has 4096 bytes
// at most, the encryption adds 103 bytes, and base64 makes 4 bytes of 3.
const MaxText = 2900

const (
	scope    = "https://www.googleapis.com/auth/firebase.messaging"
	keepTime = "86400s" // How long Firebase keeps it for a phone that is off.
)

// ErrGone means that the app is not on the phone now, or has a new address.
var ErrGone = errors.New("the app ended its address at Firebase")

var addressForm = regexp.MustCompile(`^[A-Za-z0-9_-]{10,100}$`)

// Check tells what is wrong with a phone. Its endpoint is the installation ID.
func Check(d webpush.Device) error {
	if !addressForm.MatchString(d.Endpoint) {
		return errors.New("the address at Firebase has a wrong form")
	}
	return d.CheckKeys()
}

// Sender sends with the service account of one Firebase project.
type Sender struct {
	// API is the address of Firebase. A test replaces it.
	API string
	// Limit is the time of one notification, with the login and the wait for it.
	// A test makes it shorter.
	Limit time.Duration

	client  *http.Client
	account account
	key     *rsa.PrivateKey

	login singleflight.Group
	mu    sync.Mutex // Never locked during a request.
	token string
	until time.Time
}

// account is the part of the file of Google that matters here.
type account struct {
	Project  string `json:"project_id"`
	Email    string `json:"client_email"`
	Key      string `json:"private_key"`
	TokenURL string `json:"token_uri"`
}

// New reads a service account: the JSON file of Google, or this file as base64,
// which has one line only. It returns nil for an empty text. An error never has
// a part of the text, because the text is a secret.
func New(text string) (*Sender, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil //nolint:nilnil // A server without Firebase is normal.
	}
	if !strings.HasPrefix(text, "{") {
		file, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return nil, errors.New("this is not the file of a service account, and not its base64")
		}
		text = string(file)
	}
	s := &Sender{API: "https://fcm.googleapis.com", Limit: 15 * time.Second, client: &http.Client{}}
	if json.Unmarshal([]byte(text), &s.account) != nil {
		return nil, errors.New("the file of the service account is not JSON")
	}
	if s.account.Project == "" || s.account.Email == "" || s.account.TokenURL == "" {
		return nil, errors.New("this is not the file of a service account")
	}
	block, _ := pem.Decode([]byte(s.account.Key))
	if block == nil {
		return nil, errors.New("the service account has no key")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	private, ok := key.(*rsa.PrivateKey)
	if err != nil || !ok {
		return nil, errors.New("the key of the service account does not work")
	}
	s.key = private
	return s, nil
}

// Project is the name of the Firebase project, or empty without Firebase.
func (s *Sender) Project() string {
	if s == nil {
		return ""
	}
	return s.account.Project
}

// Send gives a text to Firebase for one phone. It gives up after the limit.
func (s *Sender) Send(ctx context.Context, d webpush.Device, text []byte) error {
	ctx, stop := context.WithTimeout(ctx, s.Limit)
	defer stop()
	secret, err := webpush.Encrypt(d, text)
	if err != nil {
		return err
	}
	token, err := s.access(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"message": map[string]any{
		"fid":     d.Endpoint,
		"android": map[string]string{"priority": "HIGH", "ttl": keepTime}, // A phone that sleeps gets it too.
		"data":    map[string]string{"text": base64.RawURLEncoding.EncodeToString(secret)},
	}})
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, s.API+"/v1/projects/"+url.PathEscape(s.account.Project)+"/messages:send", bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+token)
	res, err := s.client.Do(r)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 == 2 {
		return nil
	}
	if res.StatusCode == http.StatusUnauthorized {
		s.forget(token)
	}
	var answer struct {
		Error struct {
			Status  string
			Message string
			Details []struct{ ErrorCode string }
		}
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&answer) // The status is enough without it.
	for _, x := range answer.Error.Details {
		// A 404 without this code is a problem of the project, and not of the phone.
		if x.ErrorCode == "UNREGISTERED" {
			return ErrGone
		}
	}
	return fmt.Errorf("firebase answered %s: %s %.200q", res.Status, answer.Error.Status, answer.Error.Message)
}

func (s *Sender) forget(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == token {
		s.token = ""
	}
}

// access returns a token of Google, which is good for one hour. All the users of
// the server share it. The notifications that need a new one wait for the same
// login, each one only for its own time, and they fail together.
func (s *Sender) access(ctx context.Context) (string, error) {
	answer := s.login.DoChan("", func() (any, error) {
		// The end of the first notification does not stop the login of the others.
		ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), s.Limit)
		defer stop()
		return s.logIn(ctx, time.Now())
	})
	select {
	case <-ctx.Done():
		return "", fmt.Errorf("no access to Firebase in time: %w", ctx.Err())
	case a := <-answer:
		token, _ := a.Val.(string)
		return token, a.Err
	}
}

func (s *Sender) kept(now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Before(s.until) {
		return s.token
	}
	return ""
}

// logIn asks Google for a token when there is no good one.
func (s *Sender) logIn(ctx context.Context, now time.Time) (string, error) {
	if token := s.kept(now); token != "" {
		return token, nil
	}
	question, err := s.sign(now)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {question}}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, s.account.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := s.client.Do(r)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	var answer struct {
		Token   string `json:"access_token"`
		Seconds int    `json:"expires_in"`
		Error   string `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&answer)
	if err != nil || answer.Token == "" {
		return "", fmt.Errorf("Google gives no access to Firebase: %s %.100q", res.Status, answer.Error) //nolint:staticcheck,revive // Google is a name.
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token, s.until = answer.Token, now.Add(time.Duration(answer.Seconds)*time.Second-time.Minute)
	return answer.Token, nil
}

// sign writes the question for a token (RFC 7523).
func (s *Sender) sign(now time.Time) (string, error) {
	claims, err := json.Marshal(map[string]any{
		"iss": s.account.Email, "scope": scope, "aud": s.account.TokenURL, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	})
	if err != nil {
		return "", err
	}
	encode := base64.RawURLEncoding.EncodeToString
	text := encode([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + encode(claims)
	hash := sha256.Sum256([]byte(text))
	signature, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, hash[:])
	return text + "." + encode(signature), err
}
