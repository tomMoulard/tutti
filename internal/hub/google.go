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

var (
	errNoGoogle      = precondition("this hub has no registration at Google: docs/human-steps.md tells how to get one")
	errGoogleRefused = invalid("you did not permit the access on the page of Google")
	errGoogleCode    = invalid("this is not the code of the page")
	errGoogleCodes   = precondition("too many wrong codes: start again with Google")
)

// googleTrip is one visit of the page of Google. Google sends the browser back
// to the hub, and this browser is possibly not the one with Tutti: an app opens
// the page outside. A stranger can also send the page to a person, to get what
// this person permits. So the trip ends alone only in a browser that proves who
// it is. Each other browser shows a code for Tutti. The stranger can send the
// same person again and again, with new tries each time, so the code is long.
type googleTrip struct {
	state string
	ends  time.Time
	// change closes when the browser comes back.
	change chan struct{}

	mu    sync.Mutex
	code  string // What the user must still enter, or empty.
	tries int
	err   error
}

func newGoogleTrip() *googleTrip {
	return &googleTrip{state: rand.Text(), ends: time.Now().Add(googleLife), change: make(chan struct{})}
}

func (t *googleTrip) isFor(state string) bool {
	return subtle.ConstantTimeCompare([]byte(t.state), []byte(state)) == 1
}

// wait tells if the browser came back. It waits some seconds for it.
func (t *googleTrip) wait(ctx context.Context) (bool, error) {
	select {
	case <-t.change:
		return true, nil
	case <-ctx.Done():
		return false, ctx.Err()
	case <-time.After(stepWait):
		return false, nil
	}
}

// pass tells if the user must still enter the code of the page. A right code
// counts for the rest of the trip, and too many wrong ones end it.
func (t *googleTrip) pass(code string) (asks bool, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	code = strings.ReplaceAll(code, " ", "")
	switch {
	case t.err != nil || t.code == "":
		return false, t.err
	case t.tries >= googleTries:
		return false, errGoogleCodes
	case code == "":
		return true, nil
	case subtle.ConstantTimeCompare([]byte(code), []byte(t.code)) == 1:
		t.code = ""
		return false, nil
	}
	if t.tries++; t.tries >= googleTries {
		return false, errGoogleCodes
	}
	return false, errGoogleCode
}

// googleTexts are the texts of the page after a trip. Each "%s" is the address
// of the Google account.
type googleTexts struct{ done, code, failed string }

// back does the work of a trip one time, and returns the text for the browser.
// The work gives the address of the account. same tells that this browser is
// the one of the user in Tutti, so it needs no code.
func (t *googleTrip) back(same bool, texts googleTexts, work func() (string, error)) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	select {
	case <-t.change:
		return "<h1>This page did its work already</h1><p>Go back to Tutti.</p>"
	default:
	}
	defer close(t.change)
	address, err := work()
	if err != nil {
		t.err = err
		slog.Warn("a sign-in with Google failed", "error", err)
		return "<h1>" + texts.failed + "</h1><p>" + html.EscapeString(err.Error()) + "</p><p>Go back to Tutti and start again.</p>"
	}
	address = html.EscapeString(address)
	if same {
		return fmt.Sprintf(texts.done, address)
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(100_000_000)) // Never returns an error.
	t.code = fmt.Sprintf("%08d", n)
	return "<h1>" + t.code[:4] + " " + t.code[4:] + "</h1><p>" + fmt.Sprintf(texts.code, address) +
		"</p><p>If you did not start this in your own Tutti, close this page and give the code to nobody.</p>"
}

// googleLogin connects the mail of a user.
type googleLogin struct {
	*googleTrip

	url, name string
	account   string // The name of the account in Tutti.

	// These have a value after the change.
	login email.Login
	saved bool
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
	if g.now != x {
		return false
	}
	g.now = nil
	return true
}

// connectGoogle starts a sign-in, waits for its end, or gets its code.
func (h *Hub) connectGoogle(ctx context.Context, name string, in *tuttiv1.GoogleLogin) (*tuttiv1.ConnectAccountResponse, error) {
	if h.google == nil {
		return nil, errNoGoogle
	}
	if !in.Wait && in.Code == "" {
		trip := newGoogleTrip()
		x := &googleLogin{googleTrip: trip, url: h.google.Page(trip.state, strings.TrimSpace(in.Address)), name: strings.TrimSpace(in.Name), account: name}
		h.googleLogins.mu.Lock()
		h.googleLogins.now = x
		h.googleLogins.mu.Unlock()
		return &tuttiv1.ConnectAccountResponse{Next: tuttiv1.LoginStep_LOGIN_STEP_BROWSER, Url: x.url}, nil
	}
	x := h.googleLogins.get()
	if x == nil {
		return nil, precondition("the login ended: sign in with Google again")
	}
	isBack, err := x.wait(ctx)
	if err != nil {
		return nil, err
	}
	if !isBack {
		return &tuttiv1.ConnectAccountResponse{Next: tuttiv1.LoginStep_LOGIN_STEP_BROWSER, Url: x.url}, nil
	}
	asks, err := x.pass(in.Code)
	if asks {
		return &tuttiv1.ConnectAccountResponse{Next: tuttiv1.LoginStep_LOGIN_STEP_CODE}, nil
	}
	if errors.Is(err, errGoogleCode) {
		return nil, err
	}
	first := h.googleLogins.take(x)
	if err != nil {
		return nil, err
	}
	if x.saved {
		return &tuttiv1.ConnectAccountResponse{}, nil
	}
	if !first {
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

// googleMail finds the user who connects a mail account with this trip.
func (s *Server) googleMail(state string) (*Hub, *googleLogin) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.users {
		if x := u.hub.googleLogins.get(); x != nil && x.isFor(state) {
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

// googleBack completes a trip. All the answers have the code 200, because a
// server on the internet can block a device with many errors.
func (s *Server) googleBack(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	state, code := r.PostFormValue("state"), r.PostFormValue("code")
	if r.PostFormValue("error") != "" {
		code = ""
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	if x := s.googleVisits.find(state); x != nil {
		writeGoogle(w, s.finishVisit(ctx, x, code))
		return
	}
	if h, x := s.googleMail(state); x != nil {
		user, err := s.session(ctx, visitorOf(ctx).token)
		writeGoogle(w, h.finishGoogle(ctx, x, code, err == nil && user.Id == h.ownerID))
		return
	}
	writeGoogle(w, "<h1>This sign-in ended</h1><p>Go back to Tutti and start again.</p>")
}

func (h *Hub) finishGoogle(ctx context.Context, x *googleLogin, code string, same bool) string {
	texts := googleTexts{
		done:   "<h1>Connected</h1><p>%s is in Tutti now. You can close this page.</p>",
		code:   "Enter this code in Tutti to connect %s.",
		failed: "The account is not connected",
	}
	return x.back(same, texts, func() (_ string, err error) {
		if code == "" {
			return "", errGoogleRefused
		}
		if x.login, err = h.google.Finish(ctx, code, x.name); err == nil && same {
			err, x.saved = h.saveGoogle(ctx, x), true
		}
		return x.login.Address, err
	})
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
