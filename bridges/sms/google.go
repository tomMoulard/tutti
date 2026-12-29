package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"

	"github.com/tomMoulard/tutti/bridges/internal/curl"
	"github.com/tomMoulard/tutti/internal/connector"
)

// needed are the cookies of a session of Google. The others are optional.
var needed = []string{"SID", "HSID", "SSID", "OSID", "APISID", "SAPISID"}

// cookiesOf reads the session from a request that the browser copied.
func cookiesOf(command string) (map[string]string, error) {
	header, ok := curl.Read(command, "messages.google.com")
	if !ok {
		return nil, errors.New("copy the request \"config\" of messages.google.com with \"Copy as cURL\", and paste all of it")
	}
	out := map[string]string{}
	for _, c := range (&http.Request{Header: header}).Cookies() {
		out[c.Name] = c.Value
	}
	if slices.ContainsFunc(needed, func(name string) bool { return out[name] == "" }) {
		return nil, errors.New("this request has no session of Google: log in to Google in the same window, load the page again, and copy the request again")
	}
	return out, nil
}

// google is the part of the library that pairs with an account.
type google interface {
	FetchConfig(ctx context.Context) error
	StartGaiaPairing(ctx, background context.Context, token *libgm.BotGuardToken) (string, *libgm.PairingSession, error)
	FinishGaiaPairing(ctx context.Context, s *libgm.PairingSession) (string, error)
	Disconnect()
}

func startGoogle(command string) (*connector.Pending, error) {
	cookies, err := cookiesOf(command)
	if err != nil {
		return nil, err
	}
	return connector.Begin(func(ctx context.Context, show func(connector.Step)) (connector.Step, error) {
		auth := libgm.NewAuthData()
		auth.SetCookies(cookies)
		return pairGoogle(ctx, newClient(auth), auth, show)
	}), nil
}

// pairGoogle shows an emoji. The user selects the same one on the phone.
func pairGoogle(ctx context.Context, cli google, auth *libgm.AuthData, show func(connector.Step)) (connector.Step, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer cli.Disconnect()
	if err := cli.FetchConfig(ctx); err != nil {
		return connector.Step{}, reason(err)
	}
	emoji, session, err := cli.StartGaiaPairing(ctx, ctx, nil)
	if err != nil {
		return connector.Step{}, reason(err)
	}
	show(connector.Step{Kind: connector.StepConfirm, Text: emoji})
	if _, err := cli.FinishGaiaPairing(ctx, session); err != nil {
		return connector.Step{}, reason(err)
	}
	text, err := json.Marshal(auth)
	return connector.Step{Kind: connector.StepDone, Login: text, Address: cmp.Or(auth.Mobile.GetSourceID(), "Google Messages")}, err
}

// reason tells the user what to do after an error of the pairing.
func reason(err error) error {
	for _, x := range []struct {
		is   error
		text string
	}{
		// The first one, because it is also a "no permission" for the library.
		{events.ErrAttestationRequired, "Google asks for an additional security check that Tutti cannot do: open Google Messages on the phone, and try again later"},
		{libgm.ErrNoDevicesFound, "Google knows no phone for this account: on the phone, open Google Messages, then your picture, then \"Device pairing\", and use the same Google account"},
		{libgm.ErrPairingInitTimeout, "the phone does not answer: open Google Messages on the phone, make sure that it is online, and start again"},
		{libgm.ErrIncorrectEmoji, "you selected a different emoji on the phone: start again"},
		{libgm.ErrPairingCancelled, "you refused the pairing on the phone"},
		{libgm.ErrPairingTimeout, "nobody selected the emoji on the phone in time: start again"},
		{libgm.ErrPairingSuperseded, "a newer pairing replaced this one: start again"},
		{events.ErrInvalidCredentials, "Google refused the session: copy the request again from a new private window"},
		{events.ErrCallerNoPermission, "Google does not permit this account to pair, for example an account of a company: use a personal account"},
	} {
		if errors.Is(err, x.is) {
			return errors.New(x.text)
		}
	}
	return fmt.Errorf("no pairing with Google: %w", err)
}

// saveEvery is the time between two copies of the session, because Google
// changes its cookies without an event.
const saveEvery = 10 * time.Minute
