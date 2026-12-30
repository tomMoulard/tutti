// Package webpush sends a notification to a browser that has no page open. The
// push service of the browser carries it, and cannot read it (RFC 8030, 8291,
// and 8292).
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// MaxText is the longest text that each push service accepts.
const MaxText = recordSize - 200

const (
	recordSize = 4096
	keepTime   = 24 * time.Hour // How long the service keeps it for a device that is off.
	tokenTime  = 12 * time.Hour
)

// ErrGone means that the browser does not want a notification again.
var ErrGone = errors.New("the browser ended its push address")

// Device is a browser. Key and Auth come from its subscription.
type Device struct {
	Endpoint  string
	Key, Auth []byte
}

// Check tells what is wrong with a device.
func (d Device) Check() error {
	u, err := url.Parse(d.Endpoint)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" || len(d.Endpoint) > 2048 {
		return errors.New("the push address must be a complete address")
	}
	return d.CheckKeys()
}

// CheckKeys tells what is wrong with the key and the secret of a device.
func (d Device) CheckKeys() error {
	if _, err := ecdh.P256().NewPublicKey(d.Key); err != nil {
		return fmt.Errorf("the push key: %w", err)
	}
	if len(d.Auth) != 16 {
		return fmt.Errorf("the push secret has %d bytes, not 16", len(d.Auth))
	}
	return nil
}

// Sender signs and sends the notifications of one server.
type Sender struct {
	client  *http.Client
	key     *ecdsa.PrivateKey
	public  []byte
	contact string
}

// New creates a sender. A browser accepts only the server with the same key
// again. contact is an address of the server, for a push service with a problem.
func New(key []byte, contact string, transport http.RoundTripper) (*Sender, error) {
	private, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), key)
	if err != nil {
		return nil, err
	}
	public, err := private.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	return &Sender{key: private, public: public, contact: contact, client: &http.Client{
		Transport: transport, Timeout: 15 * time.Second,
		// A push service never sends a server to a different address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// PublicKey is what a browser needs for its subscription.
func (s *Sender) PublicKey() []byte { return s.public }

// Send gives a text to the push service of a browser.
func (s *Sender) Send(ctx context.Context, d Device, text []byte) error {
	body, err := Encrypt(d, text)
	if err != nil {
		return err
	}
	token, err := s.token(d.Endpoint, time.Now())
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Encoding", "aes128gcm")
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("Ttl", fmt.Sprint(int(keepTime.Seconds())))
	r.Header.Set("Urgency", "high") // A device that sleeps gets it too.
	r.Header.Set("Authorization", "vapid t="+token+", k="+encode(s.public))
	res, err := s.client.Do(r)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode/100 != 2:
		reason, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		return fmt.Errorf("the push service answered %s: %q", res.Status, reason)
	}
	return nil
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// token shows the push service that the same server made the subscription.
func (s *Sender) token(endpoint string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host, "exp": now.Add(tokenTime).Unix(), "sub": s.contact,
	})
	if err != nil {
		return "", err
	}
	text := encode([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + encode(claims)
	hash := sha256.Sum256([]byte(text))
	a, b, err := ecdsa.Sign(rand.Reader, s.key, hash[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	a.FillBytes(signature[:32])
	b.FillBytes(signature[32:])
	return text + "." + encode(signature), nil
}

// Encrypt writes a text that only the device can read.
func Encrypt(d Device, text []byte) ([]byte, error) {
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // Never returns an error.
	return encrypt(d, text, private, salt)
}

// encrypt writes a text that only the browser can read. private and salt are
// for this text only.
func encrypt(d Device, text []byte, private *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(text) > MaxText {
		return nil, fmt.Errorf("a notification of %d bytes is too long", len(text))
	}
	browser, err := ecdh.P256().NewPublicKey(d.Key)
	if err != nil {
		return nil, err
	}
	shared, err := private.ECDH(browser)
	if err != nil {
		return nil, err
	}
	own := private.PublicKey().Bytes()
	secret, err := hkdf.Key(sha256.New, shared, d.Auth, "WebPush: info\x00"+string(d.Key)+string(own), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := binary.BigEndian.AppendUint32(bytes.Clone(salt), recordSize)
	out = append(append(out, 65), own...)                                // The length of a key.
	return aead.Seal(out, nonce, append(bytes.Clone(text), 2), nil), nil // 2 marks the last part.
}
