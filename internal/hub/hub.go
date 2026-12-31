// Package hub is the server of Tutti. It implements the public API, stores all
// the data, and moves messages between the connectors.
package hub

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/apple"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/email"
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
	"github.com/tomMoulard/tutti/internal/webpage"
	"github.com/tomMoulard/tutti/internal/webpush"
	"github.com/tomMoulard/tutti/internal/worldmap"
)

// FirstUser is the ID of the user who created the first account. This user
// manages the others, and owns the computer: only this user can connect the
// Messages app and the contacts of the Mac.
const FirstUser = "me"

// Config is the input of New.
type Config struct {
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
	// Telegram is the app of this server at Telegram, or empty.
	Telegram telegram.App
	// PhoneSMS has the Android phones of all the users that carry their own SMS.
	PhoneSMS *phonesms.Phones
	// Firebase sends the notifications to the Android app, or nil.
	Firebase *firebase.Sender
	// Ollama downloads models to this computer, or nil when this user cannot.
	Ollama *ollama.Server
	// Apple sends them to the iPhone app, or nil.
	Apple *apple.Sender
	// Contact is an address of this server, for the push services of the browsers.
	Contact string
	// Public tells that the hub is on the internet. Then an address that a user
	// enters must be public too, because each person can be a user, and the
	// private network of the server is not for them.
	Public bool
	// Install tells how this server was installed.
	Install Install
	// Logs has the last lines of the log, or is nil when this user cannot read
	// them.
	Logs *LogBook
	// World gets the map.
	World *worldmap.Map
	// Gifs searches for GIFs. It is nil when the operator gave no key.
	Gifs *gifs.Library
	// LiveURL starts the address of each public page of a live location. It is
	// empty for a hub without a public address.
	LiveURL string
	// FileURL starts the address of each file that left as a link. It is empty for
	// a hub without a public address.
	FileURL string
	Pool    *pgxpool.Pool
	// Connectors are simulated networks. With them, the hub connects no real
	// account, so that example data never mixes with real people.
	Connectors []connector.Connector
	// Drivers log in to the networks that have a form.
	Drivers []connector.Driver
	// OwnerID is the user of this hub. The user is in the database.
	OwnerID string
	Secrets *secret.Box
	// Contacts reads the address book. It is nil when there is none.
	Contacts contacts.Reader
}

// Hub implements tuttiv1connect.TuttiServiceHandler for one user. Each user has
// a separate hub, so it never sees the data of a different user. See Server.
type Hub struct {
	pool      *pgxpool.Pool
	q         *db.Queries
	jobs      *river.Client[pgx.Tx]
	simulated bool
	links     links
	ownerID   string
	ownerName atomic.Pointer[string]
	secrets   *secret.Box
	contacts  contacts.Reader
	bus       bus
	pictures  pictures
	// photoWake starts a search for the photos that are missing.
	photoWake chan struct{}
	// timerWake starts a search for the messages whose time is over.
	timerWake chan struct{}
	// deletionWake starts a search for the deletions that end their wait.
	deletionWake chan struct{}
	// spaceWake looks at the hours of the spaces.
	spaceWake chan struct{}
	blocks    blocks
	locks     locks

	// contactsMu allows one question to the user at a time.
	contactsMu sync.Mutex
	// bookMu makes two imports of one source replace each other.
	bookMu sync.Mutex

	// groupMu stops the discovery of a group while CreateTeam creates it.
	groupMu sync.Mutex

	passkeys passkeySessions

	calendars calendars
	digests   digests
	pages     *webpage.Reader
	// transport and dial connect to an address that the user entered. Nil
	// permits all of them.
	transport http.RoundTripper
	dial      email.Dial
	push      *webpush.Sender
	firebase  *firebase.Sender
	apple     *apple.Sender
	lines     lines
	// translator is the address of the free translation, or empty.
	translator  string
	transcriber *transcribe.Program
	onDevice    *ondevice.Library
	fonts       *fonts.Library
	voice       *voice.Converter
	ollama      *ollama.Server
	localModel  localModelDownload
	world       *worldmap.Map
	gifs        *gifs.Library
	liveURL     string
	fileURL     string
	// liveMu makes the end of a live location the last thing that a network gets.
	liveMu sync.Mutex
	// previewSlots limits the pages that load at the same time.
	previewSlots chan struct{}
	// downloads has the files that the hub gets from a network now.
	downloads singleflight.Group

	telegramApp telegram.App
	phoneSMS    *phonesms.Phones
	// telegram is a login that waits for its code.
	telegramMu sync.Mutex
	telegram   *telegram.Pending

	google       *email.Google
	googleLogins googleLogins

	install Install
	logs    *LogBook

	drivers map[string]connector.Driver
	logins  logins
}

