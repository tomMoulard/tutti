package hub_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/connector/irc"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// scanDriver is a network that shows a code, and then needs a confirmation.
type scanDriver struct {
	mu     sync.Mutex
	opened []string
	save   func(json.RawMessage) error
	next   chan error
}

func (*scanDriver) Network() string { return "slack" }

func (*scanDriver) Form() connector.Form {
	return connector.Form{
		Help: "help", Warning: "warning", Action: "Go", Links: []connector.Link{{Label: "page", URL: "https://example.com"}},
		Fields: []connector.Field{{Key: "token", Label: "Token", Secret: true}, {Key: "team", Label: "Team", Optional: true}},
		Copy:   "copy",
		Window: &connector.Window{
			Name: "Slack", Start: "https://slack.example/login", Site: "https://slack.example/", Domains: []string{"slack.example"},
			Needed: []string{"d"}, Optional: []string{"b"}, Unfinished: []string{"/login"},
		},
	}
}

func (d *scanDriver) Start(_ context.Context, values map[string]string) (*connector.Pending, error) {
	if values["token"] == "wrong" {
		return nil, errors.New("the token is wrong")
	}
	return connector.Begin(func(ctx context.Context, show func(connector.Step)) (connector.Step, error) {
		for _, s := range []connector.Step{{Kind: connector.StepScan, Text: "code"}, {Kind: connector.StepOpen, Text: "ABC", URL: "https://example.com/device"}} {
			show(s)
			select {
			case err := <-d.next:
				if err != nil {
					return connector.Step{}, err
				}
			case <-ctx.Done():
				return connector.Step{}, ctx.Err()
			}
		}
		return connector.Step{Kind: connector.StepDone, Login: json.RawMessage(`"first"`), Address: "tom"}, nil
	}), nil
}

func (d *scanDriver) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.opened, d.save = append(d.opened, string(login)), save
	nets, _ := fake.Defaults(time.Millisecond)
	for _, n := range nets {
		if n.Network() == "slack" {
			return n, nil
		}
	}
	return nil, errors.New("no network")
}

func (d *scanDriver) all() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return strings.Join(d.opened, " ")
}

func TestFormLogin(t *testing.T) {
	d := &scanDriver{next: make(chan error, 1)}
	e := StartReal(t, d)
	account := func() *v1.Account {
		for _, a := range Must(e.ListAccounts(t.Context(), &v1.ListAccountsRequest{}))(t).Accounts {
			if a.Network == "slack" {
				return a
			}
		}
		t.Fatal("no account")
		return nil
	}
	do := func(token string, wait bool) (*v1.ConnectAccountResponse, error) {
		return e.ConnectAccount(t.Context(), &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{
			Form: &v1.FormLogin{Network: "slack", Values: map[string]string{"token": token}, Wait: wait},
		}})
	}
	f := account().LoginForm
	if f.GetHelp() != "help" || f.Warning != "warning" || f.Action != "Go" || len(f.Links) != 1 || len(f.Fields) != 2 || !f.Fields[0].Secret || !f.Fields[1].Optional {
		t.Errorf("form = %v", f)
	}
	window := &v1.LoginWindow{
		Name: "Slack", Start: "https://slack.example/login", Site: "https://slack.example/", Domains: []string{"slack.example"},
		Needed: []string{"d"}, Optional: []string{"b"}, Unfinished: []string{"/login"},
	}
	if f.Copy != "copy" || !proto.Equal(f.Window, window) {
		t.Errorf("window = %v", f.Window)
	}
	for name, token := range map[string]string{"an empty value": " ", "a wrong value": "wrong"} {
		if _, err := do(token, false); err == nil {
			t.Errorf("%s works", name)
		}
	}
	if _, err := do("", true); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("a wait without a login = %v", err)
	}
	if _, err := e.ConnectAccount(t.Context(), &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{Form: &v1.FormLogin{Network: "linkedin"}}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a network without a driver = %v", err)
	}

	step := Must(do("good", false))(t)
	if step.Next != v1.LoginStep_LOGIN_STEP_SCAN || !strings.HasPrefix(string(step.QrCode), "\x89PNG") || step.Text != "" {
		t.Fatalf("first step = %v", step)
	}
	// The page puts the white around the code, so the picture has none. The squares have the color of its text.
	if code := Must(png.Decode(bytes.NewReader(step.QrCode)))(t); color.NRGBAModel.Convert(code.At(0, 0)) != (color.NRGBA{0x18, 0x19, 0x1B, 0xFF}) || code.Bounds().Dx()%6 != 0 {
		t.Errorf("the code starts with %v, in %v", code.At(0, 0), code.Bounds())
	}
	d.next <- errors.New("the phone refused")
	if _, err := do("", true); err == nil || !strings.Contains(err.Error(), "the phone refused") {
		t.Errorf("a refused login = %v", err)
	}

	Must(do("good", false))(t)
	d.next <- nil
	if step = Must(do("", true))(t); step.Next != v1.LoginStep_LOGIN_STEP_OPEN || step.Text != "ABC" || step.Url == "" {
		t.Fatalf("second step = %v", step)
	}
	d.next <- nil
	if step = Must(do("", true))(t); step.Next != v1.LoginStep_LOGIN_STEP_UNSPECIFIED {
		t.Fatalf("last step = %v", step)
	}
	e.Eventually("the account is connected", func() bool { return account().State == v1.AccountState_ACCOUNT_STATE_CONNECTED })
	if a := account(); a.Address != "tom" {
		t.Errorf("account = %v", a)
	}

	// The network changes the login, and the next start uses the new one.
	d.mu.Lock()
	save := d.save
	d.mu.Unlock()
	if err := save(json.RawMessage(`"second"`)); err != nil {
		t.Fatal(err)
	}
	e.Restart()
	e.Eventually("the account connects again", func() bool { return account().State == v1.AccountState_ACCOUNT_STATE_CONNECTED })
	if got := d.all(); got != `"first" "second"` {
		t.Errorf("logins = %s", got)
	}
	Must(e.DisconnectAccount(t.Context(), &v1.DisconnectAccountRequest{Network: "slack"}))(t)
	e.Eventually("the account is not connected", func() bool { return account().State == v1.AccountState_ACCOUNT_STATE_DISCONNECTED })
}

