package connector

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"
)

// Form tells what a login needs. The client shows it, so a new network needs
// no new screen.
type Form struct {
	// Help is one or two sentences before the fields.
	Help string
	// Warning tells about a danger for the account. It can be empty.
	Warning string
	// Links are pages where the user gets the values.
	Links  []Link
	Fields []Field
	// Copy tells how to get the values from a browser. The client shows it only
	// where it cannot open the Window.
	Copy string
	// Window is the login page of the network, or nil.
	Window *Window
	// Action is the text of the button, for example "Show the QR code".
	Action string
	// Single is true when the user can have one account only.
	Single bool
	// Renew tells how a signed out account signs in again with its stored login.
	// It is empty when the Driver is not a Renewer.
	Renew string
}

// Window is the login page of a network. The apps of Tutti open it in a window
// of its own and take the cookies after the login, for the field
// RequestKey, as the headers of a request. So the user copies nothing
// and Tutti never sees the password. apps/apple/logins.txt limits what an app takes.
type Window struct {
	// Name is the name of the website, for the button.
	Name string
	// Start is the first address, and Site is the address whose cookies are the login.
	Start, Site string
	// Domains are the only websites that the window opens.
	Domains []string
	// Needed are the cookies of a complete login. Optional ones come too when they exist.
	Needed, Optional []string
	// Unfinished are the beginnings of the pages where the network still asks
	// something: a path as "/checkpoint/", or a host as "accounts.".
	Unfinished []string
}

// Link is a page to open in a browser.
type Link struct{ Label, URL string }

// RequestKey is the field for the headers of a browser that is logged in. Its value
// replaces all the other fields.
const RequestKey = "request"

// Field is one value that the user enters.
type Field struct {
	Key, Label, Placeholder string
	Secret, Optional        bool
}

// StepKind tells what the user must do now.
type StepKind string

// The steps of a login.
const (
	// StepScan shows Text as a QR code.
	StepScan StepKind = "scan"
	// StepOpen asks the user to open URL and to enter Text there.
	StepOpen StepKind = "open"
	// StepConfirm asks the user to select or enter Text on the phone.
	StepConfirm StepKind = "confirm"
	// StepCode asks the user for a code that the network sent. Help tells where it is.
	StepCode StepKind = "code"
	// StepDone has the complete login.
	StepDone StepKind = "done"
)

// Step is one step of a login.
type Step struct {
	Kind      StepKind
	Text, URL string
	// Help tells where the user does this. It can be empty.
	Help string
	// Login is the secret to store, and Address is the name of the account.
	Login   json.RawMessage
	Address string
}

// Driver logs in to one network.
type Driver interface {
	Network() string
	Form() Form
	// Start begins a login with the values of the form.
	Start(ctx context.Context, values map[string]string) (*Pending, error)
	// Open makes a connector from a stored login. The connector calls save when
	// the login changes, for example after the network gives a new token.
	Open(login json.RawMessage, save func(json.RawMessage) error) (Connector, error)
}

// Renewer is a Driver that can sign in again with a stored login, when the
// network ended only a part of it.
type Renewer interface {
	Driver
	Renew(ctx context.Context, login json.RawMessage) (*Pending, error)
}

// Forgetter is a connector that keeps files outside of its login, for example
// the keys of a device. The hub calls Forget after the user disconnects the
// account or logs in again, and after Run ended.
type Forgetter interface {
	Forget(ctx context.Context) error
}

const loginLife = 10 * time.Minute

// Pending is a login that waits for the user.
type Pending struct {
	cancel context.CancelFunc
	mu     sync.Mutex
	step   Step
	err    error
	change chan struct{}
	// answers has the code of the user after a StepCode.
	answers chan string
}

// Begin runs a login that needs more than one step. run calls show for each
// step, and returns the last one.
func Begin(run func(ctx context.Context, show func(Step)) (Step, error)) *Pending {
	return BeginAsking(func(ctx context.Context, ask Ask) (Step, error) {
		return run(ctx, func(s Step) { _, _ = ask(ctx, s) })
	})
}

// Ask shows a step. After a StepCode, it waits for the code of the user.
type Ask func(ctx context.Context, step Step) (code string, err error)

// BeginAsking is Begin for a login that can ask the user for a code.
func BeginAsking(run func(ctx context.Context, ask Ask) (Step, error)) *Pending {
	ctx, cancel := context.WithTimeout(context.Background(), loginLife)
	p := &Pending{cancel: cancel, change: make(chan struct{}), answers: make(chan string, 1)}
	go func() {
		defer cancel()
		step, err := run(ctx, p.ask)
		if errors.Is(err, context.DeadlineExceeded) {
			err = errors.New("the login took too long: start again")
		}
		p.set(step, err)
	}()
	return p
}

// Done returns a login that needs no more steps.
func Done(login any, address string) (*Pending, error) {
	text, err := json.Marshal(login)
	p := &Pending{cancel: func() {}, change: make(chan struct{})}
	p.set(Step{Kind: StepDone, Login: text, Address: address}, err)
	return p, err
}

func (p *Pending) ask(ctx context.Context, s Step) (string, error) {
	p.set(s, nil)
	if s.Kind != StepCode {
		return "", nil
	}
	select {
	case code := <-p.answers:
		return code, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// Answer gives the code that the present step asks for.
func (p *Pending) Answer(code string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.step.Kind != StepCode {
		return errors.New("the login does not ask for a code now")
	}
	p.step = Step{} // Until the next step, and it can be the same question again.
	p.answers <- code
	return nil
}

func (p *Pending) set(s Step, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.step, p.err = s, err
	close(p.change)
	p.change = make(chan struct{})
}

// Next returns the present step. If it is the same as last, Next waits for a
// change until ctx ends, and then returns it again.
func (p *Pending) Next(ctx context.Context, last Step) (Step, error) {
	for {
		p.mu.Lock()
		step, err, change := p.step, p.err, p.change
		p.mu.Unlock()
		if err != nil || (step.Kind != "" && (step.Kind != last.Kind || step.Text != last.Text)) {
			return step, err
		}
		select {
		case <-change:
		case <-ctx.Done():
			if step.Kind == "" {
				return step, errors.New("the network does not answer")
			}
			return step, nil
		}
	}
}

// Close stops the login.
func (p *Pending) Close() { p.cancel() }

// Dial opens a connection. It limits the servers that a connector can reach.
type Dial func(ctx context.Context, network, address string) (net.Conn, error)

// Exclusive is a Driver of a network that permits one connection for each
// account. The hub stops the account during a new login.
type Exclusive interface {
	Driver
	// Address returns the address of the account that Start would log in to, or
	// nothing when the values are not valid. The case of a letter is not
	// important.
	Address(values map[string]string) string
	// Continue returns the new login with what the stopped connector of the same
	// account remembers.
	Continue(login json.RawMessage, old Connector) (json.RawMessage, error)
}

// Limiter is a Driver that connects to a server that the user enters. A hub on
// the internet gives it a Dial that refuses the private addresses.
type Limiter interface {
	Driver
	// Limit returns a driver that opens each connection with dial.
	Limit(dial Dial) Driver
}
