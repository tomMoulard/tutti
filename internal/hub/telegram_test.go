package hub_test

import (
	"encoding/json"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/telegram"
	"github.com/tomMoulard/tutti/internal/connector/telegram/telegramtest"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/secret"
)

// With the app of the server, a user enters the phone number only. An account
// keeps the app that it was made with, also after the server gets one.
//
//nolint:paralleltest // The server of Telegram is the same for the complete process.
func TestTelegramAppOfTheServer(t *testing.T) {
	telegramtest.Start(t, nil)
	e, ctx := StartReal(t), t.Context()
	connectWith := func(first *v1.TelegramLogin) {
		t.Helper()
		for _, in := range []*v1.TelegramLogin{first, {Code: telegramtest.Code}} {
			Must(e.ConnectAccount(ctx, &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Telegram{Telegram: in}}))(t)
		}
	}
	list := func() *v1.ListAccountsResponse { return Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t) }
	connected := func() bool {
		for _, a := range list().Accounts {
			if a.Network == "telegram" {
				return a.State == v1.AccountState_ACCOUNT_STATE_CONNECTED
			}
		}
		return false
	}
	app := func() telegram.App {
		var sealed []byte
		if err := e.Pool.QueryRow(ctx, "SELECT login FROM account WHERE network = 'telegram'").Scan(&sealed); err != nil {
			t.Fatal(err)
		}
		text := Must(Must(secret.NewBox(make([]byte, 32)))(t).Open(sealed, hub.FirstUser+"/account/telegram"))(t)
		var login telegram.Login
		if err := json.Unmarshal([]byte(text), &login); err != nil {
			t.Fatal(err)
		}
		return login.App
	}

	if list().TelegramApp {
		t.Error("the server has an app")
	}
	connectWith(&v1.TelegramLogin{ApiId: 1, ApiHash: "own", Phone: telegramtest.Phone})
	e.Telegram = telegram.App{APIID: 2, APIHash: "of the server"}
	e.Restart()
	e.Eventually("the account connects with its own app", connected)
	if got := app(); got.APIID != 1 || got.APIHash != "own" {
		t.Errorf("the app of the old account = %v", got.APIID)
	}

	answer := list()
	if !answer.TelegramApp || strings.Contains(answer.String(), "of the server") {
		t.Errorf("answer = %v", answer)
	}
	connectWith(&v1.TelegramLogin{Phone: telegramtest.Phone})
	e.Eventually("the account connects with the app of the server", connected)
	if got := app(); got != e.Telegram {
		t.Errorf("the app of the new login = %v", got.APIID)
	}
}

//nolint:paralleltest // The server of Telegram is the same for the complete process.
func TestTelegramAccount(t *testing.T) {
	s := telegramtest.Start(t, nil)
	s.NeedPassword(1)
	e, ctx := StartReal(t), t.Context()
	do := func(in *v1.TelegramLogin) (*v1.ConnectAccountResponse, error) {
		return e.ConnectAccount(ctx, &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Telegram{Telegram: in}})
	}
	account := func() *v1.Account {
		for _, a := range Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts {
			if a.Network == "telegram" {
				return a
			}
		}
		return nil
	}

	_, err := do(&v1.TelegramLogin{Code: telegramtest.Code})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = do(&v1.TelegramLogin{Phone: "nothing"})
	if err == nil {
		t.Error("a wrong phone number works")
	}
	first := &v1.TelegramLogin{ApiId: 1, ApiHash: "hash", Phone: telegramtest.Phone}
	if r := Must(do(first))(t); r.Next != v1.LoginStep_LOGIN_STEP_CODE {
		t.Fatalf("next = %v", r.Next)
	}
	if _, err := do(&v1.TelegramLogin{Code: "00000"}); err == nil {
		t.Error("a wrong code works")
	}
	if r := Must(do(&v1.TelegramLogin{Code: telegramtest.Code}))(t); r.Next != v1.LoginStep_LOGIN_STEP_PASSWORD {
		t.Fatalf("next = %v", r.Next)
	}
	_, err = do(&v1.TelegramLogin{Password: "wrong"})
	wantCode(t, err, connect.CodeInvalidArgument)
	if r := Must(do(&v1.TelegramLogin{Password: "good"}))(t); r.Next != v1.LoginStep_LOGIN_STEP_UNSPECIFIED {
		t.Fatalf("next = %v", r.Next)
	}
	connected := func() bool { return account().State == v1.AccountState_ACCOUNT_STATE_CONNECTED }
	e.Eventually("the account connects", connected)
	if a := account(); a.Address != telegramtest.Phone {
		t.Errorf("account = %v", a)
	}
	e.Restart()
	e.Eventually("the account connects again", connected)

	// The person ends the session on the phone while the hub is off.
	s.Close()
	e.Restart()
	e.Eventually("the user must log in again", func() bool {
		a := account()
		return a.State == v1.AccountState_ACCOUNT_STATE_FAILED && a.Error != ""
	})

	for _, bad := range []*v1.ConnectAccountRequest{{}, {Login: &v1.ConnectAccountRequest_Email{Email: &v1.EmailLogin{Address: "a@b.c"}}}, {Login: &v1.ConnectAccountRequest_Email{Email: &v1.EmailLogin{Address: "nobody", Password: "x"}}}} {
		_, err := e.ConnectAccount(ctx, bad)
		wantCode(t, err, connect.CodeInvalidArgument)
	}
	_, err = e.DisconnectAccount(ctx, &v1.DisconnectAccountRequest{Network: "pigeon"})
	wantCode(t, err, connect.CodeInvalidArgument)

	// A login that a new version cannot read must not stop the hub.
	if _, err := e.Pool.Exec(ctx, "UPDATE account SET login = 'broken'"); err != nil {
		t.Fatal(err)
	}
	e.Restart()
	if a := account(); a.State != v1.AccountState_ACCOUNT_STATE_DISCONNECTED {
		t.Errorf("account = %v", a)
	}
}
