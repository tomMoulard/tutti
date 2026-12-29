package hub

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/email"
)

const (
	googleLife  = 10 * time.Minute
	googleTries = 5
	// GooglePath is the page of the hub that Google opens after a sign-in.
	GooglePath = "/google"
)

// googleLogin is one sign-in on the page of Google. Google sends the browser
// back to the hub, and this browser is possibly not the one with Tutti: an app
// opens the page outside. A stranger can also send the page to a person, to get
// the mail of this person. So the login continues alone only in a browser with
// the session of the user. Each other browser shows a code for Tutti.
type googleLogin struct {
	state, url, name string
	account          string // The name of the account in Tutti.
	ends             time.Time
	// change closes when the browser comes back.
	change chan struct{}

	// These have a value after the change.
	login email.Login
	code  string // Empty when the account is connected already.
	err   error
	tries int
}

// googleLogins holds the sign-in in progress of a user.
type googleLogins struct {
	mu  sync.Mutex
	now *googleLogin
}

func (g *googleLogins) get() *googleLogin {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.now != nil && time.Now().After(g.now.ends) {
		g.now = nil
	}
	return g.now
}

// take removes the sign-in when it is x, so that nobody uses it two times.
func (g *googleLogins) take(x *googleLogin) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if x == nil || g.now != x {
		return false
	}
	g.now = nil
	return true
}

// check compares the code of the user. The sign-in ends after some errors.
func (g *googleLogins) check(x *googleLogin, code string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if subtle.ConstantTimeCompare([]byte(code), []byte(x.code)) == 1 {
		return nil
	}
	if x.tries++; x.tries >= googleTries && g.now == x {
		g.now = nil
		return precondition("too many wrong codes: sign in with Google again")
	}
	return invalid("this is not the code of the page")
}

// connectGoogle starts a sign-in, waits for its end, or gets its code.
func (h *Hub) connectGoogle(ctx context.Context, name string, in *tuttiv1.GoogleLogin) (*tuttiv1.ConnectAccountResponse, error) {
	if h.google == nil {
		return nil, precondition("this hub has no registration at Google: docs/human-steps.md tells how to get one")
	}
	code := strings.ReplaceAll(in.Code, " ", "")
	if !in.Wait && code == "" {
		state := rand.Text()
		x := &googleLogin{
			state: state, url: h.google.Page(state, strings.TrimSpace(in.Address)), name: strings.TrimSpace(in.Name), account: name,
			ends: time.Now().Add(googleLife), change: make(chan struct{}),
		}
		h.googleLogins.mu.Lock()
		h.googleLogins.now = x
		h.googleLogins.mu.Unlock()
		return &tuttiv1.ConnectAccountResponse{Next: tuttiv1.LoginStep_LOGIN_STEP_BROWSER, Url: x.url}, nil
	}
	x := h.googleLogins.get()
	if x == nil {
		return nil, precondition("the login ended: sign in with Google again")
	}
	select {
	case <-x.change:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(stepWait):
		return &tuttiv1.ConnectAccountResponse{Next: tuttiv1.LoginStep_LOGIN_STEP_BROWSER, Url: x.url}, nil
	}
	if x.err != nil || x.code == "" {
		h.googleLogins.take(x)
		return &tuttiv1.ConnectAccountResponse{}, x.err
	}
	if code == "" {
		return &tuttiv1.ConnectAccountResponse{Next: tuttiv1.LoginStep_LOGIN_STEP_CODE}, nil
	}
	if err := h.googleLogins.check(x, code); err != nil {
		return nil, err
	}
	if !h.googleLogins.take(x) {
		return nil, precondition("a different login started")
	}
	return &tuttiv1.ConnectAccountResponse{}, h.saveGoogle(ctx, x)
}

func (h *Hub) saveGoogle(ctx context.Context, x *googleLogin) error {
	l := h.google.Use(x.login)
	l.Dial = h.dial
	if err := email.Check(ctx, l); err != nil {
		return err
	}
	return h.saveLogin(ctx, email.New(l), l.Address, x.account, l)
}

