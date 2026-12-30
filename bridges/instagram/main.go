// Command instagram connects Tutti to the direct messages of Instagram, with
// the session of the browser of the user.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"

	"github.com/tomMoulard/tutti/bridges/internal/meta"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	if err := bridge.Serve(context.Background(), driver{}, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "instagram:", err)
		os.Exit(1)
	}
}

type driver struct{}

func (driver) Network() string      { return "instagram" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

type login struct {
	Me      int64 // The ID of the owner in the messages.
	Cookies *cookies.Cookies
}

func (driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	jar, err := readCookies(fields)
	if err != nil {
		return nil, err
	}
	return connector.Begin(func(ctx context.Context, _ func(connector.Step)) (connector.Step, error) {
		return connect(ctx, jar, newClient(jar, nil, meta.Transport()))
	}), nil
}

func readCookies(fields map[string]string) (*cookies.Cookies, error) {
	jar, err := meta.ReadCookies(types.Instagram, fields, append(cookies.IGRequiredCookies, cookies.IGCookieMachineID, cookies.IGCookieDeviceID)...)
	if err == nil && len(jar.GetMissingCookieNames()) > 0 {
		err = errors.New("give the cookies sessionid, csrftoken, and ds_user_id")
	}
	return jar, err
}

func connect(ctx context.Context, jar *cookies.Cookies, s site) (connector.Step, error) {
	viewer, _, err := s.LoadIndex(ctx)
	if err != nil {
		return connector.Step{}, explain(err)
	}
	me := s.GetOwnFBID()
	if me == 0 {
		return connector.Step{}, errors.New("the page of Instagram does not tell who you are: copy the cookies again")
	}
	text, err := json.Marshal(login{me, jar})
	return connector.Step{Kind: connector.StepDone, Login: text, Address: "@" + viewer.GetUsername()}, err
}

func (driver) Open(data json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	l := login{Cookies: &cookies.Cookies{Platform: types.Instagram}}
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, err
	}
	if l.Me == 0 || !l.Cookies.IsLoggedIn() {
		return nil, fmt.Errorf("%w: give the cookies again", connector.ErrLogin)
	}
	c := newConnector(l.Me, func(h handler) site { return newClient(l.Cookies, h, meta.Transport()) })
	c.save = meta.Saver(l, string(data), save)
	return c, nil
}
