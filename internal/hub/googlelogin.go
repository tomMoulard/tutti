package hub

import (
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/email"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// A visitor needs no session to start a visit, so the hub keeps only some.
	maxGoogleVisits = 10_000
	// maxVisitsBySource is for one user, or for one site of visitors.
	maxVisitsBySource = 10
	// confirmTime is how long a user without a password is confirmed.
	confirmTime = 5 * time.Minute
)

var (
	errGoogleEnded  = precondition("the login ended: continue with Google again")
	errManyVisits   = connect.NewError(connect.CodeResourceExhausted, errors.New("many logins with Google wait now: try again in 10 minutes"))
	errGoogleInUse  = connect.NewError(connect.CodeAlreadyExists, errors.New("a different user has this Google account"))
	errGoogleClosed = connect.NewError(connect.CodePermissionDenied, errors.New("no user has this Google account, and new people cannot join this server. If you have an account, log in with your password and connect Google in the settings"))
	errOtherGoogle  = connect.NewError(connect.CodePermissionDenied, errors.New("this is not your Google account in Tutti"))
	errConfirm      = connect.NewError(connect.CodePermissionDenied, errors.New("confirm with Google first"))
	errNeedPassword = precondition("set a password first: without Google and a password, you cannot log in again")
)

// googleVisit is a trip to Google for the login to Tutti. A cookie of the
// browser that started it holds its key, and only this browser gets the session.
type googleVisit struct {
	*googleTrip

	from            string // The user, or the site of a visitor.
	nonce, verifier string
	ownerID         string // The user who started it, or empty for a visitor.
	confirms        bool   // The user has a Google account already.

	who core.GoogleClaims // It has a value after the change.
	// last lets one request at a time complete the visit.
	last sync.Mutex
}

// googleVisits holds the visits in progress, by the hash of their key.
type googleVisits struct {
	mu   sync.Mutex
	open map[string]*googleVisit
	// confirmed has the end of each confirmation, by the hash of the session.
	confirmed map[string]time.Time
}

// add returns the key of a visit. A browser has one visit, so a new one
// replaces the visit of its old key.
func (g *googleVisits) add(x *googleVisit, old string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.open, string(hashToken(old)))
	now, same, visitors := time.Now(), 0, 0
	maps.DeleteFunc(g.open, func(_ string, v *googleVisit) bool { return now.After(v.ends) })
	for _, v := range g.open {
		if v.from == x.from {
			same++
		}
		if v.ownerID == "" {
			visitors++
		}
	}
	if same >= maxVisitsBySource || x.ownerID == "" && visitors >= maxGoogleVisits {
		return "", errManyVisits
	}
	if g.open == nil {
		g.open = map[string]*googleVisit{}
	}
	key := rand.Text()
	g.open[string(hashToken(key))] = x
	return key, nil
}

// get returns the visit of a browser, or nil.
func (g *googleVisits) get(key string) *googleVisit {
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.open[string(hashToken(key))]
	if x == nil || time.Now().After(x.ends) {
		return nil
	}
	return x
}

// find returns the visit that Google sends back, or nil.
func (g *googleVisits) find(state string) *googleVisit {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, x := range g.open {
		if x.isFor(state) && time.Now().Before(x.ends) {
			return x
		}
	}
	return nil
}

func (g *googleVisits) drop(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.open, string(hashToken(key)))
}

// confirm remembers that the user of a session is at the screen.
func (g *googleVisits) confirm(session string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(g.confirmed, func(_ string, end time.Time) bool { return now.After(end) })
	if g.confirmed == nil {
		g.confirmed = map[string]time.Time{}
	}
	g.confirmed[string(hashToken(session))] = now.Add(confirmTime)
}

func (g *googleVisits) isConfirmed(session string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return time.Now().Before(g.confirmed[string(hashToken(session))])
}

// finishVisit asks Google who came back, and returns the text for the browser.
func (s *Server) finishVisit(ctx context.Context, x *googleVisit, code string) string {
	texts := googleTexts{
		done:   "<h1>Go back to Tutti</h1><p>Tutti continues with %s. You can close this page.</p>",
		code:   "Enter this code in Tutti to continue with %s. A person with this code can read your messages.",
		failed: "You are not logged in",
	}
	same := s.googleVisits.get(visitorOf(ctx).google) == x
	return x.back(same, texts, func() (_ string, err error) {
		if code == "" {
			return "", errGoogleRefused
		}
		x.who, err = s.cfg.Google.Who(ctx, code, x.nonce, x.verifier)
		return x.who.Address, err
	})
}

// google returns the registration at Google, or nil when the browser of this
// visitor cannot come back. Google opens only the address of the registration.
// At home this is "localhost", which is a different computer for a phone.
func (a accounts) google(ctx context.Context) *email.Google {
	g := a.s.cfg.Google
	if g == nil {
		return nil
	}
	redirect, err := url.Parse(g.Redirect)
	if err != nil {
		return nil
	}
	here := url.URL{Host: visitorOf(ctx).host}
	from, to := here.Hostname(), redirect.Hostname()
	if from == to || isThisComputer(from) && isThisComputer(to) {
		return g
	}
	return nil
}

func isThisComputer(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && ip.IsLoopback()
}

