package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/connector/fake"
)

var caps = connector.Capabilities{Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, Calls: true, Files: true, Reactions: true, Replies: true, Receipts: true, Typing: true, Numbers: true, Timed: true, Timers: []time.Duration{day}, Block: true, Unblock: true, Profile: true}

// example is the network of the test program.
type example struct{ old bool }

func (example) Network() string      { return "whatsapp" }
func (example) Form() connector.Form { return connector.Form{} }

func (example) Start(_ context.Context, values map[string]string) (*connector.Pending, error) {
	switch values["phone"] {
	case "":
		return nil, fmt.Errorf("%w: the phone number is missing", connector.ErrLogin)
	case "crash":
		os.Exit(3)
	case "now":
		return connector.Done("secret", "+1")
	case "code":
		return connector.BeginAsking(func(ctx context.Context, ask connector.Ask) (connector.Step, error) {
			for {
				code, err := ask(ctx, connector.Step{Kind: connector.StepCode, Help: "the code"})
				if err != nil || code == "1234" {
					return connector.Step{Kind: connector.StepDone, Login: json.RawMessage(`"secret"`), Address: "+5"}, err
				}
			}
		}), nil
	}
	return connector.Begin(func(ctx context.Context, show func(connector.Step)) (connector.Step, error) {
		for i := range 3 {
			show(connector.Step{Kind: connector.StepScan, Text: fmt.Sprint("code ", i)})
			select {
			case <-time.After(100 * time.Millisecond):
			case <-ctx.Done():
				return connector.Step{}, ctx.Err()
			}
		}
		return connector.Step{Kind: connector.StepDone, Login: json.RawMessage(`"secret"`), Address: values["phone"]}, nil
	}), nil
}

// These networks replace the reaction of a person without a word about the last one.
func TestOneReaction(t *testing.T) {
	t.Parallel()
	for _, network := range []string{"whatsapp", "sms", "signal", "instagram", "messenger"} {
		if c := Capabilities(network); !c.Reactions || !c.OneReaction {
			t.Errorf("%s keeps many reactions of one person", network)
		}
	}
}

func (x example) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	n := fake.New("whatsapp", caps, &fake.Log{}, time.Millisecond)
	for i := range 4 {
		if x.old {
			at := time.Now().AddDate(0, 0, i-10)
			if _, err := n.ReceiveOld(connector.Contact{Address: "+33"}, "", connector.MessageReceived{Body: fmt.Sprint(i), At: at}); err != nil {
				return nil, err
			}
		}
	}
	switch string(login) {
	case `"secret"`:
		return n, nil
	case `"old"`:
		return saver{n, save}, nil
	}
	return nil, fmt.Errorf("%w: log in again", connector.ErrLogin)
}

// Renew works for a login that lost its phone only.
func (example) Renew(_ context.Context, login json.RawMessage) (*connector.Pending, error) {
	if string(login) != `"no phone"` {
		return nil, fmt.Errorf("%w: log in again", connector.ErrLogin)
	}
	return connector.Done("secret", "+1")
}

// Forget fails for a login that has no files.
func (example) Forget(login json.RawMessage) error {
	if string(login) != `"secret"` {
		return errors.New("no files")
	}
	return nil
}

// saver gets a new token when it starts.
type saver struct {
	connector.Connector
	save func(json.RawMessage) error
}

func (s saver) Run(context.Context, connector.Sink) error {
	if err := s.save(json.RawMessage(`"new"`)); err != nil {
		return err
	}
	return errors.New("the end")
}

