// Command sms connects Tutti to the Google Messages app of an Android phone.
// The phone sends and receives the messages.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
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

func (driver) Network() string      { return "sms" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

// settings are variable, so that a test never speaks to Google.
var settings = exhttp.SensibleClientSettings

func newClient(auth *libgm.AuthData) *libgm.Client {
	return libgm.NewClient(auth, nil, zerolog.Nop(), settings)
}

const (
	codeLife = 30 * time.Second
	maxCodes = 6
)

// Start pairs with the Google account of a copied request. Without a request,
// it shows a QR code for an older phone.
func (driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	if command := fields["request"]; command != "" {
		return startGoogle(command)
	}
	return connector.Begin(func(ctx context.Context, show func(connector.Step)) (connector.Step, error) {
		auth := libgm.NewAuthData()
		cli := newClient(auth)
		defer cli.Disconnect()
		paired := make(chan *gmproto.PairedData, 1)
		done := func(d *gmproto.PairedData) { paired <- d }
		cli.PairCallback.Store(&done)
		code, err := cli.StartLogin(ctx)
		if err != nil {
			return connector.Step{}, fmt.Errorf("no code from Google: %w", err)
		}
		if err := pair(ctx, code, cli.RefreshPhoneRelay, codeLife, paired, show); err != nil {
			return connector.Step{}, err
		}
		// The phone needs a moment to store the new device.
		select {
		case <-ctx.Done():
			return connector.Step{}, ctx.Err()
		case <-time.After(3 * time.Second):
		}
		text, err := json.Marshal(auth)
		return connector.Step{Kind: connector.StepDone, Login: text, Address: "Google Messages"}, err
	}), nil
}

// pair shows a new code when the old one ends, until the phone scans one.
func pair(ctx context.Context, code string, refresh func() (string, error), life time.Duration, paired <-chan *gmproto.PairedData, show func(connector.Step)) error {
	for range maxCodes {
		show(connector.Step{Kind: connector.StepScan, Text: code})
		select {
		case <-paired:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(life):
		}
		var err error
		if code, err = refresh(); err != nil {
			return fmt.Errorf("no code from Google: %w", err)
		}
	}
	return errors.New("no phone scanned the code: start again")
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
