package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

// stopWait is the time that signal-cli gets to end. The hub gives five seconds
// to this program.
const stopWait = 4 * time.Second

// process is a signal-cli that speaks JSON-RPC on its input and output.
type process struct {
	in     io.WriteCloser
	writes sync.Mutex

	mu      sync.Mutex
	last    int
	waiting map[int]chan answer

	ended chan struct{} // Closed after the last line.
	err   error         // The reason. Read it after ended.
}

type request struct {
	Version string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type answer struct {
	ID     int             `json:"id"`
	Method string          `json:"method"` // Only in an event.
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *problem        `json:"error"`
}

// problem is an error of signal-cli.
type problem struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Response struct{ Results []sendResult } `json:"response"`
	} `json:"data"`
}

type sendResult struct {
	Type  string `json:"type"`
	Token string `json:"token"`
}

func (p *problem) Error() string {
	for _, r := range p.Data.Response.Results {
		switch {
		case r.Token != "":
			return "Signal asks for a proof that you are a person: send a message on the phone first"
		case r.Type == "UNREGISTERED_FAILURE":
			return "this person does not use Signal now"
		case r.Type == "RATE_LIMIT_FAILURE":
			return "Signal received too many messages from you: wait before you try again"
		case r.Type == "NETWORK_FAILURE":
			return "the message did not reach Signal"
		}
	}
	return "Signal: " + p.Message
}

// tail keeps the last errors of signal-cli.
type tail struct {
	mu   sync.Mutex
	text []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = append(t.text, p...)
	t.text = t.text[max(0, len(t.text)-4096):]
	return len(p), nil
}

// reason explains why signal-cli ended.
func (t *tail) reason() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := string(bytes.TrimSpace(t.text))
	switch {
	case strings.Contains(text, "is not registered"):
		return fmt.Errorf("%w: the phone removed this device, so link it again", connector.ErrLogin)
	case strings.Contains(text, "UnsupportedClassVersionError"), strings.Contains(text, "Java Runtime"), strings.Contains(text, "'java' command"):
		return errors.New("install Java 25 or newer for Signal, for example with \"brew install openjdk\", then start Tutti again")
	}
	return fmt.Errorf("signal-cli stopped: %s", text[strings.LastIndex(text, "\n")+1:])
}

// launch starts signal-cli. It gives each event to receive, and it stops when
// ctx ends.
func launch(ctx context.Context, program string, receive func(line []byte) error, args ...string) (*process, error) {
	if _, err := exec.LookPath(program); err != nil {
		return nil, errors.New("signal-cli is not installed: stop Tutti, then start it with \"make run\"")
	}
	ctx, stop := context.WithCancel(ctx)
	// Scrubbed logs have no number and no ID. A new phone of a person has a new
	// key. Without "always", signal-cli does not show the messages of this person.
	cmd := exec.CommandContext(ctx, program, append([]string{"--scrub-log", "--trust-new-identities", "always"}, args...)...) //nolint:gosec // The program is a part of Tutti.
	problems := &tail{}
	cmd.Stderr = problems
	cmd.WaitDelay = stopWait
	in, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		stop()
		return nil, err
	}
	// The end of its input tells signal-cli to stop. It then gives the events
	// that it has.
	cmd.Cancel = in.Close
	if err := cmd.Start(); err != nil {
		stop()
		return nil, err
	}
	p := &process{in: in, waiting: map[int]chan answer{}, ended: make(chan struct{})}
	go func() {
		defer stop()
		err := p.read(out, receive)
		stop()
		_ = cmd.Wait() // The text of the error says more than the exit code.
		if err == nil {
			err = problems.reason()
		}
		p.err = err
		close(p.ended)
	}()
	return p, nil
}

func (p *process) read(out io.Reader, receive func([]byte) error) error {
	r := bufio.NewReader(out)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return nil //nolint:nilerr // The end of the program is not an error here.
		}
		var a answer
		if err := json.Unmarshal(line, &a); err != nil {
			return fmt.Errorf("signal-cli wrote a line that is not valid: %w", err)
		}
		if a.Method == "receive" {
			if err := receive(a.Params); err != nil {
				return err
			}
			continue
		}
		p.mu.Lock()
		if c := p.waiting[a.ID]; c != nil {
			delete(p.waiting, a.ID)
			c <- a // It has space for one answer.
		}
		p.mu.Unlock()
	}
}

func (p *process) call(ctx context.Context, method string, params, result any) error {
	c := make(chan answer, 1)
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
	text, err := json.Marshal(request{"2.0", id, method, params})
	if err != nil {
		return err
	}
	p.writes.Lock()
	_, err = p.in.Write(append(text, '\n'))
	p.writes.Unlock()
	if err != nil {
		<-p.ended
		return p.err
	}
	select {
	case a := <-c:
		return a.decode(result)
	case <-p.ended:
		select {
		case a := <-c: // The answer was in the last lines.
			return a.decode(result)
		default:
			return p.err
		}
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a answer) decode(result any) error {
	if a.Error != nil {
		return a.Error
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(a.Result, result)
}