// keyDriver keeps the keys of a device outside of the login.
type keyDriver struct {
	scanDriver

	fail    error
	forgets int
}

type keyConnector struct {
	connector.Connector
	d *keyDriver
}

func (*keyDriver) Start(context.Context, map[string]string) (*connector.Pending, error) {
	return connector.Done("login", "tom")
}

func (d *keyDriver) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	c, err := d.scanDriver.Open(login, save)
	return keyConnector{c, d}, err
}

func (c keyConnector) Forget(context.Context) error {
	c.d.forgets++
	return c.d.fail
}

// codeDriver is a network that sends a code to the user.
type codeDriver struct{ scanDriver }

func (*codeDriver) Form() connector.Form {
	return connector.Form{Fields: []connector.Field{{Key: "email"}, {Key: connector.RequestKey, Optional: true}}}
}

func (*codeDriver) Start(_ context.Context, values map[string]string) (*connector.Pending, error) {
	if values[connector.RequestKey] != "" {
		return connector.Done("browser", "ada")
	}
	return connector.BeginAsking(func(ctx context.Context, ask connector.Ask) (connector.Step, error) {
		for {
			code, err := ask(ctx, connector.Step{Kind: connector.StepCode, Help: "look in your mail"})
			if err != nil || code == "1234" {
				return connector.Step{Kind: connector.StepDone, Login: json.RawMessage(`"password"`), Address: "ada"}, err
			}
		}
	}), nil
}

func TestLoginWithACode(t *testing.T) {
	d := &codeDriver{}
	e := StartReal(t, d)
	do := func(f *v1.FormLogin) (*v1.ConnectAccountResponse, error) {
		f.Network = "slack"
		return e.ConnectAccount(t.Context(), &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{Form: f}})
	}
	if _, err := do(&v1.FormLogin{Code: "1234"}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("a code without a login = %v", err)
	}
	step := Must(do(&v1.FormLogin{Values: map[string]string{"email": "ada@example.com"}}))(t)
	for _, code := range []string{"wrong", " 1234 "} {
		if step.Next != v1.LoginStep_LOGIN_STEP_CODE || step.Help != "look in your mail" {
			t.Fatalf("step = %v", step)
		}
		step = Must(do(&v1.FormLogin{Code: code}))(t)
	}
	if step.Next != v1.LoginStep_LOGIN_STEP_UNSPECIFIED || !strings.HasSuffix(d.all(), `"password"`) {
		t.Fatalf("last step = %v, logins = %s", step, d.all())
	}
	// A copied request needs no other value.
	Must(do(&v1.FormLogin{Values: map[string]string{connector.RequestKey: "curl"}}))(t)
	if !strings.HasSuffix(d.all(), `"browser"`) {
		t.Errorf("logins = %s", d.all())
	}
}

func TestLoginAgainRemovesTheOldKeys(t *testing.T) {
	d := &keyDriver{}
	e := StartReal(t, d)
	for i, fail := range []error{nil, nil, errors.New("the disk is broken")} {
		d.fail = fail
		Must(e.ConnectAccount(t.Context(), &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{Form: &v1.FormLogin{
			Network: "slack", Values: map[string]string{"token": "x"},
		}}}))(t)
		if d.forgets != i {
			t.Errorf("%d logins removed %d", i+1, d.forgets)
		}
	}
}