// The test program is also the bridge program.
func TestMain(m *testing.M) {
	if os.Getenv(DataVariable) != "" {
		if err := Serve(context.Background(), example{}, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func driver(t *testing.T) Driver {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Driver{Name: "whatsapp", Capabilities: caps, Program: program, Data: t.TempDir()}
}

func open(t *testing.T, d Driver, login string, save func(json.RawMessage) error) connector.Connector {
	t.Helper()
	c, err := d.Open(json.RawMessage(login), save)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestContract(t *testing.T) {
	t.Parallel()
	contracttest.Run(t, open(t, driver(t), `"secret"`, nil), "+33600000001")
}

// piped is the two sides of a bridge in this process.
type piped struct {
	*remote
	d connector.Driver
	t *testing.T
}

func (p piped) Run(ctx context.Context, sink connector.Sink) error {
	toBridge, fromHub := io.Pipe()
	toHub, fromBridge := io.Pipe()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, p.d, toBridge, fromBridge) }()
	hub := newPeer(fromHub, func(ctx context.Context, _ string, data json.RawMessage) (any, error) {
		return with(data, only(func(m message) error {
			e, err := decodeEvent(m)
			if err != nil {
				return err
			}
			return sink(ctx, e)
		}))
	})
	go func() { _ = hub.read(ctx, toHub) }()
	defer func() {
		_ = fromHub.Close()
		if err := <-served; err != nil && ctx.Err() == nil {
			p.t.Errorf("the program = %v", err)
		}
		_ = fromBridge.Close()
	}()
	if err := hub.call(ctx, "open", p.login, nil); err != nil {
		return err
	}
	if err := hub.call(ctx, "back", p.age, nil); err != nil {
		return err
	}
	p.set(hub)
	defer p.set(nil)
	return hub.call(ctx, "run", nil, nil)
}

func TestContractInOneProcess(t *testing.T) {
	t.Parallel()
	c := open(t, driver(t), `"secret"`, nil).(*remote)
	contracttest.Run(t, piped{c, example{}, t}, "+33600000001")
}

// plain is a network that cannot change a message.
type plain struct{ connector.Driver }

func (p plain) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	c, err := p.Driver.Open(login, save)
	return struct{ connector.Connector }{c}, err
}

func TestNoEditor(t *testing.T) {
	t.Parallel()
	c := piped{open(t, driver(t), `"secret"`, nil).(*remote), plain{example{}}, t}
	go func() { _ = c.Run(t.Context(), func(context.Context, connector.Event) error { return nil }) }()
	_, blocked := c.Blocked(t.Context())
	_, profile := c.Profile(t.Context())
	for _, err := range []error{
		c.Edit(t.Context(), connector.Edit{}), c.Delete(t.Context(), "x", "y"), c.SetTimer(t.Context(), "x", day), c.SetBlocked(t.Context(), "x", true),
		blocked, profile, c.SetProfile(t.Context(), connector.ProfileChange{}),
	} {
		if err == nil || err.Error() != connector.ErrUnsupported.Error() {
			t.Errorf("error = %v", err)
		}
	}
}

func TestLoginInOneProcess(t *testing.T) {
	t.Parallel()
	for phone, good := range map[string]bool{"": false, "now": true, "+33": true, "+44": false} {
		toBridge, fromHub := io.Pipe()
		toHub, fromBridge := io.Pipe()
		go func() { _ = Serve(t.Context(), example{}, toBridge, fromBridge) }()
		steps := 0
		hub := newPeer(fromHub, func(context.Context, string, json.RawMessage) (any, error) {
			if steps++; phone == "+44" {
				return nil, errors.New("the window closed")
			}
			return nil, nil
		})
		go func() { _ = hub.read(t.Context(), toHub) }()
		var done connector.Step
		err := hub.call(t.Context(), "login", map[string]string{"phone": phone}, &done)
		if (err == nil) != good || (good && string(done.Login) != `"secret"`) || (phone == "+33" && steps == 0) {
			t.Errorf("%q = %+v, %v after %d steps", phone, done, err, steps)
		}
		_ = fromHub.Close()
	}
}

func TestContractWithoutCapabilities(t *testing.T) {
	t.Parallel()
	d := driver(t)
	d.Capabilities = connector.Capabilities{Files: true, Replies: true}
	c := open(t, d, `"secret"`, nil)
	contracttest.Run(t, c, "+33600000001")
	_, find := c.(connector.Finder).FindNumber(t.Context(), "+33600000001")
	_, photo := c.(connector.Photographer).Photo(t.Context(), connector.PhotoRequest{Address: "+33600000001"})
	_, blocked := c.(connector.Blocker).Blocked(t.Context())
	_, profile := c.(connector.Profiler).Profile(t.Context())
	for _, err := range []error{
		photo, c.AnswerCall(t.Context(), "x"), c.EndCall(t.Context(), "x"), find, blocked, profile, c.(connector.Profiler).SetProfile(t.Context(), connector.ProfileChange{}),
		c.(connector.Blocker).SetBlocked(t.Context(), "x", true), c.(connector.TimerSetter).SetTimer(t.Context(), "x", day),
	} {
		if !errors.Is(err, connector.ErrUnsupported) {
			t.Errorf("error = %v", err)
		}
	}
}

func TestLoginSteps(t *testing.T) {
	t.Parallel()
	p, err := driver(t).Start(t.Context(), map[string]string{"phone": "+33"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var step connector.Step
	var seen []string
	for step.Kind != connector.StepDone {
		if step, err = p.Next(t.Context(), step); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, step.Text)
	}
	if step.Address != "+33" || string(step.Login) != `"secret"` || seen[0] != "code 0" {
		t.Errorf("step = %+v after %v", step, seen)
	}
	short, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if again, err := p.Next(short, step); err != nil || again.Kind != connector.StepDone {
		t.Errorf("the same step = %+v, %v", again, err)
	}
}

func TestLoginAsksForACode(t *testing.T) {
	t.Parallel()
	p, err := driver(t).Start(t.Context(), map[string]string{"phone": "code"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.Answer("1234"); err == nil {
		t.Error("an answer before the question works")
	}
	for _, code := range []string{"wrong", "1234"} {
		if step, err := p.Next(t.Context(), connector.Step{}); err != nil || step.Kind != connector.StepCode || step.Help != "the code" {
			t.Fatalf("step = %+v, %v", step, err)
		}
		if err := p.Answer(code); err != nil {
			t.Fatal(err)
		}
	}
	if step, err := p.Next(t.Context(), connector.Step{}); err != nil || step.Address != "+5" {
		t.Errorf("the last step = %+v, %v", step, err)
	}
}

func TestLoginProblems(t *testing.T) {
	t.Parallel()
	for phone, want := range map[string]string{"": "the phone number is missing", "crash": "stopped", "now": ""} {
		p, err := driver(t).Start(t.Context(), map[string]string{"phone": phone})
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Next(t.Context(), connector.Step{})
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: error = %v", phone, err)
		}
		if phone == "" && !errors.Is(err, connector.ErrLogin) {
			t.Errorf("the error lost its kind: %v", err)
		}
	}
}

func TestSaveAndRefusedLogin(t *testing.T) {
	t.Parallel()
	saved := ""
	c := open(t, driver(t), `"old"`, func(l json.RawMessage) error { saved = string(l); return nil })
	nothing := func(context.Context, connector.Event) error { return nil }
	if err := c.Run(t.Context(), nothing); err == nil || !strings.Contains(err.Error(), "the end") || saved != `"new"` {
		t.Errorf("error = %v, saved %s", err, saved)
	}
	// The next start uses the new login. The network refuses it.
	if err := c.Run(t.Context(), nothing); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("error = %v", err)
	}
	short, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := c.OpenDirect(short, "+33"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a call without a program = %v", err)
	}
}

func TestMissingProgram(t *testing.T) {
	t.Parallel()
	d := driver(t)
	if !d.Installed() || d.Network() != "whatsapp" || d.Form().Action != "" {
		t.Errorf("driver = %+v", d)
	}
	d.Program += "-nothing"
	if d.Installed() {
		t.Error("a missing program is installed")
	}
	if err := open(t, d, `"secret"`, nil).Run(t.Context(), nil); err == nil {
		t.Error("a missing program runs")
	}
}

func TestRenew(t *testing.T) {
	t.Parallel()
	renew := func(login string) (connector.Step, error) {
		p, err := driver(t).Renew(t.Context(), json.RawMessage(login))
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		return p.Next(t.Context(), connector.Step{})
	}
	if step, err := renew(`"no phone"`); err != nil || step.Kind != connector.StepDone || string(step.Login) != `"secret"` || step.Address != "+1" {
		t.Errorf("step = %+v, %v", step, err)
	}
	if _, err := renew(`"other"`); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a login that ended = %v", err)
	}
	s := &server{driver: struct{ connector.Driver }{example{}}}
	if _, err := s.handle(t.Context(), "renew", json.RawMessage(`"no phone"`)); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("a driver that needs all the values = %v", err)
	}
}

