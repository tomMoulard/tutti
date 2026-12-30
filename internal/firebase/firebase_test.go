package firebase_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/tomMoulard/tutti/internal/firebase"
	"github.com/tomMoulard/tutti/internal/firebase/firebasetest"
	"github.com/tomMoulard/tutti/internal/webpush"
)

func phone(t *testing.T) webpush.Device {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return webpush.Device{Endpoint: "cJ5x_installation-ID1", Key: key.PublicKey().Bytes(), Auth: make([]byte, 16)}
}

func TestSend(t *testing.T) {
	t.Parallel()
	server, d := firebasetest.Start(t), phone(t)
	s, ctx := server.Sender, t.Context()
	// The longest text arrives, and the second message needs no new login.
	for range 2 {
		if err := s.Send(ctx, d, []byte(strings.Repeat("x", firebase.MaxText))); err != nil {
			t.Fatal(err)
		}
		m := <-server.Got
		if m.FID != d.Endpoint || m.Android.Priority != "HIGH" || m.Android.TTL != "86400s" || len(m.Data) != 1 {
			t.Errorf("message = %+v", m)
		}
		if secret, err := base64.RawURLEncoding.DecodeString(m.Data["text"]); err != nil || strings.Contains(string(secret), "xxx") {
			t.Errorf("the text is %q, %v", secret, err)
		}
	}
	if n := server.Tokens.Load(); n != 1 {
		t.Errorf("%d logins", n)
	}
	for code, want := range map[string]string{"UNREGISTERED": firebase.ErrGone.Error(), "INTERNAL": `firebase answered 500 Internal Server Error: FAILED "no"`, "EXPIRED": "firebase answered 401"} {
		server.Refuse.Store(code)
		err := s.Send(ctx, d, []byte("x"))
		if err == nil || !strings.HasPrefix(err.Error(), want) || errors.Is(err, firebase.ErrGone) != (code == "UNREGISTERED") {
			t.Errorf("%s: %v", code, err)
		}
	}
	// A token that Google ended is not used again.
	server.Refuse.Store("EXPIRED")
	_ = s.Send(ctx, d, []byte("x"))
	server.Refuse.Store("")
	before := server.Tokens.Load()
	if err := s.Send(ctx, d, []byte("x")); err != nil || server.Tokens.Load() != before+1 {
		t.Errorf("after the end of a token: %v, %d logins", err, server.Tokens.Load()-before)
	}
	if err := s.Send(ctx, d, make([]byte, webpush.MaxText+1)); err == nil {
		t.Error("a text that is too long is sent")
	}
	s.API = "http://127.0.0.1:1"
	if err := s.Send(ctx, d, []byte("x")); err == nil {
		t.Error("no server, and no error")
	}
	s.API = "://"
	if err := s.Send(ctx, d, []byte("x")); err == nil {
		t.Error("a wrong address, and no error")
	}
}

func TestLoginFails(t *testing.T) {
	t.Parallel()
	server, other := firebasetest.Start(t), firebasetest.Start(t)
	url := func(s *firebasetest.Server) string {
		_, rest, _ := strings.Cut(s.Account, `"token_uri":"`)
		out, _, _ := strings.Cut(rest, `"`)
		return out
	}
	for name, to := range map[string]string{"the key of a different account": url(other), "no server": "http://127.0.0.1:1", "a wrong address": "://"} {
		s, err := firebase.New(strings.Replace(server.Account, url(server), to, 1))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Send(t.Context(), phone(t), []byte("x")); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestNew(t *testing.T) {
	t.Parallel()
	good := firebasetest.Start(t).Account
	if s, err := firebase.New(" \n"); s != nil || err != nil {
		t.Errorf("without an account: %v, %v", s, err)
	}
	if s, err := firebase.New(base64.StdEncoding.EncodeToString([]byte(good)) + "\n"); s == nil || err != nil {
		t.Errorf("base64: %v", err)
	}
	for name, text := range map[string]string{
		"not base64":   "a secret!",
		"not JSON":     "{a secret",
		"a phone file": `{"project_info": {}}`,
		"no key":       `{"project_id": "a secret", "client_email": "a", "token_uri": "a"}`,
		"a wrong key":  `{"project_id": "a secret", "client_email": "a", "token_uri": "a", "private_key": "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"}`,
	} {
		if s, err := firebase.New(text); s != nil || err == nil || strings.Contains(err.Error(), "a secret") {
			t.Errorf("%s: %v, %v", name, s, err)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	good := phone(t)
	if err := firebase.Check(good); err != nil {
		t.Error(err)
	}
	address, secret := good, good
	address.Endpoint = "https://push.example/1"
	secret.Auth = nil
	for _, d := range []webpush.Device{address, secret} {
		if firebase.Check(d) == nil {
			t.Errorf("%+v is good", d)
		}
	}
}
