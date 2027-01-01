package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

// DataVariable names the folder where a bridge can keep its files.
const DataVariable = "TUTTI_BRIDGE_DATA"

// Driver is a network in a separate program.
type Driver struct {
	Name         string
	Login        connector.Form
	Capabilities connector.Capabilities
	// Forgets tells that the program is a Forgetter: it removes the files of an
	// account when the user disconnects it.
	Forgets bool
	// Program is the path of the program, and Data is its folder.
	Program, Data string
}

var _ connector.Renewer = Driver{}

// Installed tells if the program exists.
func (d Driver) Installed() bool {
	info, err := os.Stat(d.Program)
	return err == nil && !info.IsDir()
}

// Network implements connector.Driver.
func (d Driver) Network() string { return d.Name }

// Form implements connector.Driver.
func (d Driver) Form() connector.Form { return d.Login }

// operate starts the program, and stops it when run returns.
func (d Driver) operate(ctx context.Context, h handler, run func(ctx context.Context, p *peer) error) error {
	if err := os.MkdirAll(d.Data, 0o700); err != nil {
		return err
	}
	program, err := filepath.Abs(d.Program)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(ctx, program) //nolint:gosec // The program is a part of Tutti.
	// The bridge gets no variable of the hub, because they can hold secrets.
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), DataVariable + "=" + d.Data}
	cmd.Stderr = os.Stderr
	cmd.WaitDelay = 5 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	// The end of its input tells the bridge to stop in the normal way.
	cmd.Cancel = in.Close
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("the bridge for %s does not start: %w", d.Name, err)
	}
	p := newPeer(in, h)
	read := make(chan error, 1)
	go func() { read <- p.read(ctx, out) }()
	err = run(ctx, p)
	stop()
	readErr := <-read
	waitErr := cmd.Wait()
	if errors.Is(err, errClosed) {
		return fmt.Errorf("the bridge for %s stopped: %w", d.Name, errors.Join(readErr, waitErr))
	}
	return err
}

// Start implements connector.Driver.
func (d Driver) Start(_ context.Context, values map[string]string) (*connector.Pending, error) {
	return d.begin("login", values), nil
}

// Renew implements connector.Renewer.
func (d Driver) Renew(_ context.Context, login json.RawMessage) (*connector.Pending, error) {
	return d.begin("renew", login), nil
}

// begin runs a login in the program, which gives each step.
func (d Driver) begin(method string, params any) *connector.Pending {
	return connector.BeginAsking(func(ctx context.Context, ask connector.Ask) (done connector.Step, err error) {
		err = d.operate(ctx, func(ctx context.Context, method string, data json.RawMessage) (any, error) {
			if method != "step" {
				return nil, fmt.Errorf("unknown method %q", method)
			}
			return with(data, func(s connector.Step) (string, error) { return ask(ctx, s) })
		}, func(ctx context.Context, p *peer) error { return p.call(ctx, method, params, &done) })
		return done, err
	})
}

// Open implements connector.Driver.
func (d Driver) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	return &remote{driver: d, login: login, save: save}, nil
}

// Forgetter is the driver of a program that keeps files for each login.
type Forgetter interface {
	Forget(login json.RawMessage) error
}

// remote is a connector in a separate program.
type remote struct {
	driver Driver
	save   func(json.RawMessage) error

	mu    sync.Mutex
	login json.RawMessage
	peer  *peer // Nil when the program does not run.
	age   time.Duration
}

func (r *remote) Network() string                      { return r.driver.Name }
func (r *remote) Capabilities() connector.Capabilities { return r.driver.Capabilities }

func (r *remote) set(p *peer) {
	r.mu.Lock()
	r.peer = p
	r.mu.Unlock()
}

func (r *remote) Run(ctx context.Context, sink connector.Sink) error {
	handle := func(ctx context.Context, method string, data json.RawMessage) (any, error) {
		switch method {
		case "event":
			return with(data, only(func(m message) error {
				e, err := decodeEvent(m)
				if err != nil {
					return err
				}
				return sink(ctx, e)
			}))
		case "save":
			r.mu.Lock()
			r.login = data
			r.mu.Unlock()
			return nil, r.save(data)
		}
		return nil, fmt.Errorf("unknown method %q", method)
	}
	return r.driver.operate(ctx, handle, func(ctx context.Context, p *peer) error {
		r.mu.Lock()
		login, age := r.login, r.age
		r.mu.Unlock()
		if err := p.call(ctx, "open", login, nil); err != nil {
			return err
		}
		if age > 0 {
			if err := p.call(ctx, "back", age, nil); err != nil {
				return err
			}
		}
		r.set(p)
		defer r.set(nil)
		return p.call(ctx, "run", nil, nil)
	})
}

// Forget implements connector.Forgetter.
func (r *remote) Forget(ctx context.Context) error {
	if !r.driver.Forgets {
		return nil
	}
	refuse := func(_ context.Context, method string, _ json.RawMessage) (any, error) {
		return nil, fmt.Errorf("unknown method %q", method)
	}
	r.mu.Lock()
	login := r.login
	r.mu.Unlock()
	return r.driver.operate(ctx, refuse, func(ctx context.Context, p *peer) error { return p.call(ctx, "forget", login, nil) })
}

