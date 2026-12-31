package hub

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"golang.org/x/sync/errgroup"

	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/apple"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/email"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/connector/phonesms"
	"github.com/tomMoulard/tutti/internal/connector/telegram"
	"github.com/tomMoulard/tutti/internal/contacts"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/firebase"
	"github.com/tomMoulard/tutti/internal/fonts"
	"github.com/tomMoulard/tutti/internal/gifs"
	"github.com/tomMoulard/tutti/internal/ollama"
	"github.com/tomMoulard/tutti/internal/ondevice"
	"github.com/tomMoulard/tutti/internal/secret"
	"github.com/tomMoulard/tutti/internal/store/db"
	"github.com/tomMoulard/tutti/internal/transcribe"
	"github.com/tomMoulard/tutti/internal/voice"
	"github.com/tomMoulard/tutti/internal/worldmap"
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
	// Transcriber writes voice messages as text, or nil.
	Transcriber *transcribe.Program
	// OnDevice has the files for the work that a device does without the hub.
	OnDevice *ondevice.Library
	// Fonts gets the fonts that a user selects.
	Fonts *fonts.Library
	// Voice changes the format of a voice message, or nil.
	Voice *voice.Converter
	// Google is the registration for the sign-in with Google, or nil.
	Google *email.Google
	// Telegram is the app of this server at Telegram. When it is empty, each
	// user enters an own one.
	Telegram telegram.App
	// AppleLogin is the registration for the login to Tutti with Apple, or nil.
	AppleLogin *apple.Login
	// Firebase sends the notifications to the Android app, or nil.
	Firebase *firebase.Sender
	// Ollama runs the models of this computer, or is nil. Only the first user of
	// a hub at home can use it.
	Ollama *ollama.Server
	// Apple sends them to the iPhone app, or nil.
	Apple *apple.Sender
	// Contact is an address of this server, for the push services of the browsers.
	Contact string
	// SignOfLife is the time between two signs of life to an Android app that
	// keeps a connection. Zero is the normal time. A test makes it shorter.
	SignOfLife time.Duration
	// PhoneSMS has the Android phones that carry their own SMS. When it is nil,
	// the server makes it.
	PhoneSMS *phonesms.Phones
	// World gets the map for all the users.
	World *worldmap.Map
	// Gifs searches for GIFs for all the users. It is nil without a key.
	Gifs *gifs.Library
	// Site has the addresses of a hub on the internet, or is zero at home.
	Site Site
	// Install tells how this server was installed.
	Install Install
	// Logs has the last lines of the log, or is nil. Only the first user can read
	// them.
	Logs *LogBook
}

// Server holds one hub for each user, and the sessions of the users. A request
// goes to the hub of its session, so a hub never knows a different user.
type Server struct {
	cfg     ServerConfig
	q       *db.Queries
	logins  guesses
	signUps signUps
	devices devices
	// visits are the logins on the page of Google or Apple.
	visits visits
	// simulated is true when the users have no real network.
	simulated bool

	mu    sync.Mutex
	users map[string]*userHub
	// erasing has the users whose data go away now. The channel closes at
	// the end. A request of such a user waits, and the other users continue.
	erasing map[string]chan struct{}
	// launch is set while the server runs.
	launch func(*userHub)
	ended  bool
}

type userHub struct {
	hub       *Hub
	handler   http.Handler
	simulated []*fake.Network
	// stop ends the hub of this user only. done tells that it ended.
	stop context.CancelFunc
	done chan struct{}
}

