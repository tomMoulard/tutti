package hub

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// A visitor needs no session to start a visit, so the hub keeps only some.
	maxVisits = 10_000
	// maxVisitsBySource is for one user, or for one site of visitors.
	maxVisitsBySource = 10
	// confirmTime is how long a user without a password is confirmed.
	confirmTime = 5 * time.Minute
)

var (
	errLoginEnded   = precondition("the login ended: start it again")
	errManyVisits   = connect.NewError(connect.CodeResourceExhausted, errors.New("many logins wait now: try again in 10 minutes"))
	errConfirm      = connect.NewError(connect.CodePermissionDenied, errors.New("confirm that it is you first"))
	errNeedPassword = precondition("set a password first: without it, you cannot log in again")
)

// loginService proves to the hub who a person is: Google or Apple.
type loginService interface {
	// LoginPage returns the page of the service for a person.
	LoginPage(state, nonce, verifier string) string
	// Who changes the code that the service gave to the browser into the person.
	Who(ctx context.Context, code, nonce, verifier string) (core.LoginClaims, error)
}

// serviceName is the name of a service in a text.
func serviceName(with tuttiv1.LoginWith) string {
	if with == tuttiv1.LoginWith_LOGIN_WITH_APPLE {
		return core.Apple.Name
	}
	return core.Google.Name
}

// subject returns the ID of the user at a service, or nil.
func subject(o db.Owner, with tuttiv1.LoginWith) *string {
	if with == tuttiv1.LoginWith_LOGIN_WITH_APPLE {
		return o.AppleSub
	}
	return o.GoogleSub
}

// visit is a trip for the login to Tutti. A cookie of the browser that started it
// holds its key, and only this browser gets the session.
type visit struct {
	*trip

	with            tuttiv1.LoginWith
	service         loginService
	from            string // The user, or the site of a visitor.
	nonce, verifier string
	ownerID         string // The user who started it, or empty for a visitor.
	confirms        bool   // The user has an account of the service already.

	who core.LoginClaims // It has a value after the change.
	// last lets one request at a time complete the visit.
	last sync.Mutex
}

// visits holds the visits in progress, by the hash of their key.
type visits struct {
	mu   sync.Mutex
	open map[string]*visit
	// confirmed has the end of each confirmation, by the hash of the session.
	confirmed map[string]time.Time
}

// add returns the key of a visit. A browser has one visit, so a new one
// replaces the visit of its old key.
func (o *visits) add(x *visit, old string) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.open, string(hashToken(old)))
	now, same, visitors := time.Now(), 0, 0
	maps.DeleteFunc(o.open, func(_ string, v *visit) bool { return now.After(v.ends) })
	for _, v := range o.open {
		if v.from == x.from {
			same++
		}
		if v.ownerID == "" {
			visitors++
		}
	}
	if same >= maxVisitsBySource || x.ownerID == "" && visitors >= maxVisits {
		return "", errManyVisits
	}
	if o.open == nil {
		o.open = map[string]*visit{}
	}
	key := rand.Text()
	o.open[string(hashToken(key))] = x
	return key, nil
}

// get returns the visit of a browser, or nil.
func (o *visits) get(key string) *visit {
	o.mu.Lock()
	defer o.mu.Unlock()
	x := o.open[string(hashToken(key))]
	if x == nil || time.Now().After(x.ends) {
		return nil
	}
	return x
}

// find returns the visit that the service sends back, or nil.
func (o *visits) find(state string) *visit {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, x := range o.open {
		if x.isFor(state) && time.Now().Before(x.ends) {
			return x
		}
	}
	return nil
}

func (o *visits) drop(key string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.open, string(hashToken(key)))
}

// confirm remembers that the user of a session is at the screen.
func (o *visits) confirm(session string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(o.confirmed, func(_ string, end time.Time) bool { return now.After(end) })
	if o.confirmed == nil {
		o.confirmed = map[string]time.Time{}
	}
	o.confirmed[string(hashToken(session))] = now.Add(confirmTime)
}

func (o *visits) isConfirmed(session string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return time.Now().Before(o.confirmed[string(hashToken(session))])
}