func (r *remote) call(ctx context.Context, method string, params, result any) error {
	// Wait a short time, for example after a sleep of the computer.
	for range 100 {
		r.mu.Lock()
		p := r.peer
		r.mu.Unlock()
		if p != nil {
			return p.call(ctx, method, params, result)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return connector.NotSent(fmt.Errorf("%s is not connected now", r.driver.Name))
}

func (r *remote) OpenDirect(ctx context.Context, address string) (id string, err error) {
	err = r.call(ctx, "direct", address, &id)
	return id, err
}

// FindNumber implements connector.Finder.
func (r *remote) FindNumber(ctx context.Context, phone string) (c connector.Contact, err error) {
	if !r.driver.Capabilities.Numbers {
		return c, connector.ErrUnsupported
	}
	err = r.call(ctx, "find", phone, &c)
	return c, err
}

// ReadBack implements connector.Historian.
func (r *remote) ReadBack(age time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.driver.Capabilities.History {
		r.age = age
	}
}

// Older implements connector.Historian.
func (r *remote) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	if !r.driver.Capabilities.History {
		return connector.Page{}, connector.ErrUnsupported
	}
	var raw olderPage
	if err := r.call(ctx, "older", olderParams{conversationID, before}, &raw); err != nil {
		return connector.Page{}, err
	}
	out := connector.Page{Next: raw.Next}
	for _, m := range raw.Events {
		e, err := decodeEvent(m)
		if err != nil {
			return connector.Page{}, err
		}
		out.Events = append(out.Events, e)
	}
	return out, nil
}

// ChangeGroup implements connector.GroupEditor.
func (r *remote) ChangeGroup(ctx context.Context, c connector.GroupChange) error {
	if !r.driver.Capabilities.Permits(c) {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "change", c, nil)
}

// Photo implements connector.Photographer.
func (r *remote) Photo(ctx context.Context, x connector.PhotoRequest) (p connector.Photo, err error) {
	if !r.driver.Capabilities.Photos {
		return p, connector.ErrUnsupported
	}
	err = r.call(ctx, "photo", x, &p)
	return p, err
}

// SetTimer implements connector.TimerSetter.
func (r *remote) SetTimer(ctx context.Context, conversationID string, timer time.Duration) error {
	if len(r.driver.Capabilities.Timers) == 0 {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "timer", timerParams{conversationID, timer}, nil)
}

// SetBlocked implements connector.Blocker.
func (r *remote) SetBlocked(ctx context.Context, address string, blocked bool) error {
	if !r.driver.Capabilities.Block {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "block", blockParams{address, blocked}, nil)
}

// Blocked implements connector.Blocker.
func (r *remote) Blocked(ctx context.Context) (list []connector.Contact, err error) {
	if !r.driver.Capabilities.Block {
		return nil, connector.ErrUnsupported
	}
	err = r.call(ctx, "blocked", nil, &list)
	return list, err
}

// Profile implements connector.Profiler.
func (r *remote) Profile(ctx context.Context) (p connector.Profile, err error) {
	if !r.driver.Capabilities.Profile {
		return p, connector.ErrUnsupported
	}
	err = r.call(ctx, "profile", nil, &p)
	return p, err
}

// SetProfile implements connector.Profiler.
func (r *remote) SetProfile(ctx context.Context, c connector.ProfileChange) error {
	if !r.driver.Capabilities.Profile {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "setProfile", c, nil)
}

func (r *remote) Send(ctx context.Context, m connector.Outgoing) (id string, err error) {
	err = r.call(ctx, "send", m, &id)
	return id, err
}

func (r *remote) React(ctx context.Context, x connector.Reaction) error {
	if !r.driver.Capabilities.Reactions {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "react", x, nil)
}

// AnswerCard implements connector.Answerer.
func (r *remote) AnswerCard(ctx context.Context, a connector.Answer) error {
	if !r.driver.Capabilities.Shows(&a.Card) {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "answerCard", a, nil)
}

// Edit implements connector.Editor.
func (r *remote) Edit(ctx context.Context, e connector.Edit) error {
	if r.driver.Capabilities.EditFor == 0 {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "edit", e, nil)
}

// Delete implements connector.Editor.
func (r *remote) Delete(ctx context.Context, conversationID, externalID string) error {
	if r.driver.Capabilities.DeleteFor == 0 {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "delete", messageParams{conversationID, externalID}, nil)
}

func (r *remote) MarkRead(ctx context.Context, conversationID, externalID string) error {
	if !r.driver.Capabilities.Receipts {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "read", messageParams{conversationID, externalID}, nil)
}

func (r *remote) Typing(ctx context.Context, conversationID string) error {
	if !r.driver.Capabilities.Typing {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "typing", conversationID, nil)
}

func (r *remote) Download(ctx context.Context, place string) (data []byte, err error) {
	err = r.call(ctx, "download", place, &data)
	return data, err
}

func (r *remote) CreateGroup(ctx context.Context, title string, addresses []string) (id string, err error) {
	if !r.driver.Capabilities.Groups {
		return "", connector.ErrUnsupported
	}
	err = r.call(ctx, "group", groupParams{title, addresses}, &id)
	return id, err
}

func (r *remote) PlaceCall(ctx context.Context, callID, address string) error {
	if !r.driver.Capabilities.Calls {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "place", callParams{callID, address}, nil)
}

func (r *remote) AnswerCall(ctx context.Context, callID string) error {
	if !r.driver.Capabilities.Calls {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "answer", callID, nil)
}

func (r *remote) EndCall(ctx context.Context, callID string) error {
	if !r.driver.Capabilities.Calls {
		return connector.ErrUnsupported
	}
	return r.call(ctx, "end", callID, nil)
}
