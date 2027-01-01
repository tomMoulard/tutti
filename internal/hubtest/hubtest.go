// Package hubtest starts a complete hub with fake networks and its own
// database, for tests.
package hubtest

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/apple"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/email"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/connector/phonesms"
	"github.com/tomMoulard/tutti/internal/connector/telegram"
	"github.com/tomMoulard/tutti/internal/contacts"
	"github.com/tomMoulard/tutti/internal/firebase"
	"github.com/tomMoulard/tutti/internal/fonts"
	"github.com/tomMoulard/tutti/internal/gifs"
	"github.com/tomMoulard/tutti/internal/hub"
	"github.com/tomMoulard/tutti/internal/ollama"
	"github.com/tomMoulard/tutti/internal/ondevice"
	"github.com/tomMoulard/tutti/internal/secret"
	"github.com/tomMoulard/tutti/internal/store"
	"github.com/tomMoulard/tutti/internal/transcribe"
	"github.com/tomMoulard/tutti/internal/voice"
	"github.com/tomMoulard/tutti/internal/worldmap"
)

// Env is a hub that runs.
type Env struct {
	tuttiv1connect.TuttiServiceClient
	Fake tuttiv1connect.FakeServiceClient
	Nets map[string]*fake.Network
	Pool *pgxpool.Pool
	URL  string
	// Hub is the hub of the user, for a call with a fault. See EachFault.
	Hub    *hub.Hub
	Server *hub.Server
	// HTTP sends its requests with the session of the user.
	HTTP *http.Client
	// Token is the session of the user, who is the first one and has no
	// password. See As for a different user.
	Token string
	// Contacts is the address book of the next start.
	Contacts contacts.Reader
	// Translator is the address of the free translation of the next start.
	Translator string
	// Transcriber writes voice messages as text after the next start.
	Transcriber *transcribe.Program
	// OnDevice has the files for the devices after the next start.
	OnDevice *ondevice.Library
	// Voice changes the format of a voice message after the next start.
	Voice *voice.Converter
	// Google is the registration for the sign-in with Google, or nil.
	Google *email.Google
	// Telegram is the app of the server at Telegram, for the next start.
	Telegram telegram.App
	// AppleLogin is the registration for the login with Apple, or nil.
	AppleLogin *apple.Login
	// Firebase sends the notifications to the Android app, or nil.
	Firebase *firebase.Sender
	// Ollama runs the models of this computer after the next start, or is nil.
	Ollama *ollama.Server
	// Apple sends them to the iPhone app, or nil.
	Apple *apple.Sender
	// SignOfLife is the time between two signs of life to a phone, for the next start.
	SignOfLife time.Duration
	// PhoneSMS has the Android phones with their own SMS, for the next start.
	PhoneSMS *phonesms.Phones
	// World gets the map after the next start.
	World *worldmap.Map
	// Gifs is the GIF search after the next start.
	Gifs *gifs.Library
	// Site has the addresses of a hub on the internet, for the next start.
	Site hub.Site
	// Install tells how the server was installed, for the next start.
	Install hub.Install
	// Logs has the last lines of the log that the first user can read.
	Logs    *hub.LogBook
	drivers []connector.Driver
	log     *fake.Log
	fakes   []*fake.Network
	t       *testing.T
	stop    func()
}

// Start starts a hub with simulated networks. It stops at the end of the test.
func Start(t *testing.T) *Env {
	t.Helper()
	nets, log := fake.Defaults(20 * time.Millisecond)
	e := &Env{Nets: map[string]*fake.Network{}, Pool: plain(t), Contacts: contacts.Simulated, World: worldmap.Simulated(), Gifs: gifs.Simulated(), t: t, fakes: nets, log: log}
	for _, n := range nets {
		e.Nets[n.Network()] = n
	}
	e.run()
	return e
}

// StartReal starts a hub without accounts, as for a new user. The drivers are
// the networks that it can connect.
func StartReal(t *testing.T, drivers ...connector.Driver) *Env {
	t.Helper()
	e := &Env{Pool: plain(t), drivers: drivers, t: t}
	e.run()
	return e
}

