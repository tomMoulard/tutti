// Package apple sends a notification to the iPhone app while it is closed. The
// push service of Apple carries it. The text is encrypted for the app as for a
// browser (package webpush), so Apple cannot read it. The package also logs in
// a person with an Apple account (login.go).
package apple

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/webpush"
)

// MaxText is the longest text that Apple accepts. A message has 4096 bytes at
// most, the encryption adds 103 bytes, and base64 makes 4 bytes of 3.
const MaxText = 2800

const (
	limit     = 15 * time.Second
	keepTime  = 24 * time.Hour   // How long Apple keeps it for a phone that is off.
	tokenLife = 40 * time.Minute // Apple wants a new one after 20 to 60 minutes.
)

// ErrGone means that the app is not on the phone now, or has a new address.
var ErrGone = errors.New("the app ended its address at Apple")

var addressForm = regexp.MustCompile(`^[0-9a-f]{64,200}$`)

// Check tells what is wrong with a phone. Its endpoint is the device token.
func Check(d webpush.Device) error {
	if !addressForm.MatchString(d.Endpoint) {
		return errors.New("the address at Apple has a wrong form")
	}
	return d.CheckKeys()
}

// Account is a key of the page "Keys" of the Apple developer account.
type Account struct {
	Team, KeyID string
	// Key is the text of the file .p8, or its base64, which has one line only.
	Key string
	// App is the ID of the app, for example "app.example.tutti".
	App string
}

// Sender sends with one key to one app.
type Sender struct {
	// API is the address of Apple. A test replaces it.
	API string

	account Account
	key     *ecdsa.PrivateKey
	client  *http.Client

	mu    sync.Mutex
	token string
	until time.Time
}

// New returns nil for an account without a key. An error never has a part of the
// key.
func New(a Account) (*Sender, error) {
	if strings.TrimSpace(a.Key) == "" {
		return nil, nil //nolint:nilnil // A server without a key of Apple is normal.
	}
	if a.Team == "" || a.KeyID == "" || a.App == "" {
		return nil, errors.New("the key of Apple needs the ID of the team, of the key, and of the app")
	}
	key, err := readKey(a.Key)
	if err != nil {
		return nil, err
	}
	return &Sender{API: "https://api.push.apple.com", account: a, key: key, client: &http.Client{Timeout: limit}}, nil
}

// readKey reads the text of a file .p8, or its base64.
func readKey(text string) (*ecdsa.PrivateKey, error) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "-----") {
		file, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return nil, errors.New("this is not the file of a key of Apple, and not its base64")
		}
		text = string(file)
	}
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return nil, errors.New("this is not the file of a key of Apple")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	private, ok := key.(*ecdsa.PrivateKey)
	if err != nil || !ok {
		return nil, errors.New("the key of Apple does not work")
	}
	return private, nil
}

// Send gives a text to Apple for one phone. A new notification with the same tag
// takes the place of the old one.
func (s *Sender) Send(ctx context.Context, d webpush.Device, tag string, text []byte) error {
	secret, err := webpush.Encrypt(d, text)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{
		// The app replaces these words before the phone shows them.
		"aps":  map[string]any{"alert": map[string]string{"title": "Tutti", "body": "You have a new message."}, "mutable-content": 1, "sound": "default"},
		"text": base64.StdEncoding.EncodeToString(secret),
	})
	if err != nil {
		return err
	}
	now := time.Now()
	token, err := s.access(now)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, s.API+"/3/device/"+d.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for name, value := range map[string]string{
		"Authorization": "bearer " + token, "Apns-Topic": s.account.App, "Apns-Push-Type": "alert", "Apns-Priority": "10",
		"Apns-Expiration": strconv.FormatInt(now.Add(keepTime).Unix(), 10), "Apns-Collapse-Id": secretTag(d, tag),
	} {
		r.Header.Set(name, value)
	}
	res, err := s.client.Do(r)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusOK {
		return nil
	}
	var answer struct{ Reason string }
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&answer) // The status is enough without it.
	switch answer.Reason {
	case "Unregistered", "ExpiredToken", "BadDeviceToken", "DeviceTokenNotForTopic":
		return ErrGone
	case "ExpiredProviderToken":
		s.forget(token)
	}
	return fmt.Errorf("apple answered %s: %.100q", res.Status, answer.Reason)
}

// secretTag hides the tag from Apple, because it names the chat.
func secretTag(d webpush.Device, tag string) string {
	hash := sha256.Sum256(append(append([]byte{}, d.Auth...), tag...))
	return hex.EncodeToString(hash[:16])
}

func (s *Sender) forget(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == token {
		s.token = ""
	}
}

// access returns the token that proves the key. Apple refuses a
// server that makes too many of them, so all the users share it.
func (s *Sender) access(now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && now.Before(s.until) {
		return s.token, nil
	}
	token, err := sign(s.key, s.account.KeyID, map[string]any{"iss": s.account.Team, "iat": now.Unix()})
	if err != nil {
		return "", err
	}
	s.token, s.until = token, now.Add(tokenLife)
	return token, nil
}

// sign makes a token that proves the key (RFC 7519).
func sign(key *ecdsa.PrivateKey, keyID string, claims map[string]any) (string, error) {
	head, err := json.Marshal(map[string]string{"alg": "ES256", "kid": keyID})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encode := base64.RawURLEncoding.EncodeToString
	text := encode(head) + "." + encode(body)
	hash := sha256.Sum256([]byte(text))
	a, b, err := ecdsa.Sign(rand.Reader, key, hash[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	a.FillBytes(signature[:32])
	b.FillBytes(signature[32:])
	return text + "." + encode(signature), nil
}
