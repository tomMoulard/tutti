// Command hub is the server of Tutti.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/applemessages"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/connector/slack"
	"github.com/tomMoulard/tutti/internal/connector/teams"
	"github.com/tomMoulard/tutti/internal/contacts"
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

// realNetworks returns the networks that this computer can connect.
func realNetworks(programs, data string) []connector.Driver {
	out := []connector.Driver{slack.Driver{}, teams.Driver{}}
	if runtime.GOOS == "darwin" {
		if d, err := applemessages.New(); err == nil {
			out = append(out, d)
		}
	}
	return append(out, bridge.Known(programs, data)...)
}

func run(ctx context.Context) error {
	addr := flag.String("addr", env("TUTTI_ADDR", "127.0.0.1:7800"), "address to listen on, for example 0.0.0.0:7800 for the devices on your Wi-Fi")
	access := flag.String("access-key-file", env("TUTTI_ACCESS_KEY_FILE", ".tutti/access.key"), "file that holds the key that other devices need")
	owner := flag.String("owner", env("TUTTI_OWNER", "Me"), "your name, as other people see it in a relay team")
	web := flag.String("web", "apps/client/dist", "folder of the web client, or empty")
	keyFile := flag.String("key-file", env("TUTTI_KEY_FILE", ".tutti/secret.key"), "file that holds the encryption key")
	helper := flag.String("contacts-app", "bin/TuttiContacts.app", "app that reads the contacts on a Mac")
	fakes := flag.Bool("fake", false, "use simulated networks, and no real account")
	seed := flag.Bool("seed", false, "add example people and messages to an empty database, needs -fake")
	bridges := flag.String("bridges", "bin/bridges", "folder of the programs for WhatsApp, SMS, and LinkedIn")
	answer := flag.Duration("answer-after", 2*time.Second, "time before a simulated person answers a call")
	flag.Parse()

	if *seed && !*fakes {
		return errors.New("example data needs simulated networks: add -fake")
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
	accessKey := ""
	if !hub.IsLoopback(*addr) {
		if accessKey, err = hub.LoadAccessKey(*access); err != nil {
			return err
		}
		slog.Info("other devices can connect with the access key", "file", *access)
	}
	var networks []*fake.Network
	var connectors []connector.Connector
	var service *hub.FakeService
	addressBook := contacts.Mac(*helper)
	if *fakes {
		var log *fake.Log
		networks, log = fake.Defaults(*answer)
		for _, n := range networks {
			connectors = append(connectors, n)
		}
		addressBook = contacts.Simulated
		service = hub.NewFakeService(networks, log)
	}
	var drivers []connector.Driver
	if !*fakes {
		drivers = realNetworks(*bridges, filepath.Join(filepath.Dir(*keyFile), "bridges"))
	}
	h, err := hub.New(ctx, hub.Config{
		Pool: pool, Connectors: connectors, Drivers: drivers, OwnerName: *owner, Secrets: secrets, Contacts: addressBook,
	})
	if err != nil {
		return err
	}
	if *seed {
		if err := hub.Seed(ctx, h, networks); err != nil {
			return err
		}
	}
	server := &http.Server{
		Addr: *addr, Handler: hub.Handler(h, service, *web, accessKey), ReadHeaderTimeout: 10 * time.Second,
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