func TestForget(t *testing.T) {
	t.Parallel()
	d := driver(t)
	forget := func(login string) error { return open(t, d, login, nil).(connector.Forgetter).Forget(t.Context()) }
	if err := forget(`"other"`); err != nil {
		t.Errorf("a program without files starts: %v", err)
	}
	d.Forgets = true
	if err := forget(`"secret"`); err != nil {
		t.Error(err)
	}
	if err := forget(`"other"`); err == nil || err.Error() != "no files" {
		t.Errorf("error = %v", err)
	}
	s := &server{driver: struct{ connector.Driver }{example{}}}
	if _, err := s.handle(t.Context(), "forget", json.RawMessage(`"secret"`)); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("a driver without files = %v", err)
	}
}

func TestProtocolProblems(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := &server{driver: example{}}
	var out strings.Builder
	s.peer = newPeer(&out, s.handle)
	if _, err := s.handle(ctx, "send", nil); err == nil {
		t.Error("a call without a login works")
	}
	if _, err := s.handle(ctx, "open", json.RawMessage(`"secret"`)); err != nil {
		t.Fatal(err)
	}
	for method, data := range map[string]string{"nothing": "1", "send": "[", "login": "3"} {
		if _, err := s.handle(ctx, method, json.RawMessage(data)); err == nil {
			t.Errorf("%s %s works", method, data)
		}
	}
	if err := s.peer.read(ctx, strings.NewReader("no json\n")); err == nil {
		t.Error("a wrong line works")
	}
	if err := s.peer.call(ctx, "x", nil, nil); !errors.Is(err, errClosed) {
		t.Errorf("a call after the end = %v", err)
	}
	if _, err := decodeEvent(message{Type: "Nothing"}); err == nil {
		t.Error("an unknown event works")
	}
	if _, err := decodeEvent(message{Type: "Typing", Data: json.RawMessage("[")}); err == nil {
		t.Error("a wrong event works")
	}
}

