// Package bluesky connects the direct messages of a Bluesky account, with the
// official API of the AT Protocol and an app password. The methods are the ones
// of github.com/bluesky-social/atproto at the commit 83c6d6cf (30 December 2026).
package bluesky

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	mainServer    = "https://bsky.social"
	exampleServer = "pds.example.com"
)

// appPassword is the form of each app password.
var appPassword = regexp.MustCompile(`^[a-z0-9]{4}(-[a-z0-9]{4}){3}$`)

// Driver logs in to Bluesky.
type Driver struct {
	// Dial limits the servers that the hub can reach. Nil permits all.
	Dial connector.Dial
}

var _ connector.Limiter = Driver{}

// Network implements connector.Driver.
func (Driver) Network() string { return "bluesky" }

// Limit implements connector.Limiter.
func (Driver) Limit(dial connector.Dial) connector.Driver { return Driver{Dial: dial} }

// Form implements connector.Driver.
func (Driver) Form() connector.Form {
	return connector.Form{
		Help: "In Bluesky, open Settings, then \"Privacy and security\", then \"App passwords\". Make a new one, and select \"Allow access to your direct messages\". " +
			"Tutti shows only your direct messages and your group chats, and not your posts. It sends texts and reactions, but no files.",
		Warning: "Bluesky permits this. The messages have no end-to-end encryption, so Bluesky can read them. " +
			"An app password can also write posts in your name, but Tutti never does. To stop the access, remove the app password in Bluesky.",
		Links: []connector.Link{{Label: "Open the app passwords", URL: "https://bsky.app/settings/app-passwords"}},
		Fields: []connector.Field{
			{Key: "handle", Label: "Your handle in Bluesky", Placeholder: "sam.bsky.social"},
			{Key: "password", Label: "App password", Placeholder: "xxxx-xxxx-xxxx-xxxx", Secret: true},
			{Key: "server", Label: "Address of your server", Placeholder: "Only if you do not use bsky.social", Optional: true},
		},
		Action: "Connect Bluesky",
	}
}

// Start implements connector.Driver.
func (d Driver) Start(ctx context.Context, values map[string]string) (*connector.Pending, error) {
	server, err := connector.CleanServer(cmp.Or(strings.TrimSpace(values["server"]), mainServer), exampleServer)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", connector.ErrLogin, err)
	}
	password := strings.TrimSpace(values["password"])
	if !appPassword.MatchString(password) {
		return nil, fmt.Errorf("%w: this is not an app password, which has four groups of four characters. Never give the password of your account", connector.ErrLogin)
	}
	c := d.open(Login{Server: server}, func(json.RawMessage) error { return nil })
	var s session
	err = c.send(ctx, request{
		method: http.MethodPost, server: server, name: "com.atproto.server.createSession",
		body: map[string]string{"identifier": strings.TrimPrefix(strings.TrimSpace(values["handle"]), "@"), "password": password},
	}, "", &s)
	if hasCode(err, "AuthenticationRequired") {
		return nil, fmt.Errorf("%w: the handle or the app password is wrong", connector.ErrLogin)
	}
	if err != nil {
		return nil, err
	}
	if s.DID == "" || s.Access == "" || s.Refresh == "" {
		return nil, errors.New("this server does not answer as Bluesky does")
	}
	c.login = Login{Server: server, Home: cmp.Or(s.home(), server), DID: s.DID, Handle: s.Handle, Access: s.Access, Refresh: s.Refresh}
	if _, err := c.log(ctx, ""); err != nil {
		return nil, err
	}
	return connector.Done(c.session(), s.DID)
}

// Open implements connector.Driver.
func (d Driver) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	var l Login
	if err := json.Unmarshal(login, &l); err != nil {
		return nil, err
	}
	return d.open(l, save), nil
}
