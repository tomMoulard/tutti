// Command x connects Tutti to the direct messages of X.
//
// It uses the session of the website. X encrypts its new chats, and their keys
// need the passcode of the owner. Tutti never asks for a passcode, so it reads
// only the other chats, and tells that an encrypted message is there.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/cookies"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	if err := bridge.Serve(context.Background(), driver{http.DefaultTransport}, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "x:", err)
		os.Exit(1)
	}
}

// driver uses a normal connection. The library imitates the encrypted
// connection of Chrome, to hide that it is not a browser. Tutti does not hide.
type driver struct{ transport http.RoundTripper }

func (driver) Network() string      { return "x" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

// needed are the cookies of a session of X. The last one has the ID of the owner.
var needed = []cookies.XCookieName{cookies.XAuthToken, cookies.XCt0, cookies.XTwid}

// cookiesOf accepts the values with the quotes that a browser shows.
func cookiesOf(fields map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range needed {
		value := strings.Trim(strings.TrimSpace(fields[string(name)]), `"`)
		if value == "" || strings.ContainsAny(value, "; \t\r\n\"") {
			return nil, fmt.Errorf("copy only the value of the cookie %s", name)
		}
		out[string(name)] = value
	}
	return out, nil
}

// Start implements connector.Driver. It asks X for the name of the account.
func (d driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	jar, err := cookiesOf(fields)
	if err != nil {
		return nil, err
	}
	client := d.client(jar)
	if _, err := strconv.ParseUint(client.GetCurrentUserID(), 10, 64); err != nil {
		return nil, errors.New("the cookie twid has the number of your account, for example u%3D0123456789: copy it again")
	}
	return connector.Begin(func(ctx context.Context, _ func(connector.Step)) (connector.Step, error) {
		me, err := client.GetCurrentUserProfile(ctx)
		if err != nil {
			return connector.Step{}, explain(err)
		}
		text, err := json.Marshal(client.GetCookies())
		return connector.Step{Kind: connector.StepDone, Login: text, Address: "@" + me.ScreenName}, err
	}), nil
}

func (d driver) Open(data json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	var jar map[string]string
	if err := json.Unmarshal(data, &jar); err != nil {
		return nil, err
	}
	return newConnector(d.client(jar), save), nil
}

func (d driver) client(jar map[string]string) *twittermeow.Client {
	c := twittermeow.NewClient(cookies.NewCookies(jar), nil, zerolog.Nop())
	c.HTTP.Transport = d.transport
	return c
}

var (
	errLost      = errors.New("no answer tells if the message left: look at X before you send it again")
	errUnknown   = errors.New("X does not tell if this chat is encrypted, so Tutti did not send this")                                                   //nolint:staticcheck // X is a name.
	errEncrypted = errors.New("X encrypts this chat, and its keys need your passcode. Tutti does not ask for it, so write this message in the app of X") //nolint:staticcheck // X is a name.
)

// explain tells the user what to do after an error.
func explain(err error) error {
	switch {
	case errors.Is(err, twittermeow.ErrAccountTemporarilyLocked) || errors.Is(err, twittermeow.ErrAccountSuspended):
		return fmt.Errorf("%w: X locked this account. Open x.com and do what it asks, then copy the cookies again", connector.ErrLogin)
	case errors.Is(err, twittermeow.ErrNotActive):
		return errors.New("X accepts only encrypted messages for this account, and Tutti cannot write them: use the app of X") //nolint:staticcheck // X is a name.
	case twittermeow.IsAuthError(err) || errors.Is(err, twittermeow.ErrCSRFMismatch):
		return fmt.Errorf("%w: X closed the session, so copy the cookies again", connector.ErrLogin)
	case errors.Is(err, twittermeow.ErrRatelimitExceeded):
		return errors.New("X refuses more requests for now: wait 15 minutes") //nolint:staticcheck // X is a name.
	}
	return err
}
