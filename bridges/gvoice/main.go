// Command gvoice connects Tutti to Google Voice, with a session of the browser
// of the user.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"

	"go.mau.fi/mautrix-gvoice/pkg/libgv"
	"go.mau.fi/mautrix-gvoice/pkg/libgv/gvproto"

	"github.com/tomMoulard/tutti/bridges/internal/curl"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	if err := bridge.Serve(context.Background(), driver{}, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "gvoice:", err)
		os.Exit(1)
	}
}

type driver struct{}

func (driver) Network() string      { return "gvoice" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

// needed are the cookies of a session of Google. The others are optional.
var needed = []string{"SID", "HSID", "SSID", "APISID", "SAPISID"}

func cookiesOf(command string) (map[string]string, error) {
	header, ok := curl.Read(command, libgv.VoiceDomain)
	if !ok {
		return nil, errors.New("copy the first request of voice.google.com with \"Copy as cURL\", and paste all of it")
	}
	out := curl.Cookies(header)
	if slices.ContainsFunc(needed, func(name string) bool { return out[name] == "" }) {
		return nil, errors.New("this request has no session of Google: log in to Google Voice in the same window, load the page again, and copy the request again")
	}
	return out, nil
}

// Start implements connector.Driver. It asks Google for the number of the account.
func (driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	cookies, err := cookiesOf(fields["request"])
	if err != nil {
		return nil, err
	}
	return connector.Begin(func(ctx context.Context, _ func(connector.Step)) (connector.Step, error) {
		client := newClient(cookies)
		res, err := client.GetAccount(ctx)
		if err != nil && !libgv.IsNotFoundError(err) {
			return connector.Step{}, explain(err)
		}
		number := numberOf(res.GetAccount())
		if number == "" {
			return connector.Step{}, errors.New("this Google account has no Google Voice number: get one at voice.google.com, or use the account that has it. Google gives these numbers only in some countries")
		}
		text, err := json.Marshal(client.GetCookies())
		return connector.Step{Kind: connector.StepDone, Login: text, Address: number}, err
	}), nil
}

// numberOf returns the Google Voice number of an account, or an empty string.
func numberOf(a *gvproto.Account) string {
	number := a.GetPrimaryDestinationID()
	for _, p := range a.GetPhones() {
		if p.GetAccountPhone().GetBranding() == gvproto.AccountPhone_GOOGLE_VOICE {
			number = cmp.Or(number, p.GetAccountPhone().GetPhoneNumber().GetE164())
		}
	}
	return number
}

func (driver) Open(data json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	var cookies map[string]string
	if err := json.Unmarshal(data, &cookies); err != nil {
		return nil, err
	}
	return newConnector(newClient(cookies), save), nil
}

func newClient(cookies map[string]string) *libgv.Client {
	c := libgv.NewClient(cookies)
	c.HTTP.Transport = once{http.DefaultTransport}
	return c
}

var errLost = errors.New("no answer tells if the message left: look at Google Voice before you send it again")

// lost is the status of a message without an answer. No server sends it.
const lost = 499

// once sends each message one time. The library repeats a request without an
// answer, but the first request can have sent the message. The library does not
// repeat a request with a status below 500.
type once struct{ next http.RoundTripper }

func (o once) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := o.next.RoundTrip(r)
	if !strings.HasSuffix(r.URL.Path, "/sendsms") || err == nil && res.StatusCode < http.StatusInternalServerError {
		return res, err
	}
	if err == nil {
		_ = res.Body.Close()
	}
	return &http.Response{StatusCode: lost, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
}

// explain tells the user what to do after an error.
func explain(err error) error {
	var refused *libgv.ResponseError
	switch {
	case libgv.IsAuthError(err):
		return fmt.Errorf("%w: Google closed the session, so copy the request again from a new private window", connector.ErrLogin)
	case errors.As(err, &refused) && refused.Resp.StatusCode == lost:
		return errLost
	case errors.As(err, &refused) && (refused.Resp.StatusCode == http.StatusTooManyRequests || refused.VoiceError.GetCode() == gvproto.VoiceError_TOO_MANY_MESSAGES):
		return errors.New("Google Voice refuses this for now: it saw too many messages, or it stopped a program that is not its website. Wait some minutes, or use voice.google.com") //nolint:staticcheck // Google is a name.
	}
	return err
}
