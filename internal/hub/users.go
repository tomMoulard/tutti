package hub

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
	"github.com/tomMoulard/tutti/internal/translate"
)

const (
	maxUserName = 64
	// A browser keeps a cookie for 400 days at most.
	sessionTime = 365 * 24 * time.Hour
	// Each hub keeps a connection to the database.
	maxUsers = 50
	// One device can create this number of accounts in this time.
	maxSignUps = 5
	signUpTime = 24 * time.Hour
	// The time of the last request of a session changes after this time only.
	seenStep = 5 * time.Minute
)

var (
	errLogIn       = connect.NewError(connect.CodeUnauthenticated, errors.New("log in first"))
	errWrongLogin  = connect.NewError(connect.CodePermissionDenied, errors.New("the name or the password is not right"))
	errNameInUse   = connect.NewError(connect.CodeAlreadyExists, errors.New("a different user has this name"))
	errOnlyFirst   = connect.NewError(connect.CodePermissionDenied, errors.New("only the first user can manage the accounts"))
	errClosed      = connect.NewError(connect.CodePermissionDenied, errors.New("new people cannot join this server: ask the person who manages it for an account"))
	errManySignUps = connect.NewError(connect.CodeResourceExhausted, errors.New("this device created many accounts: try again tomorrow"))
	errManyGuesses = connect.NewError(connect.CodeResourceExhausted, errors.New("too many wrong passwords, wait 30 seconds"))
)

// visitor is who sends a request.
type visitor struct {
	token  string
	bearer bool // A program sent the token, and not a page.
	// command tells that the program is the command "tutti".
	command bool
	visit   string // The key of the login with Google or Apple in progress.
	cookie  string // The name of the cookie for this address.
	host    string // The address of the hub in this request.
	from    string // The address of the device.
	site    string // The part of this address that one customer of a provider has.
	device  string // The name of the device, for the list of the user.
	public  bool   // The device uses the address on the internet, with HTTPS.
	// The language of the device, for example "French". Empty when it is unknown.
	language string
}

// visitCookie is the name of the cookie with the key of a login with a service.
func (v visitor) visitCookie() string { return v.cookie + "_visit" }

type visitorKey struct{}

// newVisitor reads the session of a request. All the ports of a computer share
// their cookies, so the name of the cookie holds the port. Thus the login of
// the development hub does not replace the login of the real one. On the
// internet, the prefix "__Host-" stops a cookie from a different site of the
// same domain. There, each connection comes from the proxy, which adds the
// address of the device at the end of a header.
func newVisitor(r *http.Request, public bool) visitor {
	_, port, _ := net.SplitHostPort(r.Host)
	v := visitor{host: r.Host, cookie: "tutti_" + port, public: public, device: core.DeviceName(r.UserAgent()), language: translate.FromHeader(r.Header.Get("Accept-Language"))}
	v.from, _, _ = net.SplitHostPort(r.RemoteAddr)
	if public {
		v.cookie = "__Host-tutti"
		if all := r.Header.Get("X-Forwarded-For"); all != "" {
			v.from = strings.TrimSpace(all[strings.LastIndex(all, ",")+1:])
		}
	}
	v.from, v.site = network(v.from, 64), network(v.from, 48)
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		v.token, v.bearer, v.command = token, true, r.UserAgent() == core.CommandAgent
	} else if c, err := r.Cookie(v.cookie); err == nil {
		v.token = c.Value
	}
	if c, err := r.Cookie(v.visitCookie()); err == nil {
		v.visit = c.Value
	}
	return v
}

// network returns the first bits of an address with IPv6, and a complete address
// with IPv4. A device selects the last 64 bits of its address, and a provider can
// give all the networks with the same first 48 bits to one customer.
func network(address string, bits int) string {
	ip, err := netip.ParseAddr(address)
	if err != nil || ip.Unmap().Is4() {
		return address
	}
	return netip.PrefixFrom(ip.WithZone(""), bits).Masked().String()
}