var _ tuttiv1connect.TuttiServiceHandler = (*Hub)(nil)

// New prepares a hub. Call Run to start it.
func New(ctx context.Context, cfg Config) (*Hub, error) {
	h := &Hub{
		pool: cfg.Pool, q: db.New(database{cfg.Pool}), ownerID: cfg.OwnerID, secrets: cfg.Secrets,
		simulated: len(cfg.Connectors) > 0, contacts: cfg.Contacts, translator: cfg.Translator, transcriber: cfg.Transcriber, onDevice: cfg.OnDevice, fonts: cfg.Fonts, voice: cfg.Voice, world: cfg.World, gifs: cfg.Gifs, liveURL: cfg.LiveURL, fileURL: cfg.FileURL, google: cfg.Google, telegramApp: cfg.Telegram, phoneSMS: cfg.PhoneSMS, firebase: cfg.Firebase, ollama: cfg.Ollama, apple: cfg.Apple, install: cfg.Install, logs: cfg.Logs,
		pages: webpage.New(len(cfg.Connectors) > 0), previewSlots: make(chan struct{}, 4), photoWake: make(chan struct{}, 1), timerWake: make(chan struct{}, 1), deletionWake: make(chan struct{}, 1), spaceWake: make(chan struct{}, 1), blocks: blocks{all: map[[2]string]bool{}},
	}
	if cfg.Public {
		h.transport, h.dial = webpage.Transport(false), webpage.Dial(false)
	}
	key, err := cfg.Secrets.Derive("web push")
	if err != nil {
		return nil, err
	}
	if h.push, err = webpush.New(key, cmp.Or(cfg.Contact, "mailto:nobody@example.com"), webpage.Transport(h.simulated)); err != nil {
		return nil, err
	}
	h.drivers = map[string]connector.Driver{}
	for _, d := range cfg.Drivers {
		if l, ok := d.(connector.Limiter); ok && h.dial != nil {
			d = l.Limit(connector.Dial(h.dial))
		}
		h.drivers[d.Network()] = d
	}
	owner, err := h.q.GetOwner(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	h.ownerName.Store(&owner.Name)
	if err := h.q.CreateSettings(ctx, h.ownerID); err != nil {
		return nil, err
	}
	queues := map[string]river.QueueConfig{h.queueName(river.QueueDefault): {MaxWorkers: 4}, h.queueName(fileQueue): {MaxWorkers: 2}, h.queueName(webhookQueue): {MaxWorkers: 2}}
	for _, n := range core.Networks {
		// One worker per network keeps the messages in order. A slow network
		// does not block the others.
		queues[h.queueName(sendQueue(n.ID))] = river.QueueConfig{MaxWorkers: 1}
	}
	for _, c := range cfg.Connectors {
		if err := h.attach(ctx, c, "", "", nil); err != nil {
			return nil, err
		}
	}
	if !h.simulated {
		if err := h.attachSaved(ctx); err != nil {
			return nil, err
		}
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, &sendWorker{hub: h})
	river.AddWorker(workers, &releaseWorker{hub: h})
	river.AddWorker(workers, &workflowWorker{hub: h})
	river.AddWorker(workers, &triggerWorker{hub: h})
	river.AddWorker(workers, &resumeWorker{hub: h})
	river.AddWorker(workers, &answerWorker{hub: h})
	river.AddWorker(workers, &remindWorker{hub: h})
	river.AddWorker(workers, &summaryWorker{hub: h})
	river.AddWorker(workers, &fileWorker{hub: h})
	river.AddWorker(workers, &sortWorker{hub: h})
	river.AddWorker(workers, &endLiveWorker{hub: h})
	river.AddWorker(workers, newWebhookWorker(h))
	h.jobs, err = river.NewClient(riverpgxv5.New(cfg.Pool), &river.Config{
		// Each user has a client, and two clients must not have the same ID.
		ID:     "tutti_" + newID(),
		Queues: queues, Workers: workers, Logger: slog.New(warnOnly{slog.Default().Handler()}),
		RescueStuckJobsAfter: 5 * time.Minute,
	})
	return h, err
}

// Run operates the hub until ctx ends. A normal stop is not an error.
func (h *Hub) Run(ctx context.Context) error {
	if err := h.run(ctx); ctx.Err() == nil || errors.Is(err, errStop) {
		return err
	}
	return nil
}

var errStop = errors.New("the job queue did not stop in time")

func (h *Hub) run(ctx context.Context) error {
	// A message or a call that was in progress when the hub stopped has an
	// unknown result. A second send can duplicate it, so the user decides.
	interrupted, err := h.q.FailInterruptedDeliveries(ctx, db.FailInterruptedDeliveriesParams{
		OwnerID: h.ownerID, Error: "Tutti stopped during the send. The message is possibly sent.",
	})
	if err != nil {
		return err
	}
	for _, id := range interrupted {
		h.noteFailed(ctx, id)
	}
	if err := h.q.FailInterruptedCalls(ctx, db.FailInterruptedCallsParams{OwnerID: h.ownerID, Error: "Tutti stopped during the call."}); err != nil {
		return err
	}
	if err := h.q.FailInterruptedRuns(ctx, db.FailInterruptedRunsParams{OwnerID: h.ownerID, Error: "Tutti stopped during the run."}); err != nil {
		return err
	}
	if err := h.jobs.Start(ctx); err != nil {
		return err
	}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		h.links.run(ctx, h)
		return nil
	})
	g.Go(func() error {
		h.watchOld(ctx)
		return nil
	})
	g.Go(func() error {
		h.watchTimers(ctx)
		return nil
	})
	g.Go(func() error {
		h.watchDeletions(ctx)
		return nil
	})
	g.Go(func() error {
		h.watchPhotos(ctx)
		return nil
	})
	g.Go(func() error {
		h.watchSpaces(ctx)
		return nil
	})
	g.Go(func() error {
		<-ctx.Done()
		h.localModel.end()
		return nil
	})
	g.Go(func() error {
		<-ctx.Done()
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := h.jobs.Stop(stop); err != nil {
			return fmt.Errorf("%w: %w", errStop, err)
		}
		return nil
	})
	return g.Wait()
}