// NewServer prepares the hubs of all the users. Call Run to start them.
func NewServer(ctx context.Context, cfg ServerConfig) (*Server, error) {
	cfg.Install.started = time.Now()
	if cfg.PhoneSMS == nil {
		cfg.PhoneSMS = phonesms.New(phonesms.Usual)
	}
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
	for s.erasing[ownerID] != nil {
		end := s.erasing[ownerID]
		s.mu.Unlock()
		select {
		case <-end:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		s.mu.Lock()
	}
	defer s.mu.Unlock()
	if u := s.users[ownerID]; u != nil {
		return u, nil
	}
	if s.ended {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("the server stops now"))
	}
	u, err := s.open(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	if s.cfg.Seed {
		if err := Seed(ctx, u.hub, u.simulated); err != nil {
			return nil, err
		}
	}
	s.users[ownerID] = u
	if s.launch != nil {
		s.launch(u)
	}
	return u, nil
}

// open makes the hub of a user, and does not start it.
func (s *Server) open(ctx context.Context, ownerID string) (*userHub, error) {
	owner, err := s.q.GetOwner(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	n := s.cfg.Networks(ownerID, owner.Name)
	cfg := Config{Translator: s.cfg.Translator, Transcriber: s.cfg.Transcriber, OnDevice: s.cfg.OnDevice, Fonts: s.cfg.Fonts, Voice: s.cfg.Voice, Google: s.cfg.Google, Telegram: s.cfg.Telegram, Firebase: s.cfg.Firebase, Apple: s.cfg.Apple, Contact: s.cfg.Contact, PhoneSMS: s.cfg.PhoneSMS, World: s.cfg.World, Gifs: s.cfg.Gifs, Public: s.cfg.Site.public(), Install: s.cfg.Install, Pool: s.cfg.Pool, OwnerID: ownerID, Secrets: s.cfg.Secrets, Drivers: n.Drivers, Contacts: n.Contacts}
	if ownerID == FirstUser && !cfg.Public {
		cfg.Ollama = s.cfg.Ollama
	}
	if ownerID == FirstUser {
		cfg.Logs = s.cfg.Logs
	}
	if cfg.Public {
		cfg.LiveURL = s.cfg.Site.app.String() + livePath
		cfg.FileURL = s.cfg.Site.app.String() + filePath
	}
	for _, x := range n.Simulated {
		cfg.Connectors = append(cfg.Connectors, x)
	}
	s.simulated = len(n.Simulated) > 0
	h, err := New(ctx, cfg)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle(tuttiv1connect.NewTuttiServiceHandler(h, connect.WithReadMaxBytes(maxRequest)))
	mux.HandleFunc("GET /files/{id}", h.serveFile)
	mux.HandleFunc("GET "+gifPath, h.serveGif)
	mux.HandleFunc("POST /files/{id}/open", h.serveOnce)
	mux.HandleFunc("POST /files", h.uploadFile)
	mux.HandleFunc("GET /device/{name}", h.serveDeviceFile)
	mux.HandleFunc("GET /fonts/{cut}/{name}", h.serveFont)
	mux.HandleFunc("GET /export", h.serveExport)
	mux.HandleFunc("GET "+tilePath, h.serveTile)
	if h.simulated {
		mux.Handle(tuttiv1connect.NewFakeServiceHandler(newFakeService(h, n.Simulated, n.Log), connect.WithReadMaxBytes(maxRequest)))
	}
	return &userHub{hub: h, handler: mux, simulated: n.Simulated}, nil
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
	g.Go(func() error {
		s.keepClean(ctx, cleanEvery)
		return nil
	})
	s.mu.Lock()
	s.launch = func(u *userHub) {
		userCtx, stop := context.WithCancel(ctx)
		u.stop, u.done = stop, make(chan struct{})
		g.Go(func() error {
			defer close(u.done)
			defer stop()
			err := u.hub.Run(userCtx)
			if userCtx.Err() != nil && ctx.Err() == nil {
				return nil // Only this user stops, so the others continue.
			}
			return err
		})
	}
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

// cleanUp removes what no user needs. It also runs while requests run, so it
// must not remove what a request will use: an upload stays for one week, in
// which a draft or a cancelled message can still send it, and a blob arrives in
// the same transaction as the line that uses it.
func (s *Server) cleanUp(ctx context.Context) error {
	if err := s.q.DeleteOldSessions(ctx, time.Now().Add(-sessionTime)); err != nil {
		return err
	}
	if err := s.q.DeleteOldUploads(ctx); err != nil {
		return err
	}
	return s.q.DeleteUnusedBlobs(ctx)
}

// cleanEvery is the time between two removals of what no user needs.
const cleanEvery = time.Hour

// keepClean removes what no user needs again and again, because a server runs
// for weeks.
func (s *Server) keepClean(ctx context.Context, every time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		if err := s.cleanUp(ctx); err != nil && ctx.Err() == nil {
			slog.Error("remove the old uploads", "error", err)
		}
	}
}

// devices holds the requests that run now, so that the end of a session also
// ends its open streams.
type devices struct {
	mu   sync.Mutex
	open map[*device]struct{}
}

type device struct {
	session []byte
	// page is false for the connection of an app that is closed.
	page   bool
	cancel context.CancelFunc
}

// add must run before the search of the session in the database. Then a
// session that ends at the same time is either not found, or stopped by end.
func (d *devices) add(ctx context.Context, session []byte, page bool) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	x := &device{session, page, cancel}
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

// sessions returns the sessions whose pages send a request now.
func (d *devices) sessions() (all [][]byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for x := range d.open {
		if x.page {
			all = append(all, x.session)
		}
	}
	return all
}

// ownedTables have the data of a user, in an order that the links between them
// permit. A test makes sure that no table is missing.
var ownedTables = []string{
	"font", "photo", "message_translation", "message_receiver", "message_receipt", "silent_message", "activity", "reaction", "unnamed_reaction", "card_answer", "file_link", "attachment", "delivery", "workflow_run",
	"assistant_message", "workflow", "live_location", "message", "call", "team_leg", "team_member", "conversation", "team",
	"person_merge", "merge_dismissal", "topic_rule", "topic", "contact", "identity", "person", "chat_flags", "space_chat", "section",
	"llm_model", "local_model_part", "calendar", "passkey", "push_device", "settings", "settings_version", "profile", "webhook", "agent", "space", "account",
}

// erase deletes all the data of a user, but not the account and the sessions.
// The next request starts a new hub, as for a new user. With all, the account
// and the sessions go too.
func (s *Server) erase(ctx context.Context, ownerID string, all bool) error {
	old, err := s.eraseData(ctx, ownerID, all)
	if err != nil {
		return err
	}
	// The keys of the networks that keep files, without the lock of the server,
	// because each one starts a program.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	for _, x := range old.hub.links.list() {
		if f, ok := x.connector.(connector.Forgetter); ok {
			if err := f.Forget(ctx); err != nil {
				slog.Warn("the files of a deleted login are still here", "network", x.network, "error", err)
			}
		}
	}
	return nil
}

// startErase takes the hub of a user out of the server. Until end, a request
// of this user waits, and a second deletion is refused.
func (s *Server) startErase(ctx context.Context, ownerID string) (old *userHub, end func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.erasing[ownerID] != nil {
		return nil, nil, connect.NewError(connect.CodeAborted, errors.New("the data of this user go away now"))
	}
	old = s.users[ownerID]
	if old == nil { // A new user has none, and also a user after a first try that failed.
		if old, err = s.open(ctx, ownerID); err != nil {
			return nil, nil, found(err, "user")
		}
	}
	delete(s.users, ownerID)
	done := make(chan struct{})
	if s.erasing == nil {
		s.erasing = map[string]chan struct{}{}
	}
	s.erasing[ownerID] = done
	return old, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.erasing, ownerID)
		close(done)
	}, nil
}