func visitorOf(ctx context.Context) visitor {
	v, _ := ctx.Value(visitorKey{}).(visitor)
	return v
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// OpenSession logs in a user without a password and returns the token.
func (s *Server) OpenSession(ctx context.Context, ownerID string) (string, error) {
	token := rand.Text()
	return token, s.q.CreateSession(ctx, db.CreateSessionParams{TokenHash: hashToken(token), OwnerID: ownerID, Device: visitorOf(ctx).device})
}

// session returns the user of a token.
func (s *Server) session(ctx context.Context, token string) (*tuttiv1.User, error) {
	if token == "" {
		return nil, errLogIn
	}
	o, err := s.q.FindSession(ctx, db.FindSessionParams{TokenHash: hashToken(token), After: time.Now().Add(-sessionTime)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errLogIn
	}
	if err == nil && time.Since(o.SeenAt) > seenStep {
		err = s.q.SeeSession(ctx, db.SeeSessionParams{TokenHash: hashToken(token), Device: visitorOf(ctx).device})
	}
	return protoUser(o.ID, o.Name), err
}

func protoUser(id, name string) *tuttiv1.User {
	return &tuttiv1.User{Id: id, Name: name, Admin: id == FirstUser}
}

// forUser gives a request to the hub of its user.
func (s *Server) forUser(w http.ResponseWriter, r *http.Request) {
	token := visitorOf(r.Context()).token
	ctx, done := s.devices.add(r.Context(), hashToken(token), true)
	defer done()
	user, err := s.session(ctx, token)
	var u *userHub
	if err == nil {
		u, err = s.user(ctx, user.Id)
	}
	if err == nil {
		err = u.hub.permits(ctx, visitorOf(ctx))
	}
	if err == nil {
		// A page that closes was open until now, possibly for days.
		if r.URL.Path == tuttiv1connect.TuttiServiceSubscribeProcedure {
			defer s.leave(ctx, token)
		}
		u.handler.ServeHTTP(w, r.WithContext(ctx))
		return
	}
	if e := connect.NewErrorWriter(); e.IsSupported(r) {
		_ = e.Write(w, r, err)
		return
	}
	http.Error(w, err.Error(), httpStatus(err))
}

// httpStatus returns the number for an error of a request that is not of the API.
func httpStatus(err error) int {
	switch {
	case errors.Is(err, errLogIn):
		return http.StatusUnauthorized
	case connect.CodeOf(err) == connect.CodePermissionDenied:
		return http.StatusForbidden
	}
	return http.StatusInternalServerError
}

// leave saves the time of a session at the end of its page. The context of the
// request ended already.
func (s *Server) leave(ctx context.Context, token string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.q.SeeSession(ctx, db.SeeSessionParams{TokenHash: hashToken(token), Device: visitorOf(ctx).device}); err != nil {
		slog.Warn("cannot save when a device was last seen", "error", err)
	}
}

// seeOpen saves the time of the sessions that have an open page.
func (s *Server) seeOpen(ctx context.Context) error {
	return s.q.SeeSessions(ctx, db.SeeSessionsParams{Open: s.devices.sessions(), Before: time.Now().Add(-seenStep)})
}

// maxGuessers is the number of devices with a wrong password that the hub
// keeps in memory.
const maxGuessers = 1000

// guesses slows down a device that tries passwords.
type guesses struct {
	mu sync.Mutex
	by map[string]*guess
}

type guess struct {
	// failures counts the wrong passwords for each account.
	failures map[string]int
	retryAt  time.Time
}

// check runs one test at a time, because each one needs much memory. A device
// waits after some wrong passwords, for all the accounts together. A right
// password ends the count of its own account only: a person with an account
// must not get more tries for the account of a different person.
func (g *guesses) check(from, account string, right func() bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.by[from] == nil {
		if g.by == nil {
			g.by = map[string]*guess{}
		}
		if len(g.by) >= maxGuessers {
			// The devices that wait keep their place. Requests from many
			// addresses must not end the wait of the others.
			now := time.Now()
			maps.DeleteFunc(g.by, func(_ string, x *guess) bool { return !now.Before(x.retryAt) })
		}
		if len(g.by) >= maxGuessers {
			return errManyGuesses
		}
		g.by[from] = &guess{failures: map[string]int{}}
	}
	x := g.by[from]
	if time.Now().Before(x.retryAt) {
		return errManyGuesses
	}
	if !right() {
		x.failures[account]++
		all := 0
		for _, n := range x.failures {
			all += n
		}
		if all >= maxFailures {
			clear(x.failures)
			x.retryAt = time.Now().Add(failurePenalty)
		}
		return errWrongLogin
	}
	if delete(x.failures, account); len(x.failures) == 0 {
		delete(g.by, from)
	}
	return nil
}

// signUps limits the accounts that one device creates.
type signUps struct {
	mu sync.Mutex
	by map[string][]time.Time
}

// take counts one account, before the hash of its password, which needs much
// memory. Call the result when the try was no fault of the visitor.
func (s *signUps) take(from string) (giveBack func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := time.Now().Add(-signUpTime)
	for k, times := range s.by {
		if times[len(times)-1].Before(old) {
			delete(s.by, k)
		}
	}
	times := slices.DeleteFunc(s.by[from], old.After)
	if len(times) >= maxSignUps {
		return nil, errManySignUps
	}
	if s.by == nil {
		s.by = map[string][]time.Time{}
	}
	s.by[from] = append(times, time.Now())
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if times := s.by[from]; len(times) > 1 {
			s.by[from] = times[:len(times)-1]
		} else {
			delete(s.by, from)
		}
	}, nil
}

func rightPassword(o db.Owner, password string) bool {
	// A name that does not exist needs the same time, so it stays a secret.
	return subtle.ConstantTimeCompare(hashPassphrase(password, o.PasswordSalt), o.PasswordHash) == 1
}

// hasLogin tells if a person can log in as this user.
func hasLogin(o db.Owner) bool {
	return o.PasswordHash != nil || o.GoogleSub != nil || o.AppleSub != nil
}

// newPasswords makes one hash at a time, because each one needs much memory and
// a visitor can ask for it.
var newPasswords sync.Mutex

func newPassword(password string) (salt, hash []byte, err error) {
	if problem := core.PasswordProblem(password); problem != "" {
		return nil, nil, invalid("%s", problem)
	}
	salt = make([]byte, 16)
	_, _ = rand.Read(salt) // Never returns an error.
	newPasswords.Lock()
	defer newPasswords.Unlock()
	return salt, hashPassphrase(password, salt), nil
}

// proof is how a new user logs in.
type proof struct {
	salt, hash    []byte
	googleSub     *string
	googleAddress string
	appleSub      *string
	appleAddress  string
}

// withPassword makes the proof only when the other tests of a request are
// complete, because a hash needs much memory.
func withPassword(password string) func() (proof, error) {
	return func() (proof, error) {
		salt, hash, err := newPassword(password)
		return proof{salt: salt, hash: hash}, err
	}
}

// serviceProof is the account of a service that logs in the user.
func serviceProof(with tuttiv1.LoginWith, who core.LoginClaims) proof {
	if with == tuttiv1.LoginWith_LOGIN_WITH_APPLE {
		return proof{appleSub: &who.Subject, appleAddress: who.Address}
	}
	return proof{googleSub: &who.Subject, googleAddress: who.Address}
}

func userName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := len([]rune(name)); n == 0 || n > maxUserName || strings.ContainsFunc(name, unicode.IsControl) {
		return "", invalid("the name needs 1 to %d characters", maxUserName)
	}
	return name, nil
}

