// Package firebasetest simulates Firebase Cloud Messaging and the login of
// Google for it. No test needs a real project.
package firebasetest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tomMoulard/tutti/internal/firebase"
)

// Message is what the phone gets.
type Message struct {
	FID     string
	Android struct{ Priority, TTL string }
	Data    map[string]string
}

// Server is Firebase with one project.
type Server struct {
	// Account is the file of the service account.
	Account string
	// Got holds each request, also a refused one.
	Got chan Message
	// Tokens counts the logins.
	Tokens atomic.Int32
	// Refuse is the code of the next answers, for example "UNREGISTERED". Empty
	// accepts all of them.
	Refuse atomic.Value
	// Sender sends to this server.
	Sender *firebase.Sender
}

// codes are the HTTP status of each error of Firebase.
var codes = map[string]int{"UNREGISTERED": http.StatusNotFound, "INTERNAL": http.StatusInternalServerError, "EXPIRED": http.StatusUnauthorized}

// Start starts the server for one test.
func Start(t *testing.T) *Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Got: make(chan Message, 20)}
	s.Refuse.Store("")
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		s.Tokens.Add(1)
		if !signed(r.FormValue("assertion"), &key.PublicKey) {
			w.WriteHeader(http.StatusBadRequest)
			write(t, w, map[string]any{"error": "invalid_grant"})
			return
		}
		write(t, w, map[string]any{"access_token": "ticket", "expires_in": 3599})
	})
	mux.HandleFunc("POST /v1/projects/tutti-test/messages:send", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Message Message }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		size := 0
		for k, v := range body.Message.Data {
			size += len(k) + len(v)
		}
		code, _ := s.Refuse.Load().(string)
		switch {
		case r.Header.Get("Authorization") != "Bearer ticket":
			w.WriteHeader(http.StatusUnauthorized)
		case size > 4096:
			w.WriteHeader(http.StatusBadRequest)
		case code != "":
			w.WriteHeader(codes[code])
			write(t, w, map[string]any{"error": map[string]any{"status": "FAILED", "message": "no", "details": []any{
				map[string]any{"@type": "type.googleapis.com/google.firebase.fcm.v1.FcmError", "errorCode": code},
			}}})
		default:
			write(t, w, map[string]any{"name": "projects/tutti-test/messages/1"})
		}
		s.Got <- body.Message
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	file, err := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "tutti-test", "client_email": "tutti@tutti-test.example", "token_uri": server.URL + "/token",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Account = string(file)
	if s.Sender, err = firebase.New(s.Account); err != nil {
		t.Fatal(err)
	}
	s.Sender.API = server.URL
	return s
}

func write(t *testing.T, w http.ResponseWriter, answer any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(answer); err != nil {
		t.Error(err)
	}
}

// signed tells if the account signed the question of a login.
func signed(question string, key *rsa.PublicKey) bool {
	at := strings.LastIndex(question, ".")
	if at < 0 {
		return false
	}
	signature, err := base64.RawURLEncoding.DecodeString(question[at+1:])
	if err != nil {
		return false
	}
	hash := sha256.Sum256([]byte(question[:at]))
	return rsa.VerifyPKCS1v15(key, crypto.SHA256, hash[:], signature) == nil
}
