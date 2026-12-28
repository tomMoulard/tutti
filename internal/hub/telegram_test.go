package hub_test

import (
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/telegram/telegramtest"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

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
