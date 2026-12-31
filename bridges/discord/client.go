package main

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
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/bridges/internal/web"
	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	host    = "discord.com"
	site    = "https://" + host
	api     = site + "/api/v9"
	files   = "https://cdn.discordapp.com"
	maxFile = 500 << 20 // The limit of Discord with Nitro.
)

// client speaks the API of the website. The Go library for Discord writes that
// it is a Chrome that nobody changed, so Tutti has its own client.
type client struct {
	web      *http.Client
	patience time.Duration // The longest wait of a request, when Discord asks for one.

	mu  sync.Mutex
	now session
}

func newClient(s session, next http.RoundTripper) *client {
	return &client{now: s, patience: 10 * time.Second, web: &http.Client{Transport: next, Timeout: 5 * time.Minute}}
}

func (c *client) session() session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// renew takes a new token from Discord.
func (c *client) renew(token string) session {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now.Token = token
	return c.now
}

// refused is an answer of Discord with a problem.
type refused struct {
	Status  int     `json:"-"`
	Code    int     `json:"code"`
	Message string  `json:"message"`
	Wait    float64 `json:"retry_after"` // In seconds.
	Captcha any     `json:"captcha_key"`
}

// mustVerify is the code for an account that Discord stopped.
const mustVerify = 40002

var reasons = map[int]string{
	40005: "this file is too large for your account on Discord",
	50001: "you do not have access to this channel on Discord",
	50007: "this person does not accept your messages on Discord",
	50013: "you do not have the permission to do this on Discord",
	50035: "the server of Discord does not accept this content. A text has 2000 characters at most, or 4000 with Nitro",
}

func (e *refused) Error() string {
	switch {
	case e.Captcha != nil:
		return "the server of Discord asks if you are a person: do this in the app of Discord, and answer its question there"
	case e.Status == http.StatusTooManyRequests:
		return fmt.Sprintf("the server of Discord refuses more requests for now: wait %.0f seconds", e.Wait)
	}
	return cmp.Or(reasons[e.Code], fmt.Sprintf("the server of Discord answers %d: %s", e.Status, cmp.Or(e.Message, http.StatusText(e.Status))))
}

// wait returns the time after which Discord takes the request, or zero when it
// refuses the request itself.
func (e *refused) wait() time.Duration {
	if e.Status != http.StatusTooManyRequests {
		return 0
	}
	return time.Duration(e.Wait * float64(time.Second))
}

// is tells if Discord refused a request with this status.
func is(err error, status int) bool {
	var r *refused
	return errors.As(err, &r) && r.Status == status
}

// call asks the API. It repeats a request only when Discord asks for a short
// wait, because Discord did nothing then.
func (c *client) call(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	for {
		err := c.ask(ctx, method, path, body, out)
		var r *refused
		if !errors.As(err, &r) {
			return err
		}
		switch {
		case r.Status == http.StatusUnauthorized:
			return fmt.Errorf("%w: Discord ended the session, so copy the request again", connector.ErrLogin)
		case r.Code == mustVerify:
			return fmt.Errorf("%w: Discord stopped this account. Open the app of Discord and do what it asks, then copy a request again", connector.ErrLogin)
		case r.wait() <= 0 || r.wait() > c.patience:
			return err
		}
		if err := sleep(ctx, r.wait()); err != nil {
			return err
		}
	}
}

func (c *client) ask(ctx context.Context, method, path string, body []byte, out any) error {
	r, err := http.NewRequestWithContext(ctx, method, api+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	now := c.session()
	r.Header.Set("Authorization", now.Token)
	r.Header.Set("User-Agent", now.Browser)
	r.Header.Set("X-Super-Properties", now.Program)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	res, err := c.web.Do(r)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= http.StatusBadRequest {
		problem := &refused{}
		_ = json.NewDecoder(res.Body).Decode(problem) // The status is enough.
		problem.Status = res.StatusCode
		return problem
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// uploaded is a file of a new message.
type uploaded struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Uploaded string `json:"uploaded_filename"`
}

// upload stores the files for a chat. No person sees them before the message.
func (c *client) upload(ctx context.Context, chat string, all []connector.File) ([]uploaded, error) {
	if len(all) == 0 {
		return nil, nil
	}
	type file struct {
		ID   string `json:"id"`
		Name string `json:"filename"`
		Size int    `json:"file_size"`
	}
	var ask struct {
		Files []file `json:"files"`
	}
	for i, f := range all {
		ask.Files = append(ask.Files, file{strconv.Itoa(i), f.Name, len(f.Data)})
	}
	var places struct {
		Attachments []struct {
			URL  string `json:"upload_url"`
			Name string `json:"upload_filename"`
		} `json:"attachments"`
	}
	if err := c.call(ctx, http.MethodPost, "/channels/"+chat+"/attachments", ask, &places); err != nil {
		return nil, err
	}
	if len(places.Attachments) != len(all) {
		return nil, errors.New("the server of Discord did not take the files")
	}
	var out []uploaded
	for i, p := range places.Attachments {
		if err := c.put(ctx, p.URL, all[i].Data); err != nil {
			return nil, err
		}
		out = append(out, uploaded{ask.Files[i].ID, all[i].Name, p.Name})
	}
	return out, nil
}

// put stores a file at the address that Discord gave. The address has its own
// key, so it gets no token.
func (c *client) put(ctx context.Context, address string, data []byte) error {
	if !strings.HasPrefix(address, "https://") {
		return errors.New("the address for the file is not safe")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPut, address, bytes.NewReader(data))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/octet-stream")
	res, err := c.web.Do(r)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, res.Body)
	if res.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("the server of Discord did not take the file: status %d", res.StatusCode)
	}
	return nil
}

// download gets a file from Discord, and from no other server. The address of a
// file has an end, and Discord then gives a new one.
func (c *client) download(ctx context.Context, address string) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || !slices.Contains([]string{"cdn.discordapp.com", "media.discordapp.net"}, u.Host) {
		return nil, errors.New("this file is not on a server of Discord")
	}
	if end, err := strconv.ParseInt(u.Query().Get("ex"), 16, 64); err == nil && time.Now().Unix() > end {
		var fresh struct {
			URLs []struct {
				Refreshed string `json:"refreshed"`
			} `json:"refreshed_urls"`
		}
		if err := c.call(ctx, http.MethodPost, "/attachments/refresh-urls", map[string][]string{"attachment_urls": {address}}, &fresh); err != nil {
			return nil, err
		}
		if len(fresh.URLs) == 1 {
			address = fresh.URLs[0].Refreshed
		}
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	return web.Get(c.web, r, maxFile)
}
