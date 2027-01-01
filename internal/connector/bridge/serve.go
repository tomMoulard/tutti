package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

// The parameters of the calls that have more than one value.
type (
	messageParams struct{ ConversationID, ExternalID string }
	groupParams   struct {
		Title     string
		Addresses []string
	}
	callParams  struct{ CallID, Address string }
	timerParams struct {
		ConversationID string
		Timer          time.Duration
	}
	blockParams struct {
		Address string
		Blocked bool
	}
	olderParams struct {
		ConversationID string
		Before         connector.Place
	}
	olderPage struct {
		Events []message
		Next   *connector.Place
	}
)

// server is the side of the program that has the network.
type server struct {
	driver connector.Driver
	peer   *peer
	mu     sync.Mutex
	c      connector.Connector
}

// Serve operates a network for the hub, until the hub closes in.
func Serve(ctx context.Context, d connector.Driver, in io.Reader, out io.Writer) error {
	s := &server{driver: d}
	s.peer = newPeer(out, s.handle)
	return s.peer.read(ctx, in)
}

func decode[T any](data json.RawMessage) (T, error) {
	var v T
	err := json.Unmarshal(data, &v)
	return v, err
}

// with reads the parameters of a call, then runs it.
func with[P, R any](data json.RawMessage, run func(P) (R, error)) (any, error) {
	p, err := decode[P](data)
	if err != nil {
		return nil, err
	}
	return run(p)
}

func only[P any](run func(P) error) func(P) (any, error) {
	return func(p P) (any, error) { return nil, run(p) }
}