func (h *Hub) inTx(ctx context.Context, fn func(tx pgx.Tx, q *db.Queries) error) error {
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }() // It has no effect after the commit.
	if err := fn(tx, h.q.WithTx(tx)); err != nil {
		return err
	}
	// A commit that stops in the middle can be complete in the database. The
	// caller then does not tell the pages about the change.
	return tx.Commit(context.WithoutCancel(ctx))
}

// connector returns the connector of a network, for what is the same for each
// account. A message, a file, or a call needs linkOf or pickLink.
func (h *Hub) connector(network string) (connector.Connector, error) {
	l := h.links.first(network)
	if l == nil {
		if _, ok := core.FindNetwork(network); !ok {
			return nil, invalid("unknown network %q", network)
		}
		return nil, precondition("%s is not connected: connect it in the settings", core.Label(network))
	}
	return l.connector, nil
}

// capabilities returns nothing for a network that is not connected.
func (h *Hub) capabilities(network string) connector.Capabilities {
	if l := h.links.first(network); l != nil {
		return l.connector.Capabilities()
	}
	return connector.Capabilities{}
}

func (h *Hub) hasGroups(network string) bool { return h.capabilities(network).Groups }

// name returns the name of the user.
func (h *Hub) name() string { return *h.ownerName.Load() }

// queueName returns the name of a job queue of this user. The first user has the
// names from before the accounts, so the old jobs still run.
func (h *Hub) queueName(name string) string {
	if h.ownerID == FirstUser {
		return name
	}
	return name + "_" + h.ownerID
}

// insert adds a job to a queue of this user. A job in the queue of a different
// user would run with the wrong hub.
func (h *Hub) insert(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts river.InsertOpts) error {
	if opts.Queue == "" {
		opts.Queue = river.QueueDefault
	}
	opts.Queue = h.queueName(opts.Queue)
	_, err := h.jobs.InsertTx(ctx, tx, args, &opts)
	return err
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

// optional returns nil for an empty string.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func timestamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

func invalid(format string, args ...any) error {
	return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf(format, args...))
}

func precondition(format string, args ...any) error {
	return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf(format, args...))
}

// found changes "no rows" into a clear error.
func found(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return connect.NewError(connect.CodeNotFound, fmt.Errorf("this %s does not exist", what))
	}
	return err
}

// warnOnly hides the routine messages of the job queue.
type warnOnly struct{ slog.Handler }

func (h warnOnly) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= slog.LevelWarn && h.Handler.Enabled(ctx, l)
}
func (h warnOnly) WithAttrs(a []slog.Attr) slog.Handler { return warnOnly{h.Handler.WithAttrs(a)} }
func (h warnOnly) WithGroup(name string) slog.Handler   { return warnOnly{h.Handler.WithGroup(name)} }