func TestDisconnectRemovesTheKeys(t *testing.T) {
	d := &keyDriver{}
	e := StartReal(t, d)
	ctx := t.Context()
	for i, fail := range []error{nil, errors.New("the disk is broken")} {
		d.fail = fail
		Must(e.ConnectAccount(ctx, &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{Form: &v1.FormLogin{
			Network: "slack", Values: map[string]string{"token": "x"},
		}}}))(t)
		_, err := e.DisconnectAccount(ctx, &v1.DisconnectAccountRequest{Network: "slack"})
		if (err == nil) != (fail == nil) || (err != nil && !strings.Contains(err.Error(), "still on the computer")) || d.forgets != i+1 {
			t.Errorf("disconnect = %v after %d calls", err, d.forgets)
		}
		for _, a := range Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts {
			if a.Network == "slack" && a.State != v1.AccountState_ACCOUNT_STATE_DISCONNECTED {
				t.Errorf("account = %v", a)
			}
		}
	}
}

// slowDriver needs some time to open an account.
type slowDriver struct {
	keyDriver

	opening, goOn chan struct{}
}

func (d *slowDriver) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	d.opening <- struct{}{}
	<-d.goOn
	return d.keyDriver.Open(login, save)
}

// A phone can end its request while the hub saves the login, and then ask again.
func TestLoginContinuesWithoutTheDevice(t *testing.T) {
	d := &slowDriver{opening: make(chan struct{}, 2), goOn: make(chan struct{})}
	e := StartReal(t, d)
	ask := func(ctx context.Context, in *v1.FormLogin) <-chan error {
		answer := make(chan error, 1)
		go func() {
			_, err := e.Hub.ConnectAccount(ctx, &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{Form: in}})
			answer <- err
		}()
		return answer
	}
	ctx, leave := context.WithCancel(t.Context())
	first := ask(ctx, &v1.FormLogin{Network: "slack", Values: map[string]string{"token": "x"}})
	<-d.opening
	leave()
	second := ask(t.Context(), &v1.FormLogin{Network: "slack", Wait: true})
	select {
	case err := <-second:
		t.Fatalf("the second request does not wait for the save: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(d.goOn)
	if err := <-first; err != nil {
		t.Errorf("the save without the device = %v", err)
	}
	if err := <-second; err != nil {
		t.Errorf("the second request = %v", err)
	}
	accountOf(t, e, "slack", "tom")
	if got := d.all(); got != `"login"` {
		t.Errorf("logins = %s", got)
	}
}

// renewDriver signs in again with the stored login.
type renewDriver struct{ keyDriver }

func (d *renewDriver) Form() connector.Form {
	f := d.keyDriver.Form()
	f.Renew = "Look at the phone"
	return f
}

func (*renewDriver) Renew(_ context.Context, login json.RawMessage) (*connector.Pending, error) {
	return connector.Done(string(login)+" again", "tom")
}

func TestRenewLogin(t *testing.T) {
	d := &renewDriver{}
	e := StartReal(t, d, &irc.Driver{})
	ctx := t.Context()
	do := func(ctx context.Context, in *v1.FormLogin) error {
		_, err := e.Hub.ConnectAccount(ctx, &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{Form: in}})
		return err
	}
	if err := do(ctx, &v1.FormLogin{Network: "slack", Values: map[string]string{"token": "x"}}); err != nil {
		t.Fatal(err)
	}
	// The device can lose the last answer, and then it asks again.
	if err := do(ctx, &v1.FormLogin{Network: "slack", Wait: true}); err != nil {
		t.Errorf("a login that is complete = %v", err)
	}
	wantCode(t, do(ctx, &v1.FormLogin{Network: "irc", Wait: true}), connect.CodeFailedPrecondition)
	id := accountOf(t, e, "slack", "tom")
	if err := do(ctx, &v1.FormLogin{Network: "slack", Renew: id}); err != nil {
		t.Fatal(err)
	}
	if got := d.all(); got != `"login" "\"login\" again"` {
		t.Errorf("logins = %s", got)
	}
	if again := accountOf(t, e, "slack", "tom"); again != id {
		t.Errorf("the account %s is now %s", id, again)
	}
	for _, a := range Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts {
		if a.Network == "slack" && a.LoginForm.Renew != "Look at the phone" {
			t.Errorf("form = %v", a.LoginForm)
		}
	}

	wantCode(t, do(ctx, &v1.FormLogin{Network: "irc", Renew: id}), connect.CodeInvalidArgument)
	wantCode(t, do(ctx, &v1.FormLogin{Network: "slack", Renew: "nobody"}), connect.CodeFailedPrecondition)
	if err := do(WithFault(ctx, 1), &v1.FormLogin{Network: "slack", Renew: id}); err == nil {
		t.Error("a login without the database works")
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE account SET login = 'broken'"); err != nil {
		t.Fatal(err)
	}
	if err := do(ctx, &v1.FormLogin{Network: "slack", Renew: id}); err == nil {
		t.Error("a login that nobody can read works")
	}
}
