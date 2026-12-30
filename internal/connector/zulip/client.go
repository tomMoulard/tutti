package zulip

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	maxAnswer = 50 << 20
	// The server answers a request for events after 90 seconds at most.
	eventTime = 3 * time.Minute
)

// pause is the shortest time before a new try. A test changes it.
var pause = time.Second

// client sends requests to one Zulip server.
type client struct {
	login Login
	host  string
	http  *http.Client
}

func newClient(l Login, dial connector.Dial) client {
	if dial == nil {
		dial = (&net.Dialer{Timeout: 15 * time.Second}).DialContext
	}
	host := l.Server
	if _, after, ok := strings.Cut(l.Server, "://"); ok {
		host = after
	}
	return client{login: l, host: host, http: &http.Client{
		// No proxy, because dial must see the address of the server.
		Transport: &http.Transport{DialContext: dial, TLSHandshakeTimeout: 15 * time.Second, IdleConnTimeout: time.Minute, ForceAttemptHTTP2: true},
		// A request has the key, so it goes to the server of the user only.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// refused is an answer of Zulip that is not a success.
type refused struct {
	status     int
	code, text string
	wait       time.Duration
}

func (r *refused) Error() string {
	if r.status == http.StatusUnauthorized {
		return connector.ErrLogin.Error() + ": the email address or the API key is wrong"
	}
	return "Zulip answered: " + r.text
}

func (r *refused) Unwrap() error {
	if r.status == http.StatusUnauthorized {
		return connector.ErrLogin
	}
	return nil
}

func hasCode(err error, code string) bool {
	var r *refused
	return errors.As(err, &r) && r.code == code
}

// send sends one request to the API, one time.
func (c *client) send(ctx context.Context, method, path, mediaType string, body io.Reader, out any) error {
	q, err := http.NewRequestWithContext(ctx, method, c.login.Server+"/api/v1/"+path, body)
	if err != nil {
		return err
	}
	q.SetBasicAuth(c.login.Email, c.login.Key)
	q.Header.Set("User-Agent", "Tutti")
	if mediaType != "" {
		q.Header.Set("Content-Type", mediaType)
	}
	r, err := c.http.Do(q)
	if err != nil {
		return withoutAddress(err)
	}
	defer r.Body.Close() //nolint:errcheck // Nothing is left to read.
	data, err := io.ReadAll(io.LimitReader(r.Body, maxAnswer))
	if err != nil {
		return err
	}
	var e struct {
		Result, Msg, Code string
		Wait              float64 `json:"retry-after"`
	}
	bad := json.Unmarshal(data, &e)
	if r.StatusCode == http.StatusOK && e.Result == "success" {
		if out == nil {
			return nil
		}
		return json.Unmarshal(data, out)
	}
	if bad != nil || e.Msg == "" {
		e.Msg = r.Status
	}
	return &refused{status: r.StatusCode, code: e.Code, text: e.Msg, wait: time.Duration(e.Wait * float64(time.Second))}
}

// withoutAddress removes the address of the request, which can be long, from an
// error of the network.
func withoutAddress(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return fmt.Errorf("cannot reach the Zulip server: %w", u.Err)
	}
	return err
}

// change sends a request that changes something. It never repeats it.
func (c *client) change(ctx context.Context, method, path string, values url.Values, out any) error {
	return c.send(ctx, method, path, "application/x-www-form-urlencoded", strings.NewReader(values.Encode()), out)
}

// read repeats a request that changes nothing, when Zulip asks to wait.
func (c *client) read(ctx context.Context, path string, values url.Values, out any) error {
	if len(values) > 0 {
		path += "?" + values.Encode()
	}
	for {
		err := c.send(ctx, http.MethodGet, path, "", nil, out)
		var r *refused
		if !errors.As(err, &r) || r.status != http.StatusTooManyRequests {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(max(r.wait, pause)):
		}
	}
}

// upload puts a file on the server, and returns its path there.
func (c *client) upload(ctx context.Context, f connector.File) (string, error) {
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	part, err := form.CreateFormFile("file", f.Name)
	if err != nil {
		return "", err
	}
	_, _ = part.Write(f.Data) // A buffer accepts all.
	_ = form.Close()
	// An older server gives the path with a different name.
	var out struct{ URL, URI string }
	if err := c.send(ctx, http.MethodPost, "user_uploads", form.FormDataContentType(), &b, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		out.URL = out.URI
	}
	if !strings.HasPrefix(out.URL, uploads) {
		return "", errors.New("Zulip does not tell where the file is") //nolint:staticcheck // Zulip is a name.
	}
	return out.URL, nil
}

// get loads a public page of the server, without the key.
func (c *client) get(ctx context.Context, path string, limit int64) ([]byte, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, c.login.Server+path, nil)
	if err != nil {
		return nil, err
	}
	r, err := c.http.Do(q)
	if err != nil {
		return nil, withoutAddress(err)
	}
	defer r.Body.Close() //nolint:errcheck // Nothing is left to read.
	if r.StatusCode != http.StatusOK {
		return nil, &refused{status: http.StatusNotFound, text: r.Status}
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err == nil && int64(len(data)) > limit {
		return nil, errors.New("the file is too large")
	}
	return data, err
}
