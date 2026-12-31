package hub

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/email"
)

var errNoGoogle = precondition("this hub has no registration at Google: docs/human-steps.md tells how to get one")

// googleLogin connects the mail of a user.
type googleLogin struct {
	*trip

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
		way := newTrip()
		x := &googleLogin{trip: way, url: h.google.Page(way.state, strings.TrimSpace(in.Address)), name: strings.TrimSpace(in.Name), account: name}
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
	if errors.Is(err, errTripCode) {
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

func (h *Hub) finishGoogle(ctx context.Context, x *googleLogin, code string, same bool) string {
	texts := tripTexts{
		done:   "<h1>Connected</h1><p>%s is in Tutti now. You can close this page.</p>",
		code:   "Enter this code in Tutti to connect %s.",
		failed: "The account is not connected",
	}
	return x.back(same, texts, func() (_ string, err error) {
		if code == "" {
			return "", errTripRefused
		}
		if x.login, err = h.google.Finish(ctx, code, x.name); err == nil && same {
			err, x.saved = h.saveGoogle(ctx, x), true
		}
		return x.login.Address, err
	})
}
