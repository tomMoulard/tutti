// Package teams connects a Teams account of a company or a school, with
// Microsoft Graph and an app that the server or the user registers. The messages leave in the
// name of the user. Microsoft gives no access to a personal Teams account.
package teams

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	oldScopes = "offline_access User.Read Chat.ReadWrite Files.ReadWrite"
	scopes    = oldScopes + " User.ReadBasic.All" // For the photos.
)

// Driver logs in to Teams.
type Driver struct {
	// App is the registration of the server. When it is empty, each user enters
	// an own one.
	App App
	// API and Auth are the addresses of Microsoft. A test changes them.
	API, Auth string
}

var _ connector.Driver = Driver{}

// App is a registration at Microsoft. It is no secret. Without a Tenant, it is
// for each company.
type App struct{ Client, Tenant string }

var guid = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)

// Check tells if the IDs are possible.
func (a App) Check() error {
	if !guid.MatchString(a.Client) || (a.Tenant != "" && !guid.MatchString(a.Tenant)) {
		return errors.New("an ID has 36 characters, with numbers, letters from a to f, and dashes")
	}
	return nil
}

// Network implements connector.Driver.
func (Driver) Network() string { return "teams" }

// Form implements connector.Driver.
func (d Driver) Form() connector.Form {
	const action = "Log in with Microsoft"
	const warning = "A company can ask for the approval of an administrator. Microsoft does not permit this for a personal account."
	if d.App != (App{}) {
		return connector.Form{
			Help:    "For an account of a company or a school. Tutti shows a code, and you enter it on the page of Microsoft.",
			Warning: warning, Action: action,
		}
	}
	return connector.Form{
		Help: "For an account of a company or a school. Register an app in Microsoft Entra (any name, no redirect address). " +
			"In \"Authentication\", permit public client flows. In \"API permissions\", add the delegated permissions User.Read, User.ReadBasic.All, Chat.ReadWrite, and Files.ReadWrite. " +
			"Then copy the Application (client) ID from \"Overview\".",
		Warning: warning,
		Links:   []connector.Link{{Label: "Register an app", URL: "https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade"}},
		Fields: []connector.Field{
			{Key: "client", Label: "Application (client) ID", Placeholder: "00000000-0000-0000-0000-000000000000"},
			{Key: "tenant", Label: "Directory (tenant) ID", Placeholder: "Only if the app is for one company", Optional: true},
		},
		Action: action,
	}
}

func (d Driver) graph(l Login, save func(json.RawMessage) error) *graph {
	return &graph{
		api:  cmp.Or(d.API, "https://graph.microsoft.com/v1.0"),
		auth: cmp.Or(d.Auth, "https://login.microsoftonline.com"), login: l, save: save,
	}
}

// Start implements connector.Driver.
func (d Driver) Start(ctx context.Context, values map[string]string) (*connector.Pending, error) {
	app := cmp.Or(d.App, App{Client: values["client"], Tenant: values["tenant"]})
	if err := app.Check(); err != nil {
		return nil, fmt.Errorf("%w: %w", connector.ErrLogin, err)
	}
	l := Login{Client: app.Client, Tenant: cmp.Or(app.Tenant, "organizations"), Scopes: scopes}
	g := d.graph(l, nil)
	base := g.auth + "/" + l.Tenant + "/oauth2/v2.0/"
	var code struct {
		Device   string `json:"device_code"`
		User     string `json:"user_code"`
		Page     string `json:"verification_uri"`
		Interval int    `json:"interval"`
		tokenAnswer
	}
	if err := g.form(ctx, base+"devicecode", url.Values{"client_id": {l.Client}, "scope": {scopes}}, &code); err != nil {
		return nil, err
	}
	if code.Error != "" {
		return nil, g.use(code.tokenAnswer)
	}
	return connector.Begin(func(ctx context.Context, show func(connector.Step)) (connector.Step, error) {
		show(connector.Step{Kind: connector.StepOpen, Text: code.User, URL: code.Page})
		wait := time.Duration(code.Interval) * time.Second
		for {
			select {
			case <-ctx.Done():
				return connector.Step{}, ctx.Err()
			case <-time.After(max(wait, poll)):
			}
			var a tokenAnswer
			err := g.form(ctx, base+"token", url.Values{
				"client_id": {l.Client}, "device_code": {code.Device}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"},
			}, &a)
			switch {
			case err != nil:
				return connector.Step{}, err
			case a.Error == "authorization_pending":
				continue
			case a.Error == "slow_down":
				wait += 5 * time.Second
				continue
			case a.Error == "authorization_declined":
				return connector.Step{}, fmt.Errorf("%w: you did not permit the access", connector.ErrLogin)
			case a.Error == "expired_token":
				return connector.Step{}, errors.New("the code is too old: start again")
			}
			if err := g.use(a); err != nil {
				return connector.Step{}, err
			}
			var me person
			if err := g.read(ctx, "/me", &me); err != nil {
				return connector.Step{}, err
			}
			text, err := json.Marshal(g.login)
			return connector.Step{Kind: connector.StepDone, Login: text, Address: cmp.Or(me.Principal, me.Name)}, err
		}
	}), nil
}

// Open implements connector.Driver.
func (d Driver) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	var l Login
	if err := json.Unmarshal(login, &l); err != nil {
		return nil, err
	}
	return &Connector{graph: d.graph(l, save), chats: map[string]*chat{}}, nil
}
