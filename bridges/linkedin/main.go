// Command linkedin connects Tutti to the messages of LinkedIn, with the session
// of the browser of the user.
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
	Me      string // The ID of the profile.
	Cookies *linkedingo.StringCookieJar
}

func newClient(l login, h linkedingo.Handlers) site {
	return linkedingo.NewClient(context.Background(), linkedingo.NewURN("urn:li:fs_miniProfile:"+l.Me), l.Cookies, "", "", "", h)
}

func (driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	jar, err := cookies(fields)
	if err != nil {
		return nil, err
	}
	return connector.Begin(func(ctx context.Context, _ func(connector.Step)) (connector.Step, error) {
		return connect(ctx, jar, newClient(login{Cookies: jar}, linkedingo.Handlers{}))
	}), nil
}

// cookies accepts the values with the quotes that a browser shows.
func cookies(fields map[string]string) (*linkedingo.StringCookieJar, error) {
	clean := func(key string) string { return strings.Trim(strings.TrimSpace(fields[key]), `"`) }
	session, token := clean("li_at"), clean("jsessionid")
	if session == "" || token == "" {
		return nil, errors.New("give the two cookies")
	}
	if strings.ContainsAny(session+token, "; \t\r\n\"") {
		return nil, errors.New("copy only the value of each cookie")
	}
	return linkedingo.NewJarFromCookieHeader(fmt.Sprintf(`li_at=%s; JSESSIONID="%s"`, session, token))
}

func connect(ctx context.Context, jar *linkedingo.StringCookieJar, s site) (connector.Step, error) {
	p, err := s.GetCurrentUserProfile(ctx)
	if err != nil {
		return connector.Step{}, fmt.Errorf("LinkedIn refused the cookies: %w", err)
	}
	me := p.MiniProfile
	if me.EntityURN.ID() == "" {
		return connector.Step{}, errors.New("LinkedIn does not tell who you are: copy the cookies again")
	}
	text, err := json.Marshal(login{me.EntityURN.ID(), jar})
	return connector.Step{Kind: connector.StepDone, Login: text, Address: strings.TrimSpace(me.FirstName + " " + me.LastName)}, err
}

func (driver) Open(data json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	var l login
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, err
	}
	if l.Me == "" || l.Cookies == nil {
		return nil, fmt.Errorf("%w: give the cookies again", connector.ErrLogin)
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
