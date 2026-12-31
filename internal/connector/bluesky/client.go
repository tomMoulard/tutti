package bluesky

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

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	maxAnswer = 10 << 20
	// answerTime is the longest time of one request.
	answerTime = time.Minute
	// longestPause is the longest wait before a new try.
	longestPause = 5 * time.Minute
	// chatService gets the requests about the messages. The server of the account
	// sends them there.
	chatService = "did:web:api.bsky.chat#bsky_chat"
)

// pause is the shortest time before a new try. A test changes it.
var pause = time.Second

// Login is one session of an account. It has no password.
type Login struct {
	// Server gives the session, and Home has the account. They are different at
	// Bluesky itself, and the same on most of the other servers.
	Server string `json:"server"`
	Home   string `json:"home"`
	// DID is the account for all time. The person can change the handle.
	DID    string `json:"did"`
	Handle string `json:"handle"`
	// Access works for some hours. Refresh gives a new session one time.
	Access  string `json:"access"`
	Refresh string `json:"refresh"`
}

// session is the answer to a login.
type session struct {
	DID     string `json:"did"`
	Handle  string `json:"handle"`
	Access  string `json:"accessJwt"`
	Refresh string `json:"refreshJwt"`
	Doc     struct {
		Service []struct {
			ID       string `json:"id"`
			Endpoint string `json:"serviceEndpoint"`
		} `json:"service"`
	} `json:"didDoc"`
}

// home returns the server that has the account, or nothing when the session
// does not tell it.
func (s session) home() string {
	for _, service := range s.Doc.Service {
		if !strings.HasSuffix(service.ID, "#atproto_pds") {
			continue
		}
		if home, err := connector.CleanServer(service.Endpoint, exampleServer); err == nil {
			return home
		}
	}
	return ""
}

// client sends requests to the server of one account.
type client struct {
	http *http.Client
	save func(json.RawMessage) error

	// renewal permits one new session at a time.
	renewal sync.Mutex

	mu    sync.Mutex
	login Login
}

func (c *client) session() Login {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.login
}

// badHandle is in the place of a handle that the server cannot verify.
const badHandle = "handle.invalid"

// AccountName implements connector.Named.
func (c *client) AccountName() string {
	handle := c.session().Handle
	if handle == badHandle {
		return ""
	}
	return handle
}

// refused is an answer that is not a success.
type refused struct {
	status     int
	code, text string
	wait       time.Duration
}

// reasons are the answers that need a clear text.
var reasons = map[string]string{
	"BlockedActor":                "this person blocked you, or you blocked this person",
	"BlockedSubject":              "this person blocked you, or you blocked this person",
	"MessagesDisabled":            "this person accepts no messages on Bluesky",
	"NotFollowedBySender":         "this person accepts messages only from the people that they follow",
	"UserForbidsGroups":           "this person does not permit you to add them to a group",
	"NewAccountCannotCreateGroup": "your Bluesky account is too new to make a group",
	"InsufficientRole":            "only the owner of the group can do this",
	"OwnerCannotLeave":            "you own this group: lock it in the Bluesky app before you leave it",
	"ConvoLocked":                 "this chat is locked",
}

// endings are the answers that only a new login of the user repairs.
var endings = map[string]string{
	"InvalidToken":       "Bluesky ended the session: make a new app password, and connect the account again",
	"ExpiredToken":       "Bluesky ended the session: make a new app password, and connect the account again",
	"AccountTakedown":    "Bluesky closed this account",
	"AccountDeactivated": "this account is not active: activate it in the Bluesky app, and connect it again",
	noMessages:           "this app password does not permit direct messages: make a new one, and select \"Allow access to your direct messages\"",
}

// noMessages is the code of Tutti for a password without the permission. The
// code of Bluesky is the one of a bad token.
const noMessages = "NoMessages"

func (r *refused) Error() string {
	if text, ok := endings[r.code]; ok {
		return connector.ErrLogin.Error() + ": " + text
	}
	return cmp.Or(reasons[r.code], "Bluesky answered: "+cmp.Or(r.text, http.StatusText(r.status)))
}