// googleHub finds the user who started a sign-in.
func (s *Server) googleHub(state string) (*Hub, *googleLogin) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.users {
		if x := u.hub.googleLogins.get(); x != nil && subtle.ConstantTimeCompare([]byte(x.state), []byte(state)) == 1 {
			return u.hub, x
		}
	}
	return nil, nil
}

// googlePage receives the browser from Google. The session does not come with
// a visit from a different site, so the page sends the same values again.
func googlePage(w http.ResponseWriter, r *http.Request) {
	field := func(name string) string {
		return `<input type="hidden" name="` + name + `" value="` + html.EscapeString(r.URL.Query().Get(name)) + `">`
	}
	writeGoogle(w, `<form method="post" action="`+GooglePath+`">`+field("state")+field("code")+field("error")+
		`<p>One moment, please.</p><noscript><button>Continue</button></noscript></form><script>document.forms[0].submit()</script>`)
}

// googleBack completes the sign-in. All the answers have the code 200, because
// a server on the internet can block a device with many errors.
func (s *Server) googleBack(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	h, x := s.googleHub(r.PostFormValue("state"))
	if h == nil {
		writeGoogle(w, "<h1>This sign-in ended</h1><p>Go back to Tutti and start again.</p>")
		return
	}
	select {
	case <-x.change:
		writeGoogle(w, "<h1>This page did its work already</h1><p>Go back to Tutti.</p>")
		return
	default:
	}
	user, err := s.session(r.Context(), visitorOf(r.Context()).token)
	same := err == nil && user.Id == h.ownerID
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	text, first := h.finishGoogle(ctx, x, r.PostFormValue("code"), r.PostFormValue("error"), same)
	if !first {
		text = "<h1>This page did its work already</h1><p>Go back to Tutti.</p>"
	}
	writeGoogle(w, text)
}

// finishGoogle returns the text for the browser. first is false when a
// different request did the work.
func (h *Hub) finishGoogle(ctx context.Context, x *googleLogin, code, refused string, same bool) (text string, first bool) {
	h.googleMu.Lock()
	defer h.googleMu.Unlock()
	select {
	case <-x.change:
		return "", false
	default:
	}
	defer close(x.change)
	if code == "" || refused != "" {
		x.err = invalid("you did not permit the access on the page of Google")
	} else {
		x.login, x.err = h.google.Finish(ctx, code, x.name)
	}
	if x.err == nil && same {
		x.err = h.saveGoogle(ctx, x)
	}
	switch {
	case x.err != nil:
		slog.Warn("a sign-in with Google failed", "error", x.err)
		return "<h1>The account is not connected</h1><p>" + html.EscapeString(x.err.Error()) + "</p><p>Go back to Tutti and start again.</p>", true
	case same:
		return "<h1>Connected</h1><p>" + html.EscapeString(x.login.Address) + " is in Tutti now. You can close this page.</p>", true
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		x.err = errors.New("this computer gives no random number")
		return "<h1>The account is not connected</h1>", true
	}
	x.code = fmt.Sprintf("%06d", n)
	return "<h1>" + x.code[:3] + " " + x.code[3:] + "</h1><p>Enter this code in Tutti to connect " + html.EscapeString(x.login.Address) +
		".</p><p>If you did not start this in your own Tutti, close this page and give the code to nobody.</p>", true
}

func writeGoogle(w http.ResponseWriter, body string) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "same-origin") // The address has the code of Google.
	header.Set("X-Frame-Options", "DENY")
	_, _ = w.Write([]byte(`<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>Tutti</title>` +
		`<style>body{font:17px/1.5 system-ui;max-width:26rem;margin:20vh auto;padding:0 1.5rem;color-scheme:light dark}h1{font-size:1.8rem}</style>` + body))
}
