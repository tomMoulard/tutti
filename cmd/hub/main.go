// Command hub is the server of Tutti.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/hub"
	"github.com/tomMoulard/tutti/internal/secret"
	"github.com/tomMoulard/tutti/internal/store"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)
	stop()
	if err != nil {
		slog.Error("hub stopped", "error", err)
		os.Exit(1)
	}
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func run(ctx context.Context) error {
	addr := flag.String("addr", env("TUTTI_ADDR", "127.0.0.1:7800"), "address to listen on, this computer only")
	owner := flag.String("owner", env("TUTTI_OWNER", "Me"), "your name, as other people see it in a relay team")
	web := flag.String("web", "apps/client/dist", "folder of the web client, or empty")
	keyFile := flag.String("key-file", env("TUTTI_KEY_FILE", ".tutti/secret.key"), "file that holds the encryption key")
	fakes := flag.Bool("fake", false, "use simulated networks")
	seed := flag.Bool("seed", false, "add example people and messages to an empty database, needs -fake")
	answer := flag.Duration("answer-after", 2*time.Second, "time before a simulated person answers a call")
	flag.Parse()

	if !*fakes {
		return errors.New("only simulated networks exist now: start the hub with -fake")
	}
	if !hub.IsLoopback(*addr) {
		return fmt.Errorf("%s is not on this computer: the API has no login yet, so the hub refuses to start", *addr)
	}
	pool, err := store.Open(ctx, env("TUTTI_DATABASE_URL", "postgres://tutti:tutti@127.0.0.1:55433/tutti"))
	if err != nil {
		return err
	}
	defer pool.Close()
	secrets, err := secret.LoadBox(*keyFile)
	if err != nil {
		return err
	}
	networks, log := fake.Defaults(*answer)
	connectors := make([]connector.Connector, len(networks))
	for i, n := range networks {
		connectors[i] = n
	}
	h, err := hub.New(ctx, hub.Config{Pool: pool, Connectors: connectors, OwnerName: *owner, Secrets: secrets})
	if err != nil {
		return err
	}
	if *seed {
		if err := hub.Seed(ctx, h, networks); err != nil {
			return err
		}
	}
	server := &http.Server{
		Addr: *addr, Handler: hub.Handler(h, hub.NewFakeService(networks, log), *web), ReadHeaderTimeout: 10 * time.Second,
	}
	failed, hubDone := make(chan error, 1), make(chan error, 1)
	go func() { hubDone <- h.Run(ctx) }()
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("Tutti is ready", "url", "http://"+*addr)
	select {
	case err := <-failed:
		return err
	case err := <-hubDone:
		_ = server.Close()
		return err
	case <-ctx.Done():
	}
	_ = server.Close() // Subscriptions never end, so a graceful stop waits forever.
	return <-hubDone   // Wait for the job queue.
}