func (s *server) handle(ctx context.Context, method string, data json.RawMessage) (any, error) {
	switch method {
	case "login":
		return with(data, func(values map[string]string) (connector.Step, error) {
			p, err := s.driver.Start(ctx, values)
			return s.follow(ctx, p, err)
		})
	case "renew":
		r, ok := s.driver.(connector.Renewer)
		if !ok {
			return nil, connector.ErrUnsupported
		}
		p, err := r.Renew(ctx, data)
		return s.follow(ctx, p, err)
	case "open":
		// The connector saves long after this call ends.
		saveCtx := context.WithoutCancel(ctx)
		c, err := s.driver.Open(data, func(login json.RawMessage) error { return s.peer.call(saveCtx, "save", login, nil) })
		s.mu.Lock()
		s.c = c
		s.mu.Unlock()
		return nil, err
	case "forget":
		if f, ok := s.driver.(Forgetter); ok {
			return nil, f.Forget(data)
		}
		return nil, connector.ErrUnsupported
	}
	s.mu.Lock()
	c := s.c
	s.mu.Unlock()
	if c == nil {
		return nil, errors.New("the bridge has no login")
	}
	switch method {
	case "run":
		return nil, c.Run(ctx, func(ctx context.Context, e connector.Event) error {
			m, err := encodeEvent(e)
			if err != nil {
				return err
			}
			return s.peer.call(ctx, "event", m, nil)
		})
	case "direct":
		return with(data, func(address string) (string, error) { return c.OpenDirect(ctx, address) })
	case "find":
		f, ok := c.(connector.Finder)
		if !ok {
			return nil, connector.ErrUnsupported
		}
		return with(data, func(phone string) (connector.Contact, error) { return f.FindNumber(ctx, phone) })
	case "back":
		return with(data, only(func(age time.Duration) error {
			if x, ok := c.(connector.Historian); ok {
				x.ReadBack(age)
			}
			return nil
		}))
	case "older":
		return with(data, func(p olderParams) (olderPage, error) { return older(ctx, c, p) })
	case "photo":
		f, ok := c.(connector.Photographer)
		if !ok {
			return nil, connector.ErrUnsupported
		}
		return with(data, func(r connector.PhotoRequest) (connector.Photo, error) { return f.Photo(ctx, r) })
	case "timer":
		x, ok := c.(connector.TimerSetter)
		if !ok {
			return nil, connector.ErrUnsupported
		}
		return with(data, only(func(p timerParams) error { return x.SetTimer(ctx, p.ConversationID, p.Timer) }))
	case "block", "blocked":
		x, ok := c.(connector.Blocker)
		switch {
		case !ok:
			return nil, connector.ErrUnsupported
		case method == "block":
			return with(data, only(func(p blockParams) error { return x.SetBlocked(ctx, p.Address, p.Blocked) }))
		}
		return x.Blocked(ctx)
	case "profile", "setProfile":
		x, ok := c.(connector.Profiler)
		switch {
		case !ok:
			return nil, connector.ErrUnsupported
		case method == "profile":
			return x.Profile(ctx)
		}
		return with(data, only(func(p connector.ProfileChange) error { return x.SetProfile(ctx, p) }))
	case "send":
		return with(data, func(m connector.Outgoing) (string, error) { return c.Send(ctx, m) })
	case "react":
		return with(data, only(func(r connector.Reaction) error { return c.React(ctx, r) }))
	case "answerCard":
		x, ok := c.(connector.Answerer)
		if !ok {
			return nil, connector.ErrUnsupported
		}
		return with(data, only(func(a connector.Answer) error { return x.AnswerCard(ctx, a) }))
	case "edit", "delete":
		editor, ok := c.(connector.Editor)
		switch {
		case !ok:
			return nil, connector.ErrUnsupported
		case method == "edit":
			return with(data, only(func(e connector.Edit) error { return editor.Edit(ctx, e) }))
		}
		return with(data, only(func(p messageParams) error { return editor.Delete(ctx, p.ConversationID, p.ExternalID) }))
	case "read":
		return with(data, only(func(p messageParams) error { return c.MarkRead(ctx, p.ConversationID, p.ExternalID) }))
	case "typing":
		return with(data, only(func(id string) error { return c.Typing(ctx, id) }))
	case "download":
		return with(data, func(remote string) ([]byte, error) { return c.Download(ctx, remote) })
	case "group":
		return with(data, func(p groupParams) (string, error) { return c.CreateGroup(ctx, p.Title, p.Addresses) })
	case "change":
		f, ok := c.(connector.GroupEditor)
		if !ok {
			return nil, connector.ErrUnsupported
		}
		return with(data, only(func(g connector.GroupChange) error { return f.ChangeGroup(ctx, g) }))
	case "place":
		return with(data, only(func(p callParams) error { return c.PlaceCall(ctx, p.CallID, p.Address) }))
	case "answer":
		return with(data, only(func(id string) error { return c.AnswerCall(ctx, id) }))
	case "end":
		return with(data, only(func(id string) error { return c.EndCall(ctx, id) }))
	}
	return nil, fmt.Errorf("unknown method %q", method)
}

func older(ctx context.Context, c connector.Connector, p olderParams) (out olderPage, err error) {
	x, ok := c.(connector.Historian)
	if !ok {
		return out, connector.ErrUnsupported
	}
	page, err := x.Older(ctx, p.ConversationID, p.Before)
	if err != nil {
		return out, err
	}
	out.Next = page.Next
	for _, e := range page.Events {
		m, err := encodeEvent(e)
		if err != nil {
			return out, err
		}
		out.Events = append(out.Events, m)
	}
	return out, nil
}

// follow gives each step of a login to the hub, and returns the last one.
func (s *server) follow(ctx context.Context, p *connector.Pending, err error) (connector.Step, error) {
	var step connector.Step
	if err != nil {
		return step, err
	}
	defer p.Close()
	for {
		next, err := p.Next(ctx, step)
		if err != nil || next.Kind == connector.StepDone {
			return next, err
		}
		if ctx.Err() != nil {
			return next, ctx.Err()
		}
		step = next
		var code string
		if err := s.peer.call(ctx, "step", step, &code); err != nil {
			return step, err
		}
		if step.Kind == connector.StepCode {
			if err := p.Answer(code); err != nil {
				return step, err
			}
			step = connector.Step{}
		}
	}
}