// inUse changes the error of a unique index into a clear one.
func inUse(err error) error {
	var known *pgconn.PgError
	if errors.As(err, &known) {
		switch known.ConstraintName {
		case "owner_name":
			return errNameInUse
		case "owner_google":
			return errServiceInUse(tuttiv1.LoginWith_LOGIN_WITH_GOOGLE)
		case "owner_apple":
			return errServiceInUse(tuttiv1.LoginWith_LOGIN_WITH_APPLE)
		}
	}
	return err
}

func errServiceInUse(with tuttiv1.LoginWith) error {
	return connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("a different user has this %s account", serviceName(with)))
}

// accounts implements the API of the users.
type accounts struct{ s *Server }

var _ tuttiv1connect.UserServiceHandler = accounts{}

func (a accounts) user(ctx context.Context) (*tuttiv1.User, error) {
	v := visitorOf(ctx)
	user, err := a.s.session(ctx, v.token)
	if err != nil || !v.bearer {
		return user, err
	}
	u, err := a.s.user(ctx, user.Id)
	if err != nil {
		return nil, err
	}
	return user, u.hub.permits(ctx, v)
}

func (a accounts) needAdmin(ctx context.Context) error {
	u, err := a.user(ctx)
	if err == nil && !u.Admin {
		err = errOnlyFirst
	}
	return err
}

