// Package hubtest starts a complete hub with fake networks and its own
// database, for tests.
package hubtest

import (
	"context"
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
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/email"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/contacts"
	"github.com/tomMoulard/tutti/internal/hub"
	"github.com/tomMoulard/tutti/internal/secret"
	"github.com/tomMoulard/tutti/internal/store"
	"github.com/tomMoulard/tutti/internal/transcribe"
	"github.com/tomMoulard/tutti/internal/voice"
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
	// Voice changes the format of a voice message after the next start.
	Voice *voice.Converter
	// Google is the registration for the sign-in with Google, or nil.
	Google *email.Google
	// Site has the addresses of a hub on the internet, for the next start.
	Site    hub.Site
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
	e := &Env{Nets: map[string]*fake.Network{}, Pool: database(t), Contacts: contacts.Simulated, t: t, fakes: nets, log: log}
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
	e := &Env{Pool: database(t), drivers: drivers, t: t}
	e.run()
	return e
}

// Restart stops a hub of StartReal and starts it again with the same database.
func (e *Env) Restart() {
	e.t.Helper()
	e.stop()
	e.run()
}

func database(t *testing.T) *pgxpool.Pool {
	t.Helper()
	admin := os.Getenv("TUTTI_TEST_DATABASE_URL")
	if admin == "" {
		admin = "postgres://tutti:tutti@127.0.0.1:55433/tutti"
	}
	ctx := context.Background()
	exec := func(sql string) {
		conn, err := pgx.Connect(ctx, admin)
		if err != nil {
			t.Fatalf("the test database does not answer, run: make db (%v)", err)
		}
		defer func() { _ = conn.Close(ctx) }()
		if _, err := conn.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec("CREATE DATABASE " + name)
	t.Cleanup(func() { exec("DROP DATABASE " + name + " WITH (FORCE)") })
	pool, err := store.Open(ctx, admin[:strings.LastIndex(admin, "/")+1]+name+"?pool_max_conns=8")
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
	h, err := hub.NewServer(ctx, hub.ServerConfig{Pool: e.Pool, Secrets: box, Networks: e.networks, Translator: e.Translator, Transcriber: e.Transcriber, Voice: e.Voice, Google: e.Google, Site: e.Site})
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