// finishVisit asks the service who came back, and returns the text for the
// browser. The name comes from the browser, for a service that tells it there.
func (s *Server) finishVisit(ctx context.Context, x *visit, code, name string) string {
	texts := tripTexts{
		done:   "<h1>Go back to Tutti</h1><p>Tutti continues with %s. You can close this page.</p>",
		code:   "Enter this code in Tutti to continue with %s. A person with this code can read your messages.",
		failed: "You are not logged in",
	}
	same := s.visits.get(visitorOf(ctx).visit) == x
	return x.back(same, texts, func() (_ string, err error) {
		if code == "" {
			return "", errTripRefused
		}
		x.who, err = x.service.Who(ctx, code, x.nonce, x.verifier)
		x.who.Name = cmp.Or(x.who.Name, name)
		return x.who.Address, err
	})
}

// service returns the registration of this hub at a service, or nil when the
// browser of this visitor cannot come back from it.
func (a accounts) service(ctx context.Context, with tuttiv1.LoginWith) loginService {
	google, apple := a.s.cfg.Google, a.s.cfg.AppleLogin
	switch {
	case with == tuttiv1.LoginWith_LOGIN_WITH_GOOGLE && google != nil && comesBack(ctx, google.Redirect):
		return google
	case with == tuttiv1.LoginWith_LOGIN_WITH_APPLE && apple != nil && comesBack(ctx, apple.Redirect):
		return apple
	}
	return nil
}

// comesBack tells if the page after a sign-in opens the hub for this visitor. A
// service opens only the address of the registration. At home this is
// "localhost", which is a different computer for a phone.
func comesBack(ctx context.Context, page string) bool {
	redirect, err := url.Parse(page)
	if err != nil {
		return false
	}
	here := url.URL{Host: visitorOf(ctx).host}
	from, to := here.Hostname(), redirect.Hostname()
	return from == to || isThisComputer(from) && isThisComputer(to)
}

func isThisComputer(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && ip.IsLoopback()
}

// StartLogin implements the API.
func (a accounts) StartLogin(ctx context.Context, r *tuttiv1.StartLoginRequest) (*tuttiv1.StartLoginResponse, error) {
	service := a.service(ctx, r.With)
	if service == nil {
		return nil, precondition("this server has no registration for this login: docs/human-steps.md tells how to get one")
	}
	v := visitorOf(ctx)
	x := &visit{trip: newTrip(), with: r.With, service: service, from: v.site, nonce: rand.Text(), verifier: rand.Text() + rand.Text()}
	u, err := a.user(ctx)
	if err == nil {
		x.ownerID, x.from = u.Id, u.Id
		x.confirms, err = a.mayConnect(ctx, u.Id, r.With, r.Password)
	} else if errors.Is(err, errLogIn) {
		err = nil // A visitor.
	}
	if err != nil {
		return nil, err
	}
	key, err := a.s.visits.add(x, v.visit)
	if err != nil {
		return nil, err
	}
	setCookie(ctx, v.visitCookie(), key, tripLife)
	return &tuttiv1.StartLoginResponse{Url: service.LoginPage(x.state, x.nonce, x.verifier)}, nil
}

// mayConnect asks for the password before a user connects an account of a
// service, because this account then logs in as the user. A user who has one
// already can only confirm it.
func (a accounts) mayConnect(ctx context.Context, ownerID string, with tuttiv1.LoginWith, password string) (confirms bool, err error) {
	o, err := a.s.q.GetOwner(ctx, ownerID)
	if err != nil || subject(o, with) != nil {
		return true, err
	}
	return false, a.checkPassword(ctx, ownerID, password)
}

// FinishLogin implements the API.
func (a accounts) FinishLogin(ctx context.Context, r *tuttiv1.FinishLoginRequest) (*tuttiv1.FinishLoginResponse, error) {
	v := visitorOf(ctx)
	x := a.s.visits.get(v.visit)
	if x == nil {
		return nil, errLoginEnded
	}
	isBack, err := x.wait(ctx)
	if err != nil {
		return nil, err
	}
	if !isBack {
		return &tuttiv1.FinishLoginResponse{Next: tuttiv1.EntryStep_ENTRY_STEP_BROWSER}, nil
	}
	asks, err := x.pass(r.Code)
	if asks {
		return &tuttiv1.FinishLoginResponse{Next: tuttiv1.EntryStep_ENTRY_STEP_CODE}, nil
	}
	if err != nil {
		if !errors.Is(err, errTripCode) {
			a.s.visits.drop(v.visit)
		}
		return nil, err
	}
	x.last.Lock()
	defer x.last.Unlock()
	if a.s.visits.get(v.visit) != x {
		return nil, errLoginEnded
	}
	u, err := a.enterWithService(ctx, x, r.Name)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return &tuttiv1.FinishLoginResponse{Next: tuttiv1.EntryStep_ENTRY_STEP_NAME, Name: x.who.Name}, nil
	}
	a.s.visits.drop(v.visit)
	setCookie(ctx, v.visitCookie(), "", 0)
	return &tuttiv1.FinishLoginResponse{User: u}, nil
}