func (r *refused) Unwrap() error {
	if _, ok := endings[r.code]; ok {
		return connector.ErrLogin
	}
	return nil
}

func hasCode(err error, codes ...string) bool {
	var r *refused
	return errors.As(err, &r) && slices.Contains(codes, r.code)
}

// request is one call of a method.
type request struct {
	method, server, name string
	query                url.Values
	body                 any
}

// send sends a request one time.
func (c *client) send(ctx context.Context, r request, token string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	var body io.Reader
	if r.body != nil {
		text, err := json.Marshal(r.body)
		if err != nil {
			return err
		}
		body = bytes.NewReader(text)
	}
	q, err := http.NewRequestWithContext(ctx, r.method, r.server+"/xrpc/"+r.name+"?"+r.query.Encode(), body)
	if err != nil {
		return err
	}
	q.Header.Set("User-Agent", "Tutti")
	if token != "" {
		q.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	if strings.HasPrefix(r.name, "chat.") {
		q.Header.Set("Atproto-Proxy", chatService)
	}
	a, err := c.http.Do(q)
	if err != nil {
		return connector.Unreachable("Bluesky", err)
	}
	defer a.Body.Close() //nolint:errcheck // Nothing is left to read.
	data, err := io.ReadAll(io.LimitReader(a.Body, maxAnswer))
	if err != nil {
		return err
	}
	if a.StatusCode != http.StatusOK {
		return refusal(a, data)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

func refusal(a *http.Response, data []byte) error {
	var e struct{ Error, Message string }
	_ = json.Unmarshal(data, &e) // A server between the two can answer with a page.
	r := &refused{status: a.StatusCode, code: e.Error, text: e.Message}
	if r.code == "InvalidToken" && strings.HasPrefix(e.Message, "Bad token") {
		r.code = noMessages
	}
	if s, err := strconv.Atoi(a.Header.Get("Retry-After")); err == nil {
		r.wait = min(time.Duration(s)*time.Second, longestPause)
	}
	return r
}

// call sends a request with the session. The server refuses an old token before
// it does something, so the request can then leave again with a new one.
func (c *client) call(ctx context.Context, r request, out any) error {
	l := c.session()
	r.server = l.Home
	err := c.send(ctx, r, l.Access, out)
	if !hasCode(err, "ExpiredToken", "InvalidToken") {
		return err
	}
	token, err := c.renew(ctx, l.Access)
	if err != nil {
		return err
	}
	return c.send(ctx, r, token, out)
}

// renew gets a new session, and returns its access token. Two requests can need
// it at the same time, and old is the token that does not work.
func (c *client) renew(ctx context.Context, old string) (string, error) {
	c.renewal.Lock()
	defer c.renewal.Unlock()
	l := c.session()
	if l.Access != old {
		return l.Access, nil
	}
	var s session
	r := request{method: http.MethodPost, server: l.Server, name: "com.atproto.server.refreshSession"}
	if err := c.send(ctx, r, l.Refresh, &s); err != nil {
		return "", fmt.Errorf("renew the session: %w", err)
	}
	l.Access, l.Refresh, l.Home, l.Handle = s.Access, s.Refresh, cmp.Or(s.home(), l.Home), cmp.Or(s.Handle, l.Handle)
	c.mu.Lock()
	c.login = l
	c.mu.Unlock()
	text, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	return s.Access, c.save(text)
}

// change sends a request that changes something. It never repeats it.
func (c *client) change(ctx context.Context, name string, in, out any) error {
	return c.call(ctx, request{method: http.MethodPost, name: name, body: in}, out)
}

// read repeats a request that changes nothing, when the server asks to wait.
func (c *client) read(ctx context.Context, name string, query url.Values, out any) error {
	for {
		err := c.call(ctx, request{method: http.MethodGet, name: name, query: query}, out)
		var r *refused
		if !errors.As(err, &r) || r.status != http.StatusTooManyRequests {
			return err
		}
		if err := sleep(ctx, max(r.wait, pause)); err != nil {
			return err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