// StartNew starts a hub without accounts, whose user has the start values of a
// new user.
func StartNew(t *testing.T) *Env {
	t.Helper()
	e := &Env{Pool: database(t), t: t}
	e.run()
	return e
}

// Restart stops a hub of StartReal and starts it again with the same database.
func (e *Env) Restart() {
	e.t.Helper()
	e.stop()
	e.run()
}

func adminURL() string {
	if url := os.Getenv("TUTTI_TEST_DATABASE_URL"); url != "" {
		return url
	}
	return "postgres://tutti:tutti@127.0.0.1:55433/tutti"
}

func databaseURL(name string) string {
	admin := adminURL()
	return admin[:strings.LastIndex(admin, "/")+1] + name + "?pool_max_conns=8"
}

// template returns the name of an empty database with all the migrations. A
// test copies it, which is faster than the migrations. All the test programs
// share it, and it stays for the next run. Its name has a hash of the
// migrations, so a change of a file makes a new one.
var template = sync.OnceValues(func() (string, error) {
	ctx := context.Background()
	hash := sha256.New()
	if err := fs.WalkDir(store.Migrations(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(store.Migrations(), path)
		_, _ = fmt.Fprintf(hash, "%s %d\n%s", path, len(body), body)
		return err
	}); err != nil {
		return "", err
	}
	name := fmt.Sprintf("template_test_%x", hash.Sum(nil)[:8])
	conn, err := pgx.Connect(ctx, adminURL())
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close(ctx) }()
	// One program makes it, and the others wait. The end of the connection
	// opens the lock.
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(hashtext($1))", name); err != nil {
		return "", err
	}
	// A complete template accepts no connections, because Postgres copies
	// only a database that nobody uses. A template that accepts them is from
	// a program that stopped in the middle.
	var ready bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1 AND NOT datallowconn)", name).Scan(&ready); err != nil || ready {
		return name, err
	}
	for _, sql := range []string{"DROP DATABASE IF EXISTS " + name + " WITH (FORCE)", "CREATE DATABASE " + name} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			return "", err
		}
	}
	pool, err := store.Open(ctx, databaseURL(name))
	if err != nil {
		return "", err
	}
	pool.Close()
	_, err = conn.Exec(ctx, "ALTER DATABASE "+name+" ALLOW_CONNECTIONS false")
	return name, err
})

// plain gives a database whose new users have only the options that they always
// had. With the start values, a message waits five seconds before it leaves.
func plain(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := database(t)
	if _, err := pool.Exec(context.Background(), `ALTER TABLE settings ALTER COLUMN options SET DEFAULT '{"enterIsSend": true, "autoLockMinutes": 5}'`); err != nil {
		t.Fatal(err)
	}
	return pool
}

func database(t *testing.T) *pgxpool.Pool {
	t.Helper()
	from, err := template()
	if err != nil {
		t.Fatalf("the test database does not answer, run: make db (%v)", err)
	}
	ctx := context.Background()
	exec := func(sql string) {
		conn, err := pgx.Connect(ctx, adminURL())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(ctx) }()
		if _, err := conn.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec("CREATE DATABASE " + name + " TEMPLATE " + from)
	t.Cleanup(func() { exec("DROP DATABASE " + name + " WITH (FORCE)") })
	// Open finds nothing to do, except after an update of the job queue, whose
	// tables are not in the hash.
	pool, err := store.Open(ctx, databaseURL(name))
	if err != nil {
		t.Fatal(err)
	}
	cfg := pool.Config()
	pool.Close()
	cfg.ConnConfig.Tracer = tracer{}
	if pool, err = pgxpool.NewWithConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// networks gives the networks of the test to the first user, and new ones to
// the others.
func (e *Env) networks(owner, _ string) hub.Networks {
	n := hub.Networks{Simulated: e.fakes, Log: e.log, Drivers: e.drivers, Contacts: e.Contacts}
	if owner != hub.FirstUser && e.fakes != nil {
		n.Simulated, n.Log = fake.Defaults(20 * time.Millisecond)
	}
	return n
}

// session adds a session to each request.
type session struct {
	token string
	next  http.RoundTripper
}

func (s session) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+s.token)
	return s.next.RoundTrip(r)
}