func TestKnown(t *testing.T) {
	t.Parallel()
	programs, data := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(programs, "sms"), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	got := Known(programs, data)
	if len(got) != 1 || got[0].Network() != "sms" || got[0].Form().Action == "" || got[0].(Driver).Data != filepath.Join(data, "sms") {
		t.Errorf("known = %+v", got)
	}
	if !Capabilities("whatsapp").Replies || Capabilities("email").Files {
		t.Error("wrong capabilities")
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	d := driver(t)
	c := open(t, d, `"secret"`, nil).(*remote)
	c.ReadBack(time.Hour)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	connected := make(chan struct{})
	go func() {
		_ = piped{c, example{old: true}, t}.Run(ctx, func(_ context.Context, e connector.Event) error {
			if _, ok := e.(connector.Connected); ok {
				close(connected)
			}
			return nil
		})
	}()
	<-connected
	page, err := c.Older(ctx, "direct:+33", connector.Place{At: time.Now()})
	if err != nil || len(page.Events) != 3 || page.Next == nil || page.Events[2].(connector.MessageReceived).Body != "3" {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if page, err = c.Older(ctx, "direct:+33", *page.Next); err != nil || len(page.Events) != 1 || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	d.Capabilities.History = false
	none := open(t, d, `"secret"`, nil).(*remote)
	none.ReadBack(time.Hour)
	if _, err := none.Older(ctx, "x", connector.Place{}); !errors.Is(err, connector.ErrUnsupported) || none.age != 0 {
		t.Errorf("error = %v, age %v", err, none.age)
	}
	if _, err := older(ctx, saver{}, olderParams{}); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("a network without a history = %v", err)
	}
}
