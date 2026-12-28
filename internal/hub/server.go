package hub

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/contacts"
	"github.com/tomMoulard/tutti/internal/secret"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// Networks is what one user can connect.
type Networks struct {
	// Simulated networks replace all the real ones.
	Simulated []*fake.Network
	Log       *fake.Log
	Drivers   []connector.Driver
	Contacts  contacts.Reader
}

// ServerConfig is the input of NewServer.
type ServerConfig struct {
	Pool    *pgxpool.Pool
	Secrets *secret.Box
	// Networks gives the networks of one user. Two users never share one.
	Networks func(ownerID, name string) Networks
	// Seed adds example data for each new user. It needs simulated networks.
	Seed bool
	// Translator is the address of a LibreTranslate server, or empty.
	Translator string
}

// Server holds one hub for each user, and the sessions of the users. A request
// goes to the hub of its session, so a hub never knows a different user.
type Server struct {
	cfg     ServerConfig
	q       *db.Queries
	logins  guesses
	devices devices
	// simulated is true when the users have no real network.
	simulated bool

	mu    sync.Mutex
	users map[string]*userHub
	// launch is set while the server runs.
	launch func(*userHub)
	ended  bool
}

type userHub struct {
	hub     *Hub
	handler http.Handler
}

// NewServer prepares the hubs of all the users. Call Run to start them.
func NewServer(ctx context.Context, cfg ServerConfig) (*Server, error) {
	s := &Server{cfg: cfg, q: db.New(database{cfg.Pool}), users: map[string]*userHub{}}
	if err := s.q.CreateFirstOwner(ctx, db.CreateFirstOwnerParams{ID: FirstUser, Name: "Me"}); err != nil {
		return nil, err
	}
	owners, err := s.q.ListOwners(ctx)
	if err != nil {
		return nil, err
	}
	// The messages of each user arrive also when the user is not logged in.
	for _, o := range owners {
		if _, err := s.user(ctx, o.ID); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Hub returns the hub of one user.
func (s *Server) Hub(ctx context.Context, ownerID string) (*Hub, error) {
	u, err := s.user(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return u.hub, nil
}

// user returns the hub of a user, and starts it for a new user.
func (s *Server) user(ctx context.Context, ownerID string) (*userHub, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.users[ownerID]; u != nil {
		return u, nil
	}
	if s.ended {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("the server stops now"))
	}
	owner, err := s.q.GetOwner(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	n := s.cfg.Networks(ownerID, owner.Name)
	cfg := Config{Translator: s.cfg.Translator, Pool: s.cfg.Pool, OwnerID: ownerID, Secrets: s.cfg.Secrets, Drivers: n.Drivers, Contacts: n.Contacts}
	for _, x := range n.Simulated {
		cfg.Connectors = append(cfg.Connectors, x)
	}
	s.simulated = len(n.Simulated) > 0
	h, err := New(ctx, cfg)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle(tuttiv1connect.NewTuttiServiceHandler(h))
	mux.HandleFunc("GET /files/{id}", h.serveFile)
	mux.HandleFunc("POST /files", h.uploadFile)
	mux.HandleFunc("GET /export", h.serveExport)
	if h.simulated {
		mux.Handle(tuttiv1connect.NewFakeServiceHandler(NewFakeService(n.Simulated, n.Log)))
	}
	if s.cfg.Seed {
		if err := Seed(ctx, h, n.Simulated); err != nil {
			return nil, err
		}
	}
	u := &userHub{hub: h, handler: mux}
	s.users[ownerID] = u
	if s.launch != nil {
		s.launch(u)
	}
	return u, nil
}

// Run operates the hubs until ctx ends. A normal stop is not an error.
func (s *Server) Run(ctx context.Context) error {
	if err := s.cleanUp(ctx); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	g, ctx := errgroup.WithContext(ctx)
	s.mu.Lock()
	s.launch = func(u *userHub) { g.Go(func() error { return u.hub.Run(ctx) }) }
	for _, u := range s.users {
		s.launch(u)
	}
	s.mu.Unlock()
	g.Go(func() error {
		<-ctx.Done()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.launch, s.ended = nil, true
		return nil
	})
	return g.Wait()
}

// cleanUp removes what no user needs. It runs before the first request, because
// a file has no message for a moment during its upload.
func (s *Server) cleanUp(ctx context.Context) error {
	if err := s.q.DeleteOldSessions(ctx, time.Now().Add(-sessionTime)); err != nil {
		return err
	}
	if err := s.q.DeleteOldUploads(ctx); err != nil {
		return err
	}
	return s.q.DeleteUnusedBlobs(ctx)
}

// devices holds the requests that run now, so that the end of a session also
// ends its open streams.
type devices struct {
	mu   sync.Mutex
	open map[*device]struct{}
}

type device struct {
	session []byte
	cancel  context.CancelFunc
}

// add must run before the search of the session in the database. Then a
// session that ends at the same time is either not found, or stopped by end.
func (d *devices) add(ctx context.Context, session []byte) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	x := &device{session, cancel}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.open == nil {
		d.open = map[*device]struct{}{}
	}
	d.open[x] = struct{}{}
	return ctx, func() {
		cancel()
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(d.open, x)
	}
}

// end stops the requests of these sessions. Call it after the database.
func (d *devices) end(sessions ...[]byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for x := range d.open {
		if slices.ContainsFunc(sessions, func(s []byte) bool { return string(s) == string(x.session) }) {
			x.cancel()
		}
	}
}
