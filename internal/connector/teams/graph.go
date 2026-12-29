package teams

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

const maxAnswer = 50 << 20

// Login is an app of the user, and the token that renews the access.
type Login struct {
	Client, Tenant, Refresh string
	// Scopes is empty for a login from before the photos. Microsoft refuses a
	// right that the user did not give.
	Scopes string `json:",omitempty"`
}

// graph sends requests to Microsoft, and renews the token before it ends.
type graph struct {
	api, auth string
	save      func(json.RawMessage) error

	mu    sync.Mutex
	login Login
	token string
	ends  time.Time
}

type tokenAnswer struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int    `json:"expires_in"`
	Error   string `json:"error"`
	Text    string `json:"error_description"`
}

// refused is an answer of Graph that is not a success.
type refused struct {
	status int
	code   string
	text   string
	wait   time.Duration
}

func (r *refused) Error() string { return fmt.Sprintf("Teams answered %d: %s", r.status, r.text) }

func (r *refused) Unwrap() error {
	if r.status == http.StatusUnauthorized {
		return connector.ErrLogin
	}
	return nil
}

func form(ctx context.Context, address string, values url.Values, out any) error {
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(values.Encode()))
	if err != nil {
		return err
	}
	q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		return err
	}
	defer r.Body.Close() //nolint:errcheck // Nothing is left to read.
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(out)
}

// use keeps an answer of the login server.
func (g *graph) use(a tokenAnswer) error {
	if a.Error != "" {
		text, _, _ := strings.Cut(a.Text, "\r\n")
		return fmt.Errorf("%w: %s", connector.ErrLogin, text)
	}
	g.token, g.ends = a.Access, time.Now().Add(time.Duration(a.Expires)*time.Second)
	if a.Refresh == "" || a.Refresh == g.login.Refresh {
		return nil
	}
	g.login.Refresh = a.Refresh
	text, err := json.Marshal(g.login)
	if err != nil || g.save == nil {
		return err
	}
	return g.save(text)
}

func (g *graph) access(ctx context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Until(g.ends) > 2*time.Minute {
		return g.token, nil
	}
	var a tokenAnswer
	err := form(ctx, g.auth+"/"+g.login.Tenant+"/oauth2/v2.0/token", url.Values{
		"client_id": {g.login.Client}, "grant_type": {"refresh_token"}, "refresh_token": {g.login.Refresh}, "scope": {cmp.Or(g.login.Scopes, oldScopes)},
	}, &a)
	if err != nil {
		return "", fmt.Errorf("log in to Microsoft again: %w", err)
	}
	return g.token, g.use(a)
}

// do sends one request, one time. The path starts with "/", or it is an
// address that Graph gave for the next page.
func (g *graph) do(ctx context.Context, method, path, mediaType string, body []byte) ([]byte, error) {
	address := path
	if strings.HasPrefix(path, "/") {
		address = g.api + path
	} else if !strings.HasPrefix(path, g.api+"/") {
		return nil, errors.New("this address is not at Microsoft Graph")
	}
	token, err := g.access(ctx)
	if err != nil {
		return nil, err
	}
	q, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	q.Header.Set("Authorization", "Bearer "+token)
	if mediaType != "" {
		q.Header.Set("Content-Type", mediaType)
	}
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close() //nolint:errcheck // Nothing is left to read.
	data, err := io.ReadAll(io.LimitReader(r.Body, maxAnswer+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxAnswer {
		return nil, errors.New("the file is larger than 50 MB")
	}
	if r.StatusCode < 300 {
		return data, nil
	}
	var e struct {
		Error struct{ Code, Message string }
	}
	_ = json.Unmarshal(data, &e)
	problem := &refused{status: r.StatusCode, code: e.Error.Code, text: e.Error.Message}
	if problem.text == "" {
		problem.text = http.StatusText(r.StatusCode)
	}
	if s, err := strconv.Atoi(r.Header.Get("Retry-After")); err == nil {
		problem.wait = time.Duration(s) * time.Second
	}
	return nil, problem
}

func (g *graph) call(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	mediaType := ""
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
		mediaType = "application/json"
	}
	data, err := g.do(ctx, method, path, mediaType, body)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(data, out)
}

// read repeats a request that changes nothing, when Graph asks to wait.
func (g *graph) read(ctx context.Context, path string, out any) error {
	for {
		err := g.call(ctx, http.MethodGet, path, nil, out)
		var r *refused
		if !errors.As(err, &r) || (r.status != http.StatusTooManyRequests && r.status != http.StatusServiceUnavailable) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(max(r.wait, poll)):
		}
	}
}
