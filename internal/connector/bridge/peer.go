// Package bridge connects the hub to a network that runs in a separate program.
// Some libraries have a license that this module cannot use, so they are in
// other programs. The two sides exchange lines of JSON on the standard input and
// output. Each side can call the other one.
package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/tomMoulard/tutti/internal/connector"
)

var errClosed = errors.New("the bridge stopped")

// line is a call, an answer, or the end of a call.
type line struct {
	ID     int             `json:"id"`
	Method string          `json:"method,omitempty"` // Only in a call.
	Cancel bool            `json:"cancel,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
	// Kind is "login" or "unsupported", for the errors of the contract.
	Kind string `json:"kind,omitempty"`
}

type handler func(ctx context.Context, method string, data json.RawMessage) (any, error)

// peer is one side of the connection.
type peer struct {
	handle handler
	writes sync.Mutex
	out    io.Writer

	mu      sync.Mutex
	last    int
	waiting map[int]chan line          // Our calls.
	running map[int]context.CancelFunc // The calls of the other side.
	closed  chan struct{}
}

func newPeer(out io.Writer, h handler) *peer {
	return &peer{handle: h, out: out, waiting: map[int]chan line{}, running: map[int]context.CancelFunc{}, closed: make(chan struct{})}
}

func (p *peer) write(l line) error {
	text, err := json.Marshal(l)
	if err != nil {
		return err
	}
	p.writes.Lock()
	defer p.writes.Unlock()
	_, err = p.out.Write(append(text, '\n'))
	return err
}

// read operates the connection until in ends.
func (p *peer) read(ctx context.Context, in io.Reader) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	defer close(p.closed)
	r := bufio.NewReader(in)
	for {
		text, err := r.ReadBytes('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var l line
		if err := json.Unmarshal(text, &l); err != nil {
			return fmt.Errorf("the bridge sent a line that is not valid: %w", err)
		}
		p.receive(ctx, l)
	}
}

func (p *peer) receive(ctx context.Context, l line) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case l.Cancel:
		if stop := p.running[l.ID]; stop != nil {
			stop()
		}
	case l.Method == "":
		if c := p.waiting[l.ID]; c != nil {
			delete(p.waiting, l.ID)
			c <- l // It has space for one line.
		}
	default:
		callCtx, stop := context.WithCancel(ctx)
		p.running[l.ID] = stop
		go func() {
			result, err := p.handle(callCtx, l.Method, l.Data)
			p.mu.Lock()
			delete(p.running, l.ID)
			p.mu.Unlock()
			stop()
			answer := line{ID: l.ID}
			if err != nil {
				answer.Error, answer.Kind = err.Error(), kindOf(err)
			} else if answer.Data, err = json.Marshal(result); err != nil {
				answer.Error = err.Error()
			}
			_ = p.write(answer) // If it fails, the connection ended.
		}()
	}
}

func kindOf(err error) string {
	switch {
	case errors.Is(err, connector.ErrLogin):
		return "login"
	case errors.Is(err, connector.ErrUnsupported):
		return "unsupported"
	}
	return ""
}

// remoteError has the text of the other side, and the error of the contract.
type remoteError struct {
	text string
	kind error
}

func (e remoteError) Error() string { return e.text }
func (e remoteError) Unwrap() error { return e.kind }

func (p *peer) call(ctx context.Context, method string, data, result any) error {
	text, err := json.Marshal(data)
	if err != nil {
		return err
	}
	c := make(chan line, 1)
	p.mu.Lock()
	p.last++
	id := p.last
	p.waiting[id] = c
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.waiting, id)
		p.mu.Unlock()
	}()
	if err := p.write(line{ID: id, Method: method, Data: text}); err != nil {
		return errClosed
	}
	select {
	case l := <-c:
		if l.Error != "" {
			return remoteError{l.Error, map[string]error{"login": connector.ErrLogin, "unsupported": connector.ErrUnsupported}[l.Kind]}
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(l.Data, result)
	case <-p.closed:
		return errClosed
	case <-ctx.Done():
		_ = p.write(line{ID: id, Cancel: true})
		return ctx.Err()
	}
}