// setCookie gives a token to the browser. A script cannot read it, and the
// browser never sends it for a different site. An empty token removes it.
func setCookie(ctx context.Context, name, token string, life time.Duration) {
	info, ok := connect.CallInfoForHandlerContext(ctx)
	if !ok {
		return
	}
	v := visitorOf(ctx)
	c := http.Cookie{ //nolint:gosec // A hub at home has no HTTPS, so a "Secure" cookie does not work on the Wi-Fi.
		Name: name, Value: token, Path: "/", MaxAge: int(life.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: v.public,
	}
	if token == "" {
		c.MaxAge = -1
	}
	info.ResponseHeader().Add("Set-Cookie", c.String())
}

// logIn opens a session on this device.
func (a accounts) logIn(ctx context.Context, ownerID string) (string, error) {
	token, err := a.s.OpenSession(ctx, ownerID)
	if err == nil {
		setCookie(ctx, visitorOf(ctx).cookie, token, sessionTime)
	}
	return token, err
}

// GetSession implements the API.
func (a accounts) GetSession(ctx context.Context, _ *tuttiv1.GetSessionRequest) (*tuttiv1.GetSessionResponse, error) {
	u, err := a.user(ctx)
	if err == nil {
		return &tuttiv1.GetSessionResponse{User: u}, nil
	}
	if !errors.Is(err, errLogIn) {
		return nil, err
	}
	first, err := a.s.q.GetOwner(ctx, FirstUser)
	return &tuttiv1.GetSessionResponse{
		NeedsSetUp: !hasLogin(first), SignUpClosed: first.SignUpClosed,
		Google: a.service(ctx, tuttiv1.LoginWith_LOGIN_WITH_GOOGLE) != nil, Apple: a.service(ctx, tuttiv1.LoginWith_LOGIN_WITH_APPLE) != nil,
	}, err
}

// SetUp implements the API.
func (a accounts) SetUp(ctx context.Context, r *tuttiv1.SetUpRequest) (*tuttiv1.SetUpResponse, error) {
	u, err := a.setUp(ctx, r.Name, withPassword(r.Password))
	return &tuttiv1.SetUpResponse{User: u}, err
}

// setUp gives the first account to a visitor, and logs in.
func (a accounts) setUp(ctx context.Context, name string, prove func() (proof, error)) (*tuttiv1.User, error) {
	done := precondition("the first account exists already: log in")
	first, err := a.s.q.GetOwner(ctx, FirstUser)
	if err != nil {
		return nil, err
	}
	if hasLogin(first) {
		return nil, done
	}
	if name, err = userName(name); err != nil {
		return nil, err
	}
	p, err := prove()
	if err != nil {
		return nil, err
	}
	n, err := a.s.q.ClaimOwner(ctx, db.ClaimOwnerParams{ID: FirstUser, Name: name, PasswordSalt: p.salt, PasswordHash: p.hash, GoogleSub: p.googleSub, GoogleAddress: p.googleAddress, AppleSub: p.appleSub, AppleAddress: p.appleAddress})
	if err != nil {
		return nil, inUse(err)
	}
	if n == 0 {
		return nil, done
	}
	h, err := a.s.Hub(ctx, FirstUser)
	if err != nil {
		return nil, err
	}
	h.ownerName.Store(&name)
	_, err = a.logIn(ctx, FirstUser)
	return protoUser(FirstUser, name), err
}

// LogIn implements the API.
func (a accounts) LogIn(ctx context.Context, r *tuttiv1.LogInRequest) (*tuttiv1.LogInResponse, error) {
	o, err := a.s.q.FindOwnerByName(ctx, strings.TrimSpace(r.Name))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err := a.s.logins.check(visitorOf(ctx).from, o.ID, func() bool { return rightPassword(o, r.Password) }); err != nil {
		return nil, err
	}
	token, err := a.logIn(ctx, o.ID)
	if !r.WantToken {
		token = ""
	}
	return &tuttiv1.LogInResponse{User: protoUser(o.ID, o.Name), Token: token}, err
}

// LogOut implements the API.
func (a accounts) LogOut(ctx context.Context, _ *tuttiv1.LogOutRequest) (*tuttiv1.LogOutResponse, error) {
	hash := hashToken(visitorOf(ctx).token)
	if err := a.s.q.DeleteSession(ctx, hash); err != nil {
		return nil, err
	}
	a.s.devices.end(hash)
	setCookie(ctx, visitorOf(ctx).cookie, "", 0)
	return &tuttiv1.LogOutResponse{}, nil
}

// ListDevices implements the API.
func (a accounts) ListDevices(ctx context.Context, _ *tuttiv1.ListDevicesRequest) (*tuttiv1.ListDevicesResponse, error) {
	u, err := a.user(ctx)
	if err != nil {
		return nil, err
	}
	o, err := a.s.q.GetOwner(ctx, u.Id)
	if err != nil {
		return nil, err
	}
	if err := a.s.seeOpen(ctx); err != nil {
		return nil, err
	}
	rows, err := a.s.q.ListSessions(ctx, db.ListSessionsParams{OwnerID: u.Id, After: time.Now().Add(-sessionTime)})
	res := &tuttiv1.ListDevicesResponse{
		NoPassword: o.PasswordHash == nil,
		Google:     a.service(ctx, tuttiv1.LoginWith_LOGIN_WITH_GOOGLE) != nil, GoogleAddress: o.GoogleAddress,
		Apple: a.service(ctx, tuttiv1.LoginWith_LOGIN_WITH_APPLE) != nil, AppleAddress: o.AppleAddress,
	}
	if !res.NoPassword {
		res.PasswordChangedAt = timestamp(o.PasswordAt)
	}
	now := hashToken(visitorOf(ctx).token)
	for _, x := range rows {
		d := &tuttiv1.Device{
			Id: x.ID, Name: x.Device, Current: bytes.Equal(x.TokenHash, now), LoggedInAt: timestamppb.New(x.CreatedAt), LastSeen: timestamppb.New(x.SeenAt),
		}
		if d.Current {
			res.Devices = slices.Insert(res.Devices, 0, d)
		} else {
			res.Devices = append(res.Devices, d)
		}
	}
	return res, err
}

// LogOutDevice implements the API.
func (a accounts) LogOutDevice(ctx context.Context, r *tuttiv1.LogOutDeviceRequest) (*tuttiv1.LogOutDeviceResponse, error) {
	u, err := a.user(ctx)
	if err != nil {
		return nil, err
	}
	hash, err := a.s.q.DeleteSessionByID(ctx, db.DeleteSessionByIDParams{OwnerID: u.Id, ID: r.DeviceId})
	if err != nil {
		return nil, found(err, "device")
	}
	a.s.devices.end(hash)
	return &tuttiv1.LogOutDeviceResponse{}, nil
}

// setPassword gives a password to the user of change, and ends all the sessions
// of this user, but not the session keep.
func (a accounts) setPassword(ctx context.Context, password string, change db.SetPasswordParams, keep []byte) error {
	salt, hash, err := newPassword(password)
	if err != nil {
		return err
	}
	change.PasswordSalt, change.PasswordHash = salt, hash
	n, err := a.s.q.SetPassword(ctx, change)
	if err == nil && n == 0 {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return found(err, "user")
	}
	return a.endSessions(ctx, change.ID, keep)
}

// endSessions logs out all the devices of a user, but not the session keep.
func (a accounts) endSessions(ctx context.Context, ownerID string, keep []byte) error {
	ended, err := a.s.q.DeleteOtherSessions(ctx, db.DeleteOtherSessionsParams{OwnerID: ownerID, Keep: keep})
	a.s.devices.end(ended...)
	return err
}

// ChangePassword implements the API.
func (a accounts) ChangePassword(ctx context.Context, r *tuttiv1.ChangePasswordRequest) (*tuttiv1.ChangePasswordResponse, error) {
	u, err := a.user(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.checkPassword(ctx, u.Id, r.Current); err != nil {
		return nil, err
	}
	return &tuttiv1.ChangePasswordResponse{}, a.setPassword(ctx, r.New, db.SetPasswordParams{ID: u.Id, WithoutGoogle: r.DisconnectGoogle, WithoutApple: r.DisconnectApple}, hashToken(visitorOf(ctx).token))
}

// ChangeName implements the API. The sessions stay, because they do not have the
// name.
func (a accounts) ChangeName(ctx context.Context, r *tuttiv1.ChangeNameRequest) (*tuttiv1.ChangeNameResponse, error) {
	u, err := a.user(ctx)
	if err != nil {
		return nil, err
	}
	if u.Name, err = userName(r.Name); err != nil {
		return nil, err
	}
	h, err := a.s.Hub(ctx, u.Id)
	if err != nil {
		return nil, err
	}
	if err := a.s.q.NameOwner(ctx, db.NameOwnerParams{ID: u.Id, Name: u.Name}); err != nil {
		return nil, inUse(err)
	}
	h.ownerName.Store(&u.Name)
	h.bus.directory()
	return &tuttiv1.ChangeNameResponse{User: u}, nil
}

// checkPassword makes sure that the person at the screen is the user. A user
// without a password confirms with Google or Apple in place of it.
func (a accounts) checkPassword(ctx context.Context, ownerID, password string) error {
	o, err := a.s.q.GetOwner(ctx, ownerID)
	if err != nil {
		return err
	}
	if o.PasswordHash == nil {
		if !a.s.visits.isConfirmed(visitorOf(ctx).token) {
			return errConfirm
		}
		return nil
	}
	err = a.s.logins.check(visitorOf(ctx).from, o.ID, func() bool { return rightPassword(o, password) })
	if errors.Is(err, errWrongLogin) {
		err = connect.NewError(connect.CodePermissionDenied, errors.New("the current password is wrong"))
	}
	return err
}

// DeleteMyData implements the API.
func (a accounts) DeleteMyData(ctx context.Context, r *tuttiv1.DeleteMyDataRequest) (*tuttiv1.DeleteMyDataResponse, error) {
	u, err := a.user(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.checkPassword(ctx, u.Id, r.Password); err != nil {
		return nil, err
	}
	keep := hashToken(visitorOf(ctx).token)
	ended, err := a.s.q.DeleteOtherSessions(ctx, db.DeleteOtherSessionsParams{OwnerID: u.Id, Keep: keep})
	if err != nil {
		return nil, err
	}
	err = a.s.erase(ctx, u.Id, false)
	// The open streams belong to the old hub.
	a.s.devices.end(append(ended, keep)...)
	return &tuttiv1.DeleteMyDataResponse{}, err
}

// ListUsers implements the API.
func (a accounts) ListUsers(ctx context.Context, _ *tuttiv1.ListUsersRequest) (*tuttiv1.ListUsersResponse, error) {
	if err := a.needAdmin(ctx); err != nil {
		return nil, err
	}
	if err := a.s.seeOpen(ctx); err != nil {
		return nil, err
	}
	owners, err := a.s.q.ListOwners(ctx)
	res := &tuttiv1.ListUsersResponse{}
	for _, o := range owners {
		u := protoUser(o.ID, o.Name)
		u.LastSeen = timestamp(o.SeenAt)
		res.Users = append(res.Users, u)
		if u.Admin {
			res.SignUpClosed = o.SignUpClosed
		}
	}
	return res, err
}

// create adds a user. The hub of the user starts at the first request.
func (a accounts) create(ctx context.Context, name string, prove func() (proof, error)) (*tuttiv1.User, error) {
	name, err := userName(name)
	if err != nil {
		return nil, err
	}
	owners, err := a.s.q.ListOwners(ctx)
	if err != nil {
		return nil, err
	}
	if len(owners) >= maxUsers {
		return nil, precondition("this server can have %d users at most", maxUsers)
	}
	p, err := prove()
	if err != nil {
		return nil, err
	}
	id := newID()
	if err := a.s.q.CreateOwner(ctx, db.CreateOwnerParams{ID: id, Name: name, PasswordSalt: p.salt, PasswordHash: p.hash, GoogleSub: p.googleSub, GoogleAddress: p.googleAddress, AppleSub: p.appleSub, AppleAddress: p.appleAddress}); err != nil {
		return nil, inUse(err)
	}
	return protoUser(id, name), nil
}

// AddUser implements the API.
func (a accounts) AddUser(ctx context.Context, r *tuttiv1.AddUserRequest) (*tuttiv1.AddUserResponse, error) {
	if err := a.needAdmin(ctx); err != nil {
		return nil, err
	}
	u, err := a.create(ctx, r.Name, withPassword(r.Password))
	return &tuttiv1.AddUserResponse{User: u}, err
}

// SignUp implements the API.
func (a accounts) SignUp(ctx context.Context, r *tuttiv1.SignUpRequest) (*tuttiv1.SignUpResponse, error) {
	u, err := a.signUp(ctx, r.Name, withPassword(r.Password))
	return &tuttiv1.SignUpResponse{User: u}, err
}

// signUp creates an account for a visitor, and logs in.
func (a accounts) signUp(ctx context.Context, name string, prove func() (proof, error)) (*tuttiv1.User, error) {
	first, err := a.s.q.GetOwner(ctx, FirstUser)
	if err != nil {
		return nil, err
	}
	if !hasLogin(first) {
		return nil, precondition("create the first account first")
	}
	if first.SignUpClosed {
		return nil, errClosed
	}
	giveBack, err := a.s.signUps.take(visitorOf(ctx).from)
	if err != nil {
		return nil, err
	}
	u, err := a.create(ctx, name, prove)
	if err != nil {
		// A name in use counts, because each try calculates a hash and tells
		// that the name exists.
		if !errors.Is(err, errNameInUse) {
			giveBack()
		}
		return nil, err
	}
	_, err = a.logIn(ctx, u.Id)
	return u, err
}

// ResetPassword implements the API. It also disconnects Google and Apple,
// because these accounts are possibly of the person who took the old password.
func (a accounts) ResetPassword(ctx context.Context, r *tuttiv1.ResetPasswordRequest) (*tuttiv1.ResetPasswordResponse, error) {
	if err := a.needAdmin(ctx); err != nil {
		return nil, err
	}
	if r.UserId == FirstUser {
		return nil, precondition("change your own password with your current password")
	}
	return &tuttiv1.ResetPasswordResponse{}, a.setPassword(ctx, r.Password, db.SetPasswordParams{ID: r.UserId, WithoutGoogle: true, WithoutApple: true}, nil)
}

// RemoveUser implements the API. The logins go first, so nobody logs in
// while the data goes. After a problem, the first user can try again.
func (a accounts) RemoveUser(ctx context.Context, r *tuttiv1.RemoveUserRequest) (*tuttiv1.RemoveUserResponse, error) {
	if err := a.needAdmin(ctx); err != nil {
		return nil, err
	}
	if r.UserId == FirstUser {
		return nil, precondition("the first user manages the accounts, so nobody can remove it")
	}
	n, err := a.s.q.ForgetOwnerLogins(ctx, r.UserId)
	if err == nil && n == 0 {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return nil, found(err, "user")
	}
	return &tuttiv1.RemoveUserResponse{}, a.s.erase(ctx, r.UserId, true)
}

// SetSignUp implements the API.
func (a accounts) SetSignUp(ctx context.Context, r *tuttiv1.SetSignUpRequest) (*tuttiv1.SetSignUpResponse, error) {
	if err := a.needAdmin(ctx); err != nil {
		return nil, err
	}
	return &tuttiv1.SetSignUpResponse{}, a.s.q.CloseSignUp(ctx, db.CloseSignUpParams{ID: FirstUser, SignUpClosed: r.Closed})
}

// ForgetFirstPassword lets the next visitor create the first account again,
// with all its data. It is for the person who controls the computer.
func ForgetFirstPassword(ctx context.Context, q db.DBTX) error {
	queries := db.New(q)
	if _, err := queries.ForgetOwnerLogins(ctx, FirstUser); err != nil {
		return err
	}
	_, err := queries.DeleteOtherSessions(ctx, db.DeleteOtherSessionsParams{OwnerID: FirstUser})
	return err
}