// As returns the environment of a different user of the same server.
func (e *Env) As(ownerID string) *Env {
	e.t.Helper()
	other, ctx := *e, context.Background()
	var err error
	if other.Token, err = e.Server.OpenSession(ctx, ownerID); err != nil {
		e.t.Fatal(err)
	}
	if other.Hub, err = e.Server.Hub(ctx, ownerID); err != nil {
		e.t.Fatal(err)
	}
	other.HTTP = &http.Client{Transport: session{other.Token, http.DefaultTransport}}
	other.TuttiServiceClient = tuttiv1connect.NewTuttiServiceClient(other.HTTP, e.URL)
	other.Fake = tuttiv1connect.NewFakeServiceClient(other.HTTP, e.URL)
	return &other
}

func (e *Env) run() {
	e.t.Helper()
	ctx := context.Background()
	box, err := secret.NewBox(make([]byte, 32))
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.Pool.Exec(ctx, "INSERT INTO owner (id, name) VALUES ('me', 'Tom') ON CONFLICT DO NOTHING"); err != nil {
		e.t.Fatal(err)
	}
	e.Logs = hub.NewLogBook(slog.NewTextHandler(io.Discard, nil))
	h, err := hub.NewServer(ctx, hub.ServerConfig{Pool: e.Pool, Secrets: box, Networks: e.networks, Translator: e.Translator, Transcriber: e.Transcriber, Fonts: fonts.Simulated(e.t.TempDir()), OnDevice: cmp.Or(e.OnDevice, ondevice.New(e.t.TempDir(), nil, nil)), Voice: e.Voice, Google: e.Google, Telegram: e.Telegram, AppleLogin: e.AppleLogin, Firebase: e.Firebase, Ollama: e.Ollama, Apple: e.Apple, SignOfLife: e.SignOfLife, PhoneSMS: e.PhoneSMS, Site: e.Site, World: e.World, Gifs: e.Gifs, Install: e.Install, Logs: e.Logs})
	if err != nil {
		e.t.Fatal(err)
	}
	e.Server = h
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- h.Run(runCtx) }()
	server := httptest.NewServer(hub.Handler(h, "", "", e.Site))
	e.stop = sync.OnceFunc(func() {
		server.CloseClientConnections()
		server.Close()
		cancel()
		if err := <-done; err != nil {
			e.t.Errorf("hub: %v", err)
		}
	})
	e.t.Cleanup(e.stop)
	e.URL = server.URL
	first := e.As(hub.FirstUser)
	e.Hub, e.Token, e.HTTP, e.TuttiServiceClient, e.Fake = first.Hub, first.Token, first.HTTP, first.TuttiServiceClient, first.Fake
}

// Eventually waits until check returns true.
func (e *Env) Eventually(what string, check func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			e.t.Fatalf("timeout: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Must fails the test on an error.
func Must[T any](v T, err error) func(t *testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// Receive simulates a message and waits until the hub stores it. It returns
// the ID of the person.
func (e *Env) Receive(network, address, name, body string) string {
	e.t.Helper()
	Must(e.Fake.Receive(e.t.Context(), &tuttiv1.ReceiveRequest{Network: network, FromAddress: address, FromName: name, Body: body}))(e.t)
	var id string
	e.Eventually("receive "+body, func() bool {
		err := e.Pool.QueryRow(e.t.Context(), `SELECT i.person_id FROM message m JOIN identity i ON i.id = m.sender_identity_id
			WHERE i.network = $1 AND i.address = $2 AND $3 LIKE '%' || m.body`, network, address, body).Scan(&id)
		return err == nil
	})
	return id
}

// Sent returns "network:body" for each message that left, in order.
func (e *Env) Sent() []string {
	e.t.Helper()
	var out []string
	for _, m := range Must(e.Fake.ListSent(e.t.Context(), &tuttiv1.ListSentRequest{}))(e.t).Messages {
		out = append(out, m.Network+":"+m.Body)
	}
	return out
}
