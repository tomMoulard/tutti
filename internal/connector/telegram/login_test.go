package telegram_test

import (
	"context"
	"errors"
	"testing"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/telegram"
	"github.com/tomMoulard/tutti/internal/connector/telegram/telegramtest"
)

func TestLogin(t *testing.T) {
	s := telegramtest.Start(t, nil)
	ctx := t.Context()
	l := telegram.Login{APIID: 1, APIHash: " hash ", Phone: "+1"}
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
