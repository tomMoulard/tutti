package hub

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"html"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/apple"
)

const (
	tripLife  = 10 * time.Minute
	tripTries = 5
	// GooglePath is the page of the hub that Google opens after a sign-in.
	GooglePath = "/google"
	// ApplePath is the same for Apple, which sends a form.
	ApplePath = "/apple"
	// appleBack takes the values of this form from the hub's own page.
	appleBack = ApplePath + "/back"
)

var (
	errTripRefused = invalid("you did not permit the access")
	errTripCode    = invalid("this is not the code of the page")
	errTripCodes   = precondition("too many wrong codes: start again")
)

// trip is one visit of the page of Google or Apple. This service sends the
// browser back to the hub, and this browser is possibly not the one with Tutti:
// an app opens the page outside. A stranger can also send the page to a person,
// to get what this person permits. So the trip ends alone only in a browser that
// proves who it is. Each other browser shows a code for Tutti. The stranger can
// send the same person again and again, with new tries each time, so the code is
// long.
type trip struct {
	state string
	ends  time.Time
	// change closes when the browser comes back.
	change chan struct{}

	mu    sync.Mutex
	code  string // What the user must still enter, or empty.
	tries int
	err   error
}

func newTrip() *trip {
	return &trip{state: rand.Text(), ends: time.Now().Add(tripLife), change: make(chan struct{})}
}

func (t *trip) isFor(state string) bool {
	return subtle.ConstantTimeCompare([]byte(t.state), []byte(state)) == 1
}

// wait tells if the browser came back. It waits some seconds for it.
func (t *trip) wait(ctx context.Context) (bool, error) {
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
func (t *trip) pass(code string) (asks bool, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	code = strings.ReplaceAll(code, " ", "")
	switch {
	case t.err != nil || t.code == "":
		return false, t.err
	case t.tries >= tripTries:
		return false, errTripCodes
	case code == "":
		return true, nil
	case subtle.ConstantTimeCompare([]byte(code), []byte(t.code)) == 1:
		t.code = ""
		return false, nil
	}
	if t.tries++; t.tries >= tripTries {
		return false, errTripCodes
	}
	return false, errTripCode
}

// tripTexts are the texts of the page after a trip. Each "%s" is the address
// of the account.
type tripTexts struct{ done, code, failed string }

// back does the work of a trip one time, and returns the text for the browser.
// The work gives the address of the account. same tells that this browser is
// the one of the user in Tutti, so it needs no code.
func (t *trip) back(same bool, texts tripTexts, work func() (string, error)) string {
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
		slog.Warn("a sign-in failed", "error", err)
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

// sentBack receives the browser from Google or Apple. The session does not come
// with a visit from a different site, so the page sends the same values again,
// to next.
func sentBack(next string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxVisitor)
		field := func(name, value string) string {
			return `<input type="hidden" name="` + name + `" value="` + html.EscapeString(value) + `">`
		}
		writeTrip(w, `<form method="post" action="`+next+`">`+field("state", r.FormValue("state"))+field("code", r.FormValue("code"))+
			field("error", r.FormValue("error"))+field("name", apple.NameIn(r.FormValue("user")))+
			`<p>One moment, please.</p><noscript><button>Continue</button></noscript></form><script>document.forms[0].submit()</script>`)
	}
}

// tripBack completes a trip. All the answers have the code 200, because a
// server on the internet can block a device with many errors.
func (s *Server) tripBack(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxVisitor)
	state, code := r.PostFormValue("state"), r.PostFormValue("code")
	if r.PostFormValue("error") != "" {
		code = ""
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	if x := s.visits.find(state); x != nil {
		writeTrip(w, s.finishVisit(ctx, x, code, r.PostFormValue("name")))
		return
	}
	if h, x := s.googleMail(state); x != nil {
		user, err := s.session(ctx, visitorOf(ctx).token)
		writeTrip(w, h.finishGoogle(ctx, x, code, err == nil && user.Id == h.ownerID))
		return
	}
	writeTrip(w, "<h1>This sign-in ended</h1><p>Go back to Tutti and start again.</p>")
}

func writeTrip(w http.ResponseWriter, body string) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "same-origin") // The address has the code of the service.
	header.Set("X-Frame-Options", "DENY")
	//nolint:gosec // Each value in the body is escaped.
	_, _ = w.Write([]byte(`<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>Tutti</title>` +
		`<style>body{font:17px/1.5 system-ui;max-width:26rem;margin:20vh auto;padding:0 1.5rem;color-scheme:light dark}h1{font-size:1.8rem}</style>` + body))
}
