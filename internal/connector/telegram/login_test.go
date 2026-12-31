package telegram_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/telegram"
	"github.com/tomMoulard/tutti/internal/connector/telegram/telegramtest"
)

func TestParseApp(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		id, hash string
		want     telegram.App
		works    bool
	}{
		{"", "", telegram.App{}, true},
		{"12", "secret", telegram.App{APIID: 12, APIHash: "secret"}, true},
		{"12", "", telegram.App{}, false},
		{"", "secret", telegram.App{}, false},
		{"0", "secret", telegram.App{}, false},
	} {
		app, err := telegram.ParseApp(x.id, x.hash)
		if app != x.want || (err == nil) != x.works {
			t.Errorf("%q and %q = %v, %v", x.id, x.hash, app, err)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("the error has the hash: %v", err)
		}
	}
}

func TestLogin(t *testing.T) {
	s := telegramtest.Start(t, nil)
	ctx := t.Context()
	l := telegram.Login{App: telegram.App{APIID: 1, APIHash: " hash "}, Phone: "+1"}
	if _, err := telegram.Start(ctx, l); !errors.Is(err, connector.ErrLogin) {
		t.Fatalf("a wrong phone number = %v", err)
	}
	l.Phone = telegramtest.Phone
	s.NeedPassword(1)
	p, err := telegram.Start(ctx, l)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Code(ctx, "00000"); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a wrong code = %v", err)
	}
	if err := p.Code(ctx, telegramtest.Code); !errors.Is(err, telegram.ErrPassword) {
		t.Fatalf("a code without the password = %v", err)
	}
	if err := p.Password(ctx, "wrong"); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a wrong password = %v", err)
	}
	if err := p.Password(ctx, "right"); err != nil {
		t.Fatal(err)
	}
	if l, err = p.Login(); err != nil || len(l.Session) == 0 {
		t.Fatalf("login = %d bytes, %v", len(l.Session), err)
	}

	c := telegram.New(l)
	connected := errors.New("connected")
	run := func() error {
		return c.Run(ctx, func(_ context.Context, e connector.Event) error {
			if _, ok := e.(connector.Connected); !ok {
				t.Errorf("event = %#v", e)
			}
			return connected
		})
	}
	if err := run(); !errors.Is(err, connected) {
		t.Errorf("run = %v", err)
	}
	s.Close() // The person ended the session on the phone.
	if err := run(); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("run without a session = %v", err)
	}
	l.Session = []byte("broken")
	if err := telegram.New(l).Run(ctx, nil); err == nil {
		t.Error("a broken session works")
	}
}
