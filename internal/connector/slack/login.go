// Package slack connects a Slack account of a person, with an app that the
// person creates in the workspace. The messages leave in the name of the person.
package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"

	"github.com/tomMoulard/tutti/internal/connector"
)

// Login has the two tokens of the app.
type Login struct {
	// User acts as the person. App opens the connection for the events.
	User, App string
}

// manifest describes the app to Slack. The app has no robot, only the rights
// of the person.
const manifest = `display_information:
  name: Tutti
  description: All your messages in one app
oauth_config:
  scopes:
    user:
      - channels:history
      - channels:read
      - channels:write
      - chat:write
      - files:read
      - files:write
      - groups:history
      - groups:read
      - groups:write
      - im:history
      - im:read
      - im:write
      - mpim:history
      - mpim:read
      - mpim:write
      - reactions:read
      - reactions:write
      - usergroups:read
      - users:read
      - users:read.email
settings:
  event_subscriptions:
    user_events:
      - message.channels
      - message.groups
      - message.im
      - message.mpim
      - reaction_added
      - reaction_removed
  socket_mode_enabled: true
  org_deploy_enabled: false
  token_rotation_enabled: false
`

// Driver logs in to Slack.
type Driver struct {
	// API is the address of Slack. A test changes it.
	API string
	// wait is the longest time for the start of an answer. 0 is answerWait.
	wait time.Duration
}

// A request without an answer for this time failed. A dead connection gives
// no error for many minutes.
const answerWait = time.Minute

var _ connector.Driver = Driver{}

// Network implements connector.Driver.
func (Driver) Network() string { return "slack" }

// Form implements connector.Driver.
func (Driver) Form() connector.Form {
	return connector.Form{
		Help: "Create your own Slack app with the first button: the page is already complete. Then select \"Install to Workspace\", " +
			"and copy the User OAuth Token from \"OAuth & Permissions\". In \"Basic Information\", create an App-Level Token with the scope connections:write.",
		Warning: "A company can ask for the approval of an administrator.",
		Links: []connector.Link{
			{Label: "Create the Slack app", URL: "https://api.slack.com/apps?new_app=1&manifest_yaml=" + url.QueryEscape(manifest)},
			{Label: "Open your Slack apps", URL: "https://api.slack.com/apps"},
		},
		Fields: []connector.Field{
			{Key: "user", Label: "User OAuth Token", Placeholder: "xoxp-...", Secret: true},
			{Key: "app", Label: "App-Level Token", Placeholder: "xapp-...", Secret: true},
		},
		Action: "Connect Slack",
	}
}

func (d Driver) client(l Login) *slack.Client {
	// The limit is for the start of the answer, so a large file still passes.
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: cmp.Or(d.wait, answerWait),
	}
	options := []slack.Option{slack.OptionAppLevelToken(l.App), slack.OptionHTTPClient(&http.Client{Transport: transport})}
	if d.API != "" {
		options = append(options, slack.OptionAPIURL(d.API))
	}
	return slack.New(l.User, options...)
}

// Start implements connector.Driver.
func (d Driver) Start(ctx context.Context, values map[string]string) (*connector.Pending, error) {
	l := Login{User: values["user"], App: values["app"]}
	if !strings.HasPrefix(l.User, "xoxp-") || !strings.HasPrefix(l.App, "xapp-") {
		return nil, fmt.Errorf("%w: the User OAuth Token starts with xoxp- and the App-Level Token starts with xapp-", connector.ErrLogin)
	}
	api := d.client(l)
	me, err := api.AuthTestContext(ctx)
	if err != nil {
		return nil, explain(err)
	}
	// This proves that the second token is good, and that the app can listen.
	if _, _, err := socketmode.New(api).OpenContext(ctx); err != nil {
		return nil, explain(err)
	}
	return connector.Done(l, me.User+" in "+me.Team)
}

// Open implements connector.Driver.
func (d Driver) Open(login json.RawMessage, _ func(json.RawMessage) error) (connector.Connector, error) {
	var l Login
	if err := json.Unmarshal(login, &l); err != nil {
		return nil, err
	}
	return newConnector(d.client(l), d.API), nil
}

// explain changes the codes of Slack to text for the user.
func explain(err error) error {
	var known slack.SlackErrorResponse
	if !errors.As(err, &known) {
		return err
	}
	text, ok := map[string]string{ //nolint:gosec // These are names of errors.
		"invalid_auth": "a token is wrong", "not_authed": "a token is missing", "account_inactive": "the account or the app is not active now",
		"token_revoked": "somebody removed the app from the workspace", "token_expired": "the token is too old",
		"missing_scope":          "the app does not have all the rights: create it again with the button",
		"not_allowed_token_type": "a token is in the wrong field",
	}[known.Err]
	if !ok {
		return fmt.Errorf("Slack answered %q", known.Err) //nolint:staticcheck // The name of the network has a capital.
	}
	return fmt.Errorf("%w: %s", connector.ErrLogin, text)
}
