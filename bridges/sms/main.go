// Command sms connects Tutti to the Google Messages app of an Android phone.
// The phone sends and receives the messages.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/util/exhttp"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	if err := bridge.Serve(context.Background(), driver{}, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "sms:", err)
		os.Exit(1)
	}
}

type driver struct{}

var _ connector.Renewer = driver{}

func (driver) Network() string      { return "sms" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

// settings are variable, so that a test never speaks to Google.
var settings = exhttp.SensibleClientSettings

func newClient(auth *libgm.AuthData) *libgm.Client {
	return libgm.NewClient(auth, nil, zerolog.Nop(), settings)
}

// Start pairs with the Google account of a copied request.
func (driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	cookies, err := cookiesOf(fields["request"])
	if err != nil {
		return nil, err
	}
	auth := libgm.NewAuthData()
	auth.SetCookies(cookies)
	return startGoogle(auth), nil
}

// Renew implements connector.Renewer. It pairs again with the same Google
// session, for example after the phone removed this device.
func (driver) Renew(_ context.Context, login json.RawMessage) (*connector.Pending, error) {
	old := libgm.NewAuthData()
	if err := json.Unmarshal(login, old); err != nil {
		return nil, err
	}
	if len(old.Cookies) == 0 { // An older login with a QR code.
		return nil, errors.New("Tutti has no Google session of this phone: copy a request") //nolint:staticcheck // Tutti is a name.
	}
	return startGoogle(old.CopyForRepair()), nil
}

func (driver) Open(data json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	auth := libgm.NewAuthData()
	if err := json.Unmarshal(data, auth); err != nil {
		return nil, err
	}
	c, last := newConnector(newClient(auth)), string(data)
	c.save = func() error {
		text, err := json.Marshal(auth)
		if err != nil || string(text) == last {
			return err
		}
		if err := save(text); err != nil {
			return err
		}
		last = string(text)
		return nil
	}
	return c, nil
}
