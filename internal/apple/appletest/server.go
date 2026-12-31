// Package appletest simulates the push service and the login of Apple. No test
// needs a real key.
package appletest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tomMoulard/tutti/internal/apple"
)

// Message is what the phone gets.
type Message struct {
	Device, Tag, Token string
	Text               string
	APS                struct {
		Mutable int `json:"mutable-content"`
	}
}

// Server is the push service with one key.
type Server struct {
	Account apple.Account
	// Got holds each request, also a refused one.
	Got chan Message
	// Refuse is the reason of the next answers, for example "Unregistered".
	// Empty accepts all of them.
	Refuse atomic.Value
	// Sender sends to this server.
	Sender *apple.Sender
}

// codes are the HTTP status of each reason.
var codes = map[string]int{"Unregistered": http.StatusGone, "ExpiredProviderToken": http.StatusForbidden}

// newKey makes a key and its file .p8.
func newKey(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return key, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// Start starts the server for one test.
func Start(t *testing.T) *Server {
	t.Helper()
	key, file := newKey(t)
	s := &Server{Got: make(chan Message, 20), Account: apple.Account{Team: "TEAM", KeyID: "KEY", App: "app.example.tutti", Key: file}}
	s.Refuse.Store("")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /3/device/{device}", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		m := Message{Device: r.PathValue("device"), Tag: r.Header.Get("Apns-Collapse-Id"), Token: strings.TrimPrefix(r.Header.Get("Authorization"), "bearer ")}
		if err := json.Unmarshal(body, &m); err != nil {
			t.Error(err)
		}
		reason, _ := s.Refuse.Load().(string)
		switch {
		case !signed(m.Token, &key.PublicKey):
			reason = "InvalidProviderToken"
		case len(body) > 4096:
			reason = "PayloadTooLarge"
		case r.Header.Get("Apns-Topic") != s.Account.App || r.Header.Get("Apns-Push-Type") != "alert" || len(m.Tag) > 64:
			reason = "BadHeader"
		}
		if reason != "" {
			code := codes[reason]
			if code == 0 {
				code = http.StatusBadRequest
			}
			w.WriteHeader(code)
			if err := json.NewEncoder(w).Encode(map[string]string{"reason": reason}); err != nil {
				t.Error(err)
			}
		}
		s.Got <- m
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	var err error
	if s.Sender, err = apple.New(s.Account); err != nil {
		t.Fatal(err)
	}
	s.Sender.API = server.URL
	return s
}

// signed tells if the key signed a token.
func signed(token string, key *ecdsa.PublicKey) bool {
	at := strings.LastIndex(token, ".")
	if at < 0 {
		return false
	}
	signature, err := base64.RawURLEncoding.DecodeString(token[at+1:])
	if err != nil || len(signature) != 64 {
		return false
	}
	hash := sha256.Sum256([]byte(token[:at]))
	return ecdsa.Verify(key, hash[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:]))
}