// StartGoogle implements the API.
func (a accounts) StartGoogle(ctx context.Context, r *tuttiv1.StartGoogleRequest) (*tuttiv1.StartGoogleResponse, error) {
	google := a.google(ctx)
	if google == nil {
		return nil, errNoGoogle
	}
	v := visitorOf(ctx)
	x := &googleVisit{googleTrip: newGoogleTrip(), from: v.site, nonce: rand.Text(), verifier: rand.Text() + rand.Text()}
	u, err := a.user(ctx)
	if err == nil {
		x.ownerID, x.from = u.Id, u.Id
		x.confirms, err = a.mayConnect(ctx, u.Id, r.Password)
	} else if errors.Is(err, errLogIn) {
		err = nil // A visitor.
	}
	if err != nil {
		return nil, err
	}
	key, err := a.s.googleVisits.add(x, v.google)
	if err != nil {
		return nil, err
	}
	setCookie(ctx, v.googleCookie(), key, googleLife)
	return &tuttiv1.StartGoogleResponse{Url: google.LoginPage(x.state, x.nonce, x.verifier)}, nil
}

// mayConnect asks for the password before a user connects a Google account,
// because this account then logs in as the user. A user who has one already
// can only confirm it.
func (a accounts) mayConnect(ctx context.Context, ownerID, password string) (confirms bool, err error) {
	o, err := a.s.q.GetOwner(ctx, ownerID)
	if err != nil || o.GoogleSub != nil {
		return true, err
	}
	return false, a.checkPassword(ctx, ownerID, password)
}

// FinishGoogle implements the API.
func (a accounts) FinishGoogle(ctx context.Context, r *tuttiv1.FinishGoogleRequest) (*tuttiv1.FinishGoogleResponse, error) {
	v := visitorOf(ctx)
	x := a.s.googleVisits.get(v.google)
	if x == nil {
		return nil, errGoogleEnded
	}
	isBack, err := x.wait(ctx)
	if err != nil {
		return nil, err
	}
	if !isBack {
		return &tuttiv1.FinishGoogleResponse{Next: tuttiv1.GoogleStep_GOOGLE_STEP_BROWSER}, nil
	}
	asks, err := x.pass(r.Code)
	if asks {
		return &tuttiv1.FinishGoogleResponse{Next: tuttiv1.GoogleStep_GOOGLE_STEP_CODE}, nil
	}
	if err != nil {
		if !errors.Is(err, errGoogleCode) {
			a.s.googleVisits.drop(v.google)
		}
		return nil, err
	}
	x.last.Lock()
	defer x.last.Unlock()
	if a.s.googleVisits.get(v.google) != x {
		return nil, errGoogleEnded
	}
	u, err := a.enterWithGoogle(ctx, x, r.Name)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return &tuttiv1.FinishGoogleResponse{Next: tuttiv1.GoogleStep_GOOGLE_STEP_NAME, Name: x.who.Name}, nil
	}
	a.s.googleVisits.drop(v.google)
	setCookie(ctx, v.googleCookie(), "", 0)
	return &tuttiv1.FinishGoogleResponse{User: u}, nil
}

// enterWithGoogle completes a visit. It returns no user when a new one needs a
// name. It never looks for a user with the same address or the same name,
// because these prove nothing about the user of Tutti.
func (a accounts) enterWithGoogle(ctx context.Context, x *googleVisit, name string) (*tuttiv1.User, error) {
	if x.ownerID != "" {
		return a.connectGoogle(ctx, x)
	}
	o, err := a.s.q.FindOwnerByGoogle(ctx, x.who.Subject)
	known := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	first, err := a.s.q.GetOwner(ctx, FirstUser)
	if err != nil {
		return nil, err
	}
	entry := core.EnterWithGoogle(known, hasLogin(first), first.SignUpClosed)
	switch {
	case entry == core.GoogleLogIn:
		_, err = a.logIn(ctx, o.ID)
		return protoUser(o.ID, o.Name), err
	case entry == core.GoogleRefused:
		return nil, errGoogleClosed
	case name == "":
		return nil, nil
	case entry == core.GoogleFirst:
		return a.setUp(ctx, name, withGoogle(x.who))
	}
	return a.signUp(ctx, name, withGoogle(x.who))
}

// connectGoogle gives the Google account to the user who started the visit, or
// confirms this user.
func (a accounts) connectGoogle(ctx context.Context, x *googleVisit) (*tuttiv1.User, error) {
	u, err := a.user(ctx)
	if err != nil {
		return nil, err
	}
	if u.Id != x.ownerID {
		return nil, errGoogleEnded
	}
	if x.confirms {
		o, err := a.s.q.GetOwner(ctx, u.Id)
		if err != nil {
			return nil, err
		}
		if o.GoogleSub == nil || *o.GoogleSub != x.who.Subject {
			return nil, errOtherGoogle
		}
		a.s.googleVisits.confirm(visitorOf(ctx).token)
		return u, nil
	}
	n, err := a.s.q.ConnectGoogle(ctx, db.ConnectGoogleParams{ID: u.Id, GoogleSub: x.who.Subject, GoogleAddress: x.who.Address})
	if err == nil && n == 0 {
		err = errGoogleEnded // A different device connected an account in the meantime.
	}
	return u, inUse(err)
}

// DisconnectGoogle implements the API.
func (a accounts) DisconnectGoogle(ctx context.Context, r *tuttiv1.DisconnectGoogleRequest) (*tuttiv1.DisconnectGoogleResponse, error) {
	u, err := a.user(ctx)
	if err != nil {
		return nil, err
	}
	o, err := a.s.q.GetOwner(ctx, u.Id)
	if err != nil {
		return nil, err
	}
	if o.PasswordHash == nil {
		return nil, errNeedPassword
	}
	if err := a.checkPassword(ctx, u.Id, r.Password); err != nil {
		return nil, err
	}
	if err := a.s.q.DisconnectGoogle(ctx, u.Id); err != nil {
		return nil, err
	}
	return &tuttiv1.DisconnectGoogleResponse{}, a.endSessions(ctx, u.Id, hashToken(visitorOf(ctx).token))
}
