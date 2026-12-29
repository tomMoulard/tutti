package hub_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/email/mailtest"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/store/db"
)

func mailServer(t *testing.T) (*mailtest.Server, *v1.ConnectAccountRequest) {
	t.Helper()
	return mailServerFor(t, "me@example.com")
}

func mailServerFor(t *testing.T, address string) (*mailtest.Server, *v1.ConnectAccountRequest) {
	t.Helper()
	s, err := mailtest.Start(address, "app-password-1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Email{Email: &v1.EmailLogin{
		Address: address, Password: "app-password-1", ImapServer: s.IMAP, SmtpServer: s.SMTP, Name: "Tom",
	}}}
}

func emailAccount(t *testing.T, e *Env) *v1.Account {
	t.Helper()
	for _, a := range Must(e.ListAccounts(t.Context(), &v1.ListAccountsRequest{}))(t).Accounts {
		if a.Network == "email" {
			return a
		}
	}
	t.Fatal("no email account")
	return nil
}

func waitForState(t *testing.T, e *Env, want v1.AccountState) {
	t.Helper()
	e.Eventually(want.String(), func() bool { return emailAccount(t, e).State == want })
}

func TestEmailAccount(t *testing.T) {
	e, ctx := StartReal(t), t.Context()
	s, login := mailServer(t)
	if n := Must(e.ListNetworks(ctx, &v1.ListNetworksRequest{}))(t).Networks; len(n) != 0 {
		t.Errorf("a new hub has networks: %v", n)
	}
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_DISCONNECTED)

	// A wrong password stores nothing.
	login.GetEmail().Password = "wrong"
	_, err := e.ConnectAccount(ctx, login)
	wantCode(t, err, connect.CodeInvalidArgument)
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_DISCONNECTED)

	if err := s.Receive("Sam Rivera <sam@example.com>", "Lunch", "Are you free?", ""); err != nil {
		t.Fatal(err)
	}
	login.GetEmail().Password = "app-password-1"
	Must(e.ConnectAccount(ctx, login))(t)
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_CONNECTED)
	if a := emailAccount(t, e); a.Address != "me@example.com" || a.Simulated || strings.Contains(a.String(), "app-password") {
		t.Errorf("account = %v", a)
	}
	var stored []byte
	if err := e.Pool.QueryRow(ctx, "SELECT login FROM account").Scan(&stored); err != nil || len(stored) == 0 || strings.Contains(string(stored), "app-password") {
		t.Errorf("the stored login is not encrypted: %q, %v", stored, err)
	}

	var sam string
	e.Eventually("the chat of Sam", func() bool {
		chats := Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats
		if len(chats) == 1 && chats[0].Title == "Sam Rivera" {
			sam = chats[0].GetPersonId()
		}
		return sam != ""
	})
	send := &v1.SendMessageRequest{PersonId: sam, Network: "email", Body: "Yes"}
	Must(e.SendMessage(ctx, send))(t)
	e.Eventually("the mail", func() bool { return len(s.Sent()) == 1 })
	delivered := func() bool {
		m := chat(t, e, sam).Messages
		last := m[len(m)-1]
		return len(last.Deliveries) == 1 && last.Deliveries[0].Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT
	}
	e.Eventually("the delivery", delivered)

	// After a restart, the hub reads the same mail again and changes nothing.
	e.Restart()
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_CONNECTED)
	if err := s.Receive("Sam Rivera <sam@example.com>", "Re: Lunch", "Great", "x@y"); err != nil {
		t.Fatal(err)
	}
	e.Eventually("the new mail", func() bool { return strings.Contains(bodies(chat(t, e, sam).Messages), "Great") })
	// A mail server stores whole seconds, so the order inside one is not known.
	got := strings.Split(bodies(chat(t, e, sam).Messages), "|")
	slices.Sort(got)
	if !slices.Equal(got, []string{"Great", "Lunch\n\nAre you free?", "Yes"}) {
		t.Errorf("messages = %q", got)
	}

	// The messages stay without the account, but nothing can leave.
	Must(e.DisconnectAccount(ctx, &v1.DisconnectAccountRequest{Network: "email"}))(t)
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_DISCONNECTED)
	if n := len(chat(t, e, sam).Messages); n != 3 {
		t.Errorf("%d messages after the disconnection", n)
	}
	_, err = e.SendMessage(ctx, send)
	wantCode(t, err, connect.CodeFailedPrecondition)
	if len(s.Sent()) != 1 {
		t.Errorf("sent = %v", s.Sent())
	}
	e.Restart()
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_DISCONNECTED)
}

func TestLostConnectionIsVisible(t *testing.T) {
	e := StartReal(t)
	s, login := mailServer(t)
	Must(e.ConnectAccount(t.Context(), login))(t)
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_CONNECTED)
	s.Close()
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_FAILED)
	if emailAccount(t, e).Error == "" {
		t.Error("the failure has no text")
	}
}

func TestSimulatedHubRefusesRealAccounts(t *testing.T) {
	e := Start(t)
	_, login := mailServer(t)
	_, err := e.ConnectAccount(t.Context(), login)
	wantCode(t, err, connect.CodeFailedPrecondition)
	if a := emailAccount(t, e); !a.Simulated {
		t.Errorf("account = %v", a)
	}
}

// A network that the user disconnects can stop during a commit. The hub must
// know the result, or a new message comes in without a change on the page.
func TestCommitIgnoresTheEndOfTheCall(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx, stop := context.WithCancel(t.Context())
	err := e.Hub.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		_, err := tx.Exec(ctx, "UPDATE owner SET name = 'After'")
		stop()
		return err
	})
	var name string
	if scan := e.Pool.QueryRow(t.Context(), "SELECT name FROM owner").Scan(&name); err != nil || scan != nil || name != "After" {
		t.Errorf("name = %q, %v, %v", name, err, scan)
	}
}
