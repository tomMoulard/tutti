// Package zulip connects a Zulip account of a person, with the official API and
// the API key of the person. The messages leave in the name of the person.
package zulip

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"strings"

	"github.com/tomMoulard/tutti/internal/connector"
)

// Login is what the user enters to connect an account.
type Login struct {
	// Server is the address of the Zulip server, without a path at its end.
	Server string `json:"server"`
	Email  string `json:"email"`
	Key    string `json:"key"`
}

// Driver logs in to Zulip.
type Driver struct {
	// Dial limits the servers that the hub can reach. Nil permits all.
	Dial connector.Dial
}

var _ connector.Limiter = Driver{}

// Network implements connector.Driver.
func (Driver) Network() string { return "zulip" }

// Limit implements connector.Limiter.
func (Driver) Limit(dial connector.Dial) connector.Driver { return Driver{Dial: dial} }

// Form implements connector.Driver.
func (Driver) Form() connector.Form {
	return connector.Form{
		Help: "In Zulip, open your personal settings, then \"Account & privacy\". Select \"Show/change your API key\", enter your password, and copy the key. " +
			"Your email address is on the same page.",
		Warning: "The key opens your complete Zulip account. If you make a new key in Zulip, connect the account again.",
		Links:   []connector.Link{{Label: "About the API key", URL: "https://zulip.com/api/api-keys"}},
		Fields: []connector.Field{
			{Key: "server", Label: "Address of your Zulip", Placeholder: "example.zulipchat.com"},
			{Key: "email", Label: "Your email address in Zulip", Placeholder: "me@example.com"},
			{Key: "key", Label: "API key", Secret: true},
		},
		Action: "Connect Zulip",
	}
}

// cleanServer returns the address of a server. Only a server on this computer
// can work without encryption, because each request has the key.
func cleanServer(text string) (string, error) {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Host, " @") {
		return "", errors.New("the address of the server is not valid: use an address such as example.zulipchat.com")
	}
	local := false
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		local = ip.IsLoopback()
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", errors.New("the address of the server must start with https://")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// Start implements connector.Driver.
func (d Driver) Start(ctx context.Context, values map[string]string) (*connector.Pending, error) {
	server, err := cleanServer(values["server"])
	if err != nil {
		return nil, fmt.Errorf("%w: %w", connector.ErrLogin, err)
	}
	l := Login{Server: server, Email: strings.TrimSpace(values["email"]), Key: strings.TrimSpace(values["key"])}
	if a, err := mail.ParseAddress(l.Email); err != nil || a.Address != l.Email {
		return nil, fmt.Errorf("%w: this is not an email address", connector.ErrLogin)
	}
	c := d.open(l)
	var me user
	if err := c.read(ctx, "users/me", nil, &me); err != nil {
		return nil, err
	}
	if me.ID == 0 {
		return nil, errors.New("this server does not answer as Zulip does")
	}
	return connector.Done(l, l.Email+" at "+c.host)
}

// Open implements connector.Driver.
func (d Driver) Open(login json.RawMessage, _ func(json.RawMessage) error) (connector.Connector, error) {
	var l Login
	if err := json.Unmarshal(login, &l); err != nil {
		return nil, err
	}
	return d.open(l), nil
}