// enterWithService completes a visit. It returns no user when a new one needs a
// name. It never looks for a user with the same address or the same name,
// because these prove nothing about the user of Tutti.
func (a accounts) enterWithService(ctx context.Context, x *visit, name string) (*tuttiv1.User, error) {
	if x.ownerID != "" {
		return a.connectLogin(ctx, x)
	}
	p := serviceProof(x.with, x.who)
	prove := func() (proof, error) { return p, nil }
	o, err := a.s.q.FindOwnerByLogin(ctx, db.FindOwnerByLoginParams{GoogleSub: p.googleSub, AppleSub: p.appleSub})
	known := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	first, err := a.s.q.GetOwner(ctx, FirstUser)
	if err != nil {
		return nil, err
	}
	entry := core.EnterWithService(known, hasLogin(first), first.SignUpClosed)
	switch {
	case entry == core.EntryLogIn:
		_, err = a.logIn(ctx, o.ID)
		return protoUser(o.ID, o.Name), err
	case entry == core.EntryRefused:
		return nil, errStranger(x.with)
	case name == "":
		return nil, nil
	case entry == core.EntryFirst:
		return a.setUp(ctx, name, prove)
	}
	return a.signUp(ctx, name, prove)
}

// errStranger is for a person without a user while new people cannot join.
func errStranger(with tuttiv1.LoginWith) error {
	name := serviceName(with)
	return connect.NewError(connect.CodePermissionDenied, fmt.Errorf("no user has this %s account, and new people cannot join this server. If you have an account, log in with your password and connect %s in the settings", name, name))
}

// connectLogin gives the account of the service to the user who started the
// visit, or confirms this user.
func (a accounts) connectLogin(ctx context.Context, x *visit) (*tuttiv1.User, error) {
	u, err := a.user(ctx)
	if err != nil {
		return nil, err
	}
	if u.Id != x.ownerID {
		return nil, errLoginEnded
	}
	if x.confirms {
		o, err := a.s.q.GetOwner(ctx, u.Id)
		if err != nil {
			return nil, err
		}
		if known := subject(o, x.with); known == nil || *known != x.who.Subject {
			return nil, connect.NewError(connect.CodePermissionDenied, fmt.Errorf("this is not your %s account in Tutti", serviceName(x.with)))
		}
		a.s.visits.confirm(visitorOf(ctx).token)
		return u, nil
	}
	p := serviceProof(x.with, x.who)
	n, err := a.s.q.ConnectLogin(ctx, db.ConnectLoginParams{ID: u.Id, GoogleSub: p.googleSub, GoogleAddress: p.googleAddress, AppleSub: p.appleSub, AppleAddress: p.appleAddress})
	if err == nil && n == 0 {
		err = errLoginEnded // A different device connected an account in the meantime.
	}
	return u, inUse(err)
}

// DisconnectLogin implements the API.
func (a accounts) DisconnectLogin(ctx context.Context, r *tuttiv1.DisconnectLoginRequest) (*tuttiv1.DisconnectLoginResponse, error) {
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
	if err := a.s.q.DisconnectLogin(ctx, db.DisconnectLoginParams{
		ID: u.Id, Google: r.With == tuttiv1.LoginWith_LOGIN_WITH_GOOGLE, Apple: r.With == tuttiv1.LoginWith_LOGIN_WITH_APPLE,
	}); err != nil {
		return nil, err
	}
	return &tuttiv1.DisconnectLoginResponse{}, a.endSessions(ctx, u.Id, hashToken(visitorOf(ctx).token))
}
