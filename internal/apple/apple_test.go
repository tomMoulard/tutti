package apple_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/tomMoulard/tutti/internal/apple"
	"github.com/tomMoulard/tutti/internal/apple/appletest"
	"github.com/tomMoulard/tutti/internal/webpush"
)

func phone(t *testing.T) webpush.Device {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return webpush.Device{Endpoint: strings.Repeat("0a", 32), Key: key.PublicKey().Bytes(), Auth: make([]byte, 16)}
}

func TestSend(t *testing.T) {
	t.Parallel()
	server, d, ctx := appletest.Start(t), phone(t), t.Context()
	send := func(tag, text string) (appletest.Message, error) {
		err := server.Sender.Send(ctx, d, tag, []byte(text))
		return <-server.Got, err
	}
	// The longest text arrives, and one token is good for many messages.
	first, err := send("personId/1", strings.Repeat("x", apple.MaxText))
	if err != nil {
		t.Fatal(err)
	}
	second, err := send("personId/1", "short")
	if err != nil || first.Token != second.Token || first.Tag != second.Tag {
		t.Errorf("the second message = %+v, %v", second, err)
	}
	other, err := send("personId/2", "short")
	if err != nil || other.Tag == first.Tag || strings.Contains(other.Tag, "person") {
		t.Errorf("the tag of another chat = %q, %v", other.Tag, err)
	}
	if secret, err := base64.StdEncoding.DecodeString(first.Text); err != nil || strings.Contains(string(secret), "xxx") || first.Device != d.Endpoint || first.APS.Mutable != 1 {
		t.Errorf("the first message = %+v, %v", first, err)
	}
	server.Refuse.Store("Unregistered")
	if _, err := send("", "x"); !errors.Is(err, apple.ErrGone) {
		t.Errorf("a phone without the app: %v", err)
	}
	server.Refuse.Store("ExpiredProviderToken")
	if _, err := send("", "x"); err == nil || !strings.Contains(err.Error(), "403 Forbidden") {
		t.Errorf("an old token: %v", err)
	}
	server.Refuse.Store("")
	if fresh, err := send("", "x"); err != nil || fresh.Token == first.Token {
		t.Errorf("after an old token: %v", err)
	}
	if err := server.Sender.Send(ctx, d, "", make([]byte, webpush.MaxText+1)); err == nil {
		t.Error("a text that is too long is sent")
	}
	for _, address := range []string{"http://127.0.0.1:1", "://"} {
		server.Sender.API = address
		if err := server.Sender.Send(ctx, d, "", []byte("x")); err == nil {
			t.Errorf("%s: no error", address)
		}
	}
}

func TestNew(t *testing.T) {
	t.Parallel()
	good := appletest.Start(t).Account
	with := func(change func(*apple.Account)) apple.Account {
		a := good
		change(&a)
		return a
	}
	if s, err := apple.New(with(func(a *apple.Account) { a.Key = "\n" })); s != nil || err != nil {
		t.Errorf("without a key: %v, %v", s, err)
	}
	if s, err := apple.New(with(func(a *apple.Account) { a.Key = base64.StdEncoding.EncodeToString([]byte(a.Key)) })); s == nil || err != nil {
		t.Errorf("base64: %v", err)
	}
	for name, a := range map[string]apple.Account{
		"no team":     with(func(a *apple.Account) { a.Team = "" }),
		"not base64":  with(func(a *apple.Account) { a.Key = "a secret!" }),
		"not a key":   with(func(a *apple.Account) { a.Key = base64.StdEncoding.EncodeToString([]byte("a secret")) }),
		"a wrong key": with(func(a *apple.Account) { a.Key = "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n" }),
	} {
		if s, err := apple.New(a); s != nil || err == nil || strings.Contains(err.Error(), "a secret") {
			t.Errorf("%s: %v, %v", name, s, err)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	good := phone(t)
	if err := apple.Check(good); err != nil {
		t.Error(err)
	}
	address, secret := good, good
	address.Endpoint = "../3/device"
	secret.Auth = nil
	for _, d := range []webpush.Device{address, secret} {
		if apple.Check(d) == nil {
			t.Errorf("%+v is good", d)
		}
	}
}
