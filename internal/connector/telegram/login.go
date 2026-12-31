// Package telegram connects a Telegram account of a person, with the official
// protocol for user apps.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tgerr"

	"github.com/tomMoulard/tutti/internal/connector"
)

// App is a registration at Telegram. APIHash is a secret.
type App struct {
	APIID   int
	APIHash string
}

// ParseApp reads the app of a server. Two empty texts are no app.
func ParseApp(id, hash string) (App, error) {
	if id == "" && hash == "" {
		return App{}, nil
	}
	number, err := strconv.Atoi(id)
	if err != nil || number <= 0 || hash == "" {
		return App{}, errors.New("give the number api_id and the text api_hash of https://my.telegram.org, or none of them")
	}
	return App{APIID: number, APIHash: hash}, nil
}

// Login opens the account. It keeps the App that it was made with, because
// Session belongs to it. Session is the key of the device, so it is a secret.
type Login struct {
	App

	Phone   string
	Session []byte
}

const loginTimeout = 40 * time.Second

// ErrPassword tells that the account has a password in addition to the code.
var ErrPassword = errors.New("this account also has a password")

// Pending is a login that waits for the code or for the password.
type Pending struct {
	login   Login
	storage *session.StorageMemory
	hash    string
}

// Options is the base of each connection. Its zero value uses the servers of
// Telegram. See telegramtest.
var Options telegram.Options

func newClient(l Login, storage session.Storage, handler telegram.UpdateHandler) *telegram.Client {
	o := Options
	o.SessionStorage, o.UpdateHandler = storage, handler
	o.Device = telegram.DeviceConfig{DeviceModel: "Tutti", SystemVersion: "1", AppVersion: "1"}
	return telegram.NewClient(l.APIID, l.APIHash, o)
}

func (p *Pending) run(ctx context.Context, fn func(ctx context.Context, a *auth.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	client := newClient(p.login, p.storage, nil)
	return client.Run(ctx, func(ctx context.Context) error { return fn(ctx, client.Auth()) })
}

// Start asks Telegram for a code. Telegram sends it to the other devices of
// the person.
func Start(ctx context.Context, l Login) (*Pending, error) {
	l.APIHash, l.Phone = strings.TrimSpace(l.APIHash), strings.TrimSpace(l.Phone)
	if l.APIID <= 0 || l.APIHash == "" {
		return nil, fmt.Errorf("%w: enter the API ID and the API hash from https://my.telegram.org", connector.ErrLogin)
	}
	if !strings.HasPrefix(l.Phone, "+") {
		return nil, fmt.Errorf("%w: write the phone number with its country code, for example +33", connector.ErrLogin)
	}
	p := &Pending{login: l, storage: &session.StorageMemory{}}
	err := p.run(ctx, func(ctx context.Context, a *auth.Client) error {
		sent, err := a.SendCode(ctx, l.Phone, auth.SendCodeOptions{})
		if err != nil {
			return err
		}
		code, ok := sent.(interface{ GetPhoneCodeHash() string })
		if !ok {
			return fmt.Errorf("unexpected answer %T", sent)
		}
		p.hash = code.GetPhoneCodeHash()
		return nil
	})
	return p, explain(err)
}

// Code signs in with the code. ErrPassword means that Password must follow.
func (p *Pending) Code(ctx context.Context, code string) error {
	err := p.run(ctx, func(ctx context.Context, a *auth.Client) error {
		_, err := a.SignIn(ctx, p.login.Phone, strings.TrimSpace(code), p.hash)
		return err
	})
	if errors.Is(err, auth.ErrPasswordAuthNeeded) {
		return ErrPassword
	}
	return explain(err)
}

// Password signs in after Code returned ErrPassword.
func (p *Pending) Password(ctx context.Context, password string) error {
	return explain(p.run(ctx, func(ctx context.Context, a *auth.Client) error {
		_, err := a.Password(ctx, password)
		return err
	}))
}

// Login returns the complete login to store.
func (p *Pending) Login() (Login, error) {
	l := p.login
	var err error
	l.Session, err = p.storage.Bytes(nil)
	return l, err
}

// explain changes the codes of Telegram to text for the user.
func explain(err error) error {
	if err == nil {
		return nil
	}
	if wait, ok := tgerr.AsFloodWait(err); ok {
		return fmt.Errorf("%w: too many tries, wait %s", connector.ErrLogin, wait)
	}
	for code, text := range map[string]string{
		"API_ID_INVALID": "the API ID or the API hash is wrong", "API_ID_PUBLISHED_FLOOD": "Telegram blocked this API ID",
		"PHONE_NUMBER_INVALID": "the phone number is wrong", "PHONE_NUMBER_BANNED": "Telegram blocked this phone number",
		"PHONE_NUMBER_UNOCCUPIED": "this phone number has no Telegram account",
		"PHONE_CODE_INVALID":      "the code is wrong", "PHONE_CODE_EXPIRED": "the code is too old: start again",
		"PASSWORD_HASH_INVALID": "the password is wrong",
	} {
		if tgerr.Is(err, code) {
			return fmt.Errorf("%w: %s", connector.ErrLogin, text)
		}
	}
	var signUp *auth.SignUpRequired
	switch {
	case errors.Is(err, auth.ErrPasswordInvalid):
		return fmt.Errorf("%w: the password is wrong", connector.ErrLogin)
	case errors.As(err, &signUp):
		return fmt.Errorf("%w: this phone number has no Telegram account", connector.ErrLogin)
	case auth.IsUnauthorized(err):
		return fmt.Errorf("%w: Telegram closed this session, connect the account again", connector.ErrLogin)
	}
	return err
}
