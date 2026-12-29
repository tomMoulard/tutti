package hub_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const work = "email:me@work.example"

func eve(network, body string) *v1.ReceiveRequest {
	return &v1.ReceiveRequest{Network: network, FromAddress: "eve@example.com", FromName: "Eve", Body: body}
}

// accountOf returns the ID of the account with this address.
func accountOf(t *testing.T, e *Env, network, address string) string {
	t.Helper()
	for _, a := range Must(e.ListAccounts(t.Context(), &v1.ListAccountsRequest{}))(t).Accounts {
		if a.Network == network && a.Address == address {
			return a.Id
		}
	}
	t.Fatalf("no account %q on %s", address, network)
	return ""
}

func TestManyAccountsOnOneNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	add := func(network, address string) error {
		_, err := e.Fake.AddAccount(ctx, &v1.AddAccountRequest{Network: network, Address: address})
		return err
	}
	wantCode(t, add("pigeon", "x"), connect.CodeInvalidArgument)
	wantCode(t, add("email", ""), connect.CodeInvalidArgument)
	if err := add("email", "me@work.example"); err != nil {
		t.Fatal(err)
	}
	home, office := accountOf(t, e, "email", ""), accountOf(t, e, "email", "me@work.example")
	for _, n := range Must(e.ListNetworks(ctx, &v1.ListNetworksRequest{}))(t).Networks {
		if want := map[string]int{"email": 2}[n.Id]; len(n.Accounts) != max(want, 1) {
			t.Errorf("accounts of %s = %v", n.Id, n.Accounts)
		}
	}

	// One person writes to the two addresses, and it stays one chat.
	first, _ := receive(t, e, eve("email", "to home"))
	receive(t, e, eve(work, "to work"))
	person := personOf(t, e, "Eve")
	c := chat(t, e, person)
	if bodies(c.Messages) != "to home|to work" || c.Messages[0].AccountId != home || c.Messages[1].AccountId != office {
		t.Errorf("chat = %v", c.Messages)
	}
	if c.DefaultAccounts["email"] != office || c.DefaultAccounts["sms"] == "" {
		t.Errorf("default accounts = %v", c.DefaultAccounts)
	}

	sent := 0
	send := func(r *v1.SendMessageRequest, want string) {
		t.Helper()
		r.PersonId, r.Body = person, "hello"
		if r.Network == "" {
			r.Network = "email"
		}
		Must(e.SendMessage(ctx, r))(t)
		sent++
		var all []*v1.SentMessage
		e.Eventually("the send", func() bool {
			all = Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages
			return len(all) == sent
		})
		if got := all[sent-1].Network; got != want {
			t.Errorf("the message left from %q, want %q", got, want)
		}
	}
	send(&v1.SendMessageRequest{}, work)
	send(&v1.SendMessageRequest{ReplyTo: first}, "email")
	send(&v1.SendMessageRequest{AccountId: office}, work)
	send(&v1.SendMessageRequest{AccountId: home}, "email")
	send(&v1.SendMessageRequest{}, "email")
	for name, r := range map[string]*v1.SendMessageRequest{
		"an answer from a different account": {Network: "email", ReplyTo: first, AccountId: office},
		"an account of a different network":  {Network: "email", AccountId: accountOf(t, e, "sms", "")},
	} {
		r.PersonId, r.Body = person, "x"
		if _, err := e.SendMessage(ctx, r); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s = %v", name, err)
		}
	}
	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "email", Body: "x", AccountId: "gone"})
	wantCode(t, err, connect.CodeFailedPrecondition)

	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.SendMessage, &v1.SendMessageRequest{PersonId: person, Network: "email", Body: "fault"})
	})
	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.SetTyping, &v1.SetTypingRequest{PersonId: person, Network: "email"})
	})

	// The second account does not come back, and nothing leaves from the first.
	e.Restart()
	if _, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "email", Body: "x", AccountId: office}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("a send from a disconnected account = %v", err)
	}
}

func TestManyMailAccounts(t *testing.T) {
	e := StartReal(t)
	ctx := t.Context()
	_, one := mailServer(t)
	second, two := mailServerFor(t, "work@example.com")
	accounts := func() map[string]v1.AccountState {
		out := map[string]v1.AccountState{}
		for _, a := range Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts {
			if a.Network == "email" {
				out[a.Address] = a.State
			}
		}
		return out
	}
	const on = v1.AccountState_ACCOUNT_STATE_CONNECTED
	Must(e.ConnectAccount(ctx, one))(t)
	// An account from before the addresses has none in the database.
	if _, err := e.Pool.Exec(ctx, "UPDATE account SET address = ''"); err != nil {
		t.Fatal(err)
	}
	e.Restart()
	long := &v1.ConnectAccountRequest{Login: two.Login, AccountName: strings.Repeat("x", 61)}
	_, err := e.ConnectAccount(ctx, long)
	wantCode(t, err, connect.CodeInvalidArgument)
	two.AccountName = "Office"
	Must(e.ConnectAccount(ctx, two))(t)
	two.AccountName = ""                // The account keeps its name.
	Must(e.ConnectAccount(ctx, two))(t) // The same address is the same account.
	if a := accountIn(t, e, accountOf(t, e, "email", "work@example.com")); a.Name != "Office" {
		t.Errorf("account = %v", a)
	}
	both := func() bool {
		a := accounts()
		return len(a) == 2 && a["me@example.com"] == on && a["work@example.com"] == on
	}
	e.Eventually("two accounts", both)
	e.Restart()
	e.Eventually("two accounts after a restart", both)

	Must(e.DisconnectAccount(ctx, &v1.DisconnectAccountRequest{Network: "email", AccountId: accountOf(t, e, "email", "me@example.com")}))(t)
	if a := accounts(); len(a) != 1 || a["work@example.com"] != on {
		t.Errorf("accounts = %v", a)
	}
	if err := second.Receive("Eve <eve@example.com>", "Hi", "Hello", ""); err != nil {
		t.Fatal(err)
	}
	e.Eventually("mail of the second account", func() bool {
		return len(Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats) == 1
	})
	Must(e.DisconnectAccount(ctx, &v1.DisconnectAccountRequest{Network: "email"}))(t)
	if a := accounts(); len(a) != 1 || a[""] != v1.AccountState_ACCOUNT_STATE_DISCONNECTED {
		t.Errorf("accounts = %v", a)
	}
}
