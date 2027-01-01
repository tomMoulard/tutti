// Command linkedin connects Tutti to the messages of LinkedIn, with the password
// of the user or the session of the browser.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"go.mau.fi/mautrix-linkedin/pkg/linkedingo"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	if err := bridge.Serve(context.Background(), driver{}, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "linkedin:", err)
		os.Exit(1)
	}
}

type driver struct{}

func (driver) Network() string      { return "linkedin" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

type login struct {
	session

	Me string // The ID of the profile.
}

func newClient(l login, h linkedingo.Handlers) site {
	c := linkedingo.NewClient(context.Background(), linkedingo.NewURN("urn:li:fs_miniProfile:"+l.Me), l.Cookies, l.Page, l.Track, "", h)
	c.SetBrowserHeaders(l.Browser)
	return c
}

func (driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	if fields["request"] == "" {
		return signIn(newDoor(), fields["email"], fields["password"])
	}
	now, err := readSession(fields["request"])
	if err != nil {
		return nil, err
	}
	return connector.Begin(func(ctx context.Context, _ func(connector.Step)) (connector.Step, error) {
		return connect(ctx, now, newClient(login{session: now}, linkedingo.Handlers{}))
	}), nil
}

func signIn(d door, address, password string) (*connector.Pending, error) {
	if address == "" || password == "" {
		return nil, errors.New("enter your email address and your password")
	}
	return connector.BeginAsking(func(ctx context.Context, ask connector.Ask) (connector.Step, error) {
		now, err := d.enter(ctx, address, password, ask)
		if err != nil {
			return connector.Step{}, err
		}
		return connect(ctx, now, newClient(login{session: now}, linkedingo.Handlers{}))
	}), nil
}

func connect(ctx context.Context, now session, s site) (connector.Step, error) {
	p, err := s.GetCurrentUserProfile(ctx)
	if err != nil {
		return connector.Step{}, fmt.Errorf("LinkedIn refused the session: %w", err)
	}
	me := p.MiniProfile
	if me.EntityURN.ID() == "" {
		return connector.Step{}, errors.New("LinkedIn does not tell who you are: log in again")
	}
	text, err := json.Marshal(login{session: now, Me: me.EntityURN.ID()})
	return connector.Step{Kind: connector.StepDone, Login: text, Address: strings.TrimSpace(me.FirstName + " " + me.LastName)}, err
}

func (driver) Open(data json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	var l login
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, err
	}
	if l.Me == "" || l.Cookies == nil {
		return nil, fmt.Errorf("%w: connect LinkedIn again", connector.ErrLogin)
	}
	last := string(data)
	c := newConnector(l.Me, func(h linkedingo.Handlers) site { return newClient(l, h) })
	c.save = func() error { // LinkedIn changes some cookies.
		text, err := json.Marshal(l)
		if err != nil || string(text) == last {
			return err
		}
		last = string(text)
		return save(text)
	}
	return c, nil
}
