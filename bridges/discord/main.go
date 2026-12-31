// Command discord connects Tutti to Discord, with the session of the browser of
// the user.
//
// Discord has an official API for bots only, and a bot cannot read the direct
// messages of a person. Thus Tutti speaks the protocol of the website.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/tomMoulard/tutti/bridges/internal/curl"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	if err := bridge.Serve(context.Background(), driver{http.DefaultTransport}, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "discord:", err)
		os.Exit(1)
	}
}

type driver struct{ web http.RoundTripper }

func (driver) Network() string      { return "discord" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

// session is what Tutti takes from the browser.
type session struct {
	Token   string
	Browser string // The User-Agent.
	// Program describes the browser to Discord, as base64. Each request of the
	// website has it.
	Program string
}

type login struct {
	session

	Me string // The ID of the account.
}

// fromForm reads the request that a browser copied as a command.
func fromForm(request string) (session, error) {
	h, ok := curl.Read(request, host)
	if !ok {
		return session{}, errors.New("copy a request to discord.com with \"Copy as cURL\", and paste all of it")
	}
	s := session{Token: h.Get("Authorization"), Browser: h.Get("User-Agent"), Program: h.Get("X-Super-Properties")}
	if s.Token == "" {
		return session{}, errors.New("this request has no session: open a chat on discord.com, and copy the request with the name \"messages\"")
	}
	if text, err := base64.StdEncoding.DecodeString(s.Program); err != nil || !json.Valid(text) {
		return session{}, errors.New("this request does not describe the browser: copy the request with the name \"messages\"")
	}
	return s, nil
}

// Start implements connector.Driver. It asks Discord whose session it is.
func (d driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	s, err := fromForm(fields["request"])
	if err != nil {
		return nil, err
	}
	return connector.Begin(func(ctx context.Context, _ func(connector.Step)) (connector.Step, error) {
		var me user
		if err := newClient(s, d.web).call(ctx, http.MethodGet, "/users/@me", nil, &me); err != nil {
			return connector.Step{}, err
		}
		text, err := json.Marshal(login{s, me.ID})
		return connector.Step{Kind: connector.StepDone, Login: text, Address: me.Username}, err
	}), nil
}

// Open implements connector.Driver.
func (d driver) Open(data json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	var l login
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, err
	}
	if l.Me == "" || l.Token == "" {
		return nil, fmt.Errorf("%w: connect Discord again", connector.ErrLogin)
	}
	return newConnector(l.Me, newClient(l.session, d.web), func(s session) error {
		text, err := json.Marshal(login{s, l.Me})
		if err != nil {
			return err
		}
		return save(text)
	}), nil
}