// eraseData returns the old hub of the user, which knows the logins.
func (s *Server) eraseData(ctx context.Context, ownerID string, all bool) (*userHub, error) {
	old, end, err := s.startErase(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	defer end()
	// The stop of a hub can need 10 seconds, and the deletion of many messages
	// is slow. The lock of the server is free during that time, because each
	// request of each user takes it.
	if old.stop != nil {
		old.stop()
		<-old.done
	}
	h := &Hub{ownerID: ownerID}
	queues := []string{h.queueName(river.QueueDefault), h.queueName(fileQueue), h.queueName(webhookQueue)}
	for _, n := range core.Networks {
		queues = append(queues, h.queueName(sendQueue(n.ID)))
	}
	var ended [][]byte
	err = pgx.BeginFunc(ctx, s.cfg.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM river_job WHERE queue = ANY ($1)", queues); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT blob_id FROM attachment WHERE owner_id = $1 AND blob_id IS NOT NULL UNION SELECT blob_id FROM photo WHERE owner_id = $1 AND blob_id IS NOT NULL", ownerID)
		if err != nil {
			return err
		}
		blobs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, table := range ownedTables {
			if _, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE owner_id = $1", ownerID); err != nil {
				return err
			}
		}
		q := s.q.WithTx(tx)
		if err := q.DeleteBlobs(ctx, blobs); err != nil || !all {
			return err
		}
		if ended, err = q.DeleteOtherSessions(ctx, db.DeleteOtherSessionsParams{OwnerID: ownerID}); err != nil {
			return err
		}
		return q.DeleteOwner(ctx, ownerID)
	})
	s.devices.end(ended...)
	return old, err
}
