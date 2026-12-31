// Command hub is the server of Tutti.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/tomMoulard/tutti/internal/apple"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/applemessages"
	"github.com/tomMoulard/tutti/internal/connector/bluesky"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
	"github.com/tomMoulard/tutti/internal/connector/email"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/connector/irc"
	"github.com/tomMoulard/tutti/internal/connector/slack"
	"github.com/tomMoulard/tutti/internal/connector/teams"
	"github.com/tomMoulard/tutti/internal/connector/telegram"
	"github.com/tomMoulard/tutti/internal/connector/zulip"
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

// realNetworks returns the networks that a user can connect on this computer.
// The Messages app has the messages of the person who owns the Mac, so this
// person must permit the other users. Each user has a folder for the bridges.
func realNetworks(owner, name, programs, data string, teamsApp teams.App) []connector.Driver {
	out := []connector.Driver{slack.Driver{}, teams.Driver{App: teamsApp}, zulip.Driver{}, irc.Driver{}, bluesky.Driver{}}
	guest := ""
	if owner != hub.FirstUser {
		data, guest = filepath.Join(data, owner), name
	}
	if runtime.GOOS == "darwin" {
		if d, err := applemessages.New(); err == nil {
			d.Guest = guest
			out = append(out, d)
		}
	}
	return append(out, bridge.Known(programs, data)...)
}

// signInSite returns the address of the hub that Google and Apple open after a
// sign-in: on the internet, or on this computer only.
func signInSite(addr string) (string, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("the address to listen on: %w", err)
	}
	return env("TUTTI_API_URL", "http://localhost:"+port), nil
}

// googleClient returns the registration of this hub at Google, or nil.
func googleClient(site string) (*email.Google, error) {
	g := email.NewGoogle(os.Getenv("TUTTI_GOOGLE_ID"), os.Getenv("TUTTI_GOOGLE_SECRET"), site+hub.GooglePath)
	if text := os.Getenv("TUTTI_GOOGLE_SIMULATED"); g != nil && text != "" { // For the browser tests.
		if err := json.Unmarshal([]byte(text), g); err != nil {
			return nil, fmt.Errorf("the simulated Google: %w", err)
		}
	}
	return g, nil
}

// appAtTeams returns the registration of this hub at Microsoft, or nothing.
func appAtTeams() (teams.App, error) {
	app := teams.App{Client: os.Getenv("TUTTI_TEAMS_ID"), Tenant: os.Getenv("TUTTI_TEAMS_TENANT")}
	if app == (teams.App{}) {
		return app, nil
	}
	if err := app.Check(); err != nil {
		return app, fmt.Errorf("TUTTI_TEAMS_ID and TUTTI_TEAMS_TENANT: %w", err)
	}
	return app, nil
}

// appAtTelegram returns the registration of this hub at Telegram, or nothing.
func appAtTelegram() (telegram.App, error) {
	app, err := telegram.ParseApp(os.Getenv("TUTTI_TELEGRAM_ID"), os.Getenv("TUTTI_TELEGRAM_HASH"))
	if err != nil {
		return app, fmt.Errorf("TUTTI_TELEGRAM_ID and TUTTI_TELEGRAM_HASH: %w", err)
	}
	return app, nil
}

// appleLogin returns the registration of this hub at Apple for the login, or nil.
func appleLogin(site string) (*apple.Login, error) {
	l, err := apple.NewLogin(apple.Registration{
		ID: os.Getenv("TUTTI_APPLE_LOGIN_ID"), Team: os.Getenv("TUTTI_APPLE_TEAM"),
		KeyID: os.Getenv("TUTTI_APPLE_LOGIN_KEY_ID"), Key: os.Getenv("TUTTI_APPLE_LOGIN_KEY"), Redirect: site + hub.ApplePath,
	})
	if err != nil {
		return nil, fmt.Errorf("TUTTI_APPLE_LOGIN_KEY: %w", err)
	}
	if address := os.Getenv("TUTTI_APPLE_LOGIN_SIMULATED"); l != nil && address != "" { // For the browser tests.
		l.AuthURL, l.TokenURL = address+"/auth", address+"/token"
	}
	return l, nil
}

// firebaseSender returns what sends to the Android app, or nil.
func firebaseSender() (*firebase.Sender, error) {
	s, err := firebase.New(os.Getenv("TUTTI_FIREBASE_ACCOUNT"))
	if err != nil {
		return nil, fmt.Errorf("TUTTI_FIREBASE_ACCOUNT: %w", err)
	}
	if address := os.Getenv("TUTTI_FIREBASE_SIMULATED"); s != nil && address != "" { // For the browser tests.
		s.API = address
	}
	return s, nil
}

// ollamaServer returns the program that runs the models of this computer. A hub
// with simulated networks has one only for a browser test, which simulates the
// program and its disk too.
func ollamaServer(simulated bool) (*ollama.Server, error) {
	address := os.Getenv("TUTTI_OLLAMA_URL")
	if address == "" && simulated {
		return nil, nil //nolint:nilnil // The function is optional.
	}
	s, err := ollama.New(cmp.Or(address, "http://localhost:11434"))
	if err != nil {
		return nil, fmt.Errorf("TUTTI_OLLAMA_URL: %w", err)
	}
	if simulated {
		s.Folders, s.Free = nil, func() (int64, error) { return 50e9, nil }
	}
	return s, nil
}

// appleSender returns what sends to the iPhone app, or nil.
func appleSender() (*apple.Sender, error) {
	s, err := apple.New(apple.Account{
		Team: os.Getenv("TUTTI_APPLE_TEAM"), KeyID: os.Getenv("TUTTI_APPLE_KEY_ID"), Key: os.Getenv("TUTTI_APPLE_KEY"),
		App: env("TUTTI_APPLE_APP", "app.tommoulard.tutti"), // The same name as in apps/ios/Tutti.xcodeproj.
	})
	if err != nil {
		return nil, fmt.Errorf("TUTTI_APPLE_KEY: %w", err)
	}
	if address := os.Getenv("TUTTI_APPLE_SIMULATED"); s != nil && address != "" { // For the browser tests.
		s.API = address
	}
	return s, nil
}

// gifLibrary returns the GIF search, or nil when the operator gave no key.
func gifLibrary(simulated bool) *gifs.Library {
	if simulated {
		return gifs.Simulated()
	}
	if key := os.Getenv("TUTTI_GIPHY_KEY"); key != "" {
		return gifs.New(key)
	}
	return nil
}

func run(ctx context.Context) error {
	addr := flag.String("addr", env("TUTTI_ADDR", "127.0.0.1:7800"), "address to listen on")
	web := flag.String("web", "apps/client/dist", "folder of the web client, or empty")
	android := flag.String("android-app", env("TUTTI_ANDROID_APP", "bin/Tutti.apk"), "Android app that a phone downloads at /tutti.apk: a file, or an https address")
	keyFile := flag.String("key-file", env("TUTTI_KEY_FILE", ".tutti/secret.key"), "file that holds the encryption key")
	helper := flag.String("contacts-app", "bin/TuttiContacts.app", "app that reads the contacts on a Mac")
	fakes := flag.Bool("fake", false, "use simulated networks, and no real account")
	seed := flag.Bool("seed", false, "add example people and messages to an empty database, needs -fake")
	bridges := flag.String("bridges", "bin/bridges", "folder of the programs for WhatsApp, Signal, SMS, LinkedIn, Instagram, Messenger, Google Voice, X, Google Chat, and Discord")
	forget := flag.Bool("forget-first-password", false, "let the next visitor create the first account again, with its data, then stop")
	answer := flag.Duration("answer-after", 2*time.Second, "time before a simulated person answers a call")
	flag.Parse()

	logs := hub.NewLogBook(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(slog.New(logs))
	if *seed && !*fakes {
		return errors.New("example data needs simulated networks: add -fake")
	}
	site, err := hub.ParseSite(os.Getenv("TUTTI_APP_URL"), os.Getenv("TUTTI_API_URL"))
	if err != nil {
		return err
	}
	pool, err := store.Open(ctx, env("TUTTI_DATABASE_URL", "postgres://tutti:tutti@127.0.0.1:55433/tutti"))
	if err != nil {
		return err
	}
	defer pool.Close()
	if *forget {
		return hub.ForgetFirstPassword(ctx, pool)
	}
	secrets, err := secret.LoadBox(*keyFile)
	if err != nil {
		return err
	}
	teamsApp, err := appAtTeams()
	if err != nil {
		return err
	}
	telegramApp, err := appAtTelegram()
	if err != nil {
		return err
	}
	networks := func(owner, name string) hub.Networks {
		if *fakes {
			simulated, log := fake.Defaults(*answer)
			return hub.Networks{Simulated: simulated, Log: log, Contacts: contacts.Simulated}
		}
		n := hub.Networks{Drivers: realNetworks(owner, name, *bridges, filepath.Join(filepath.Dir(*keyFile), "bridges"), teamsApp)}
		if owner == hub.FirstUser {
			n.Contacts = contacts.Mac(*helper)
		}
		return n
	}
	signIns, err := signInSite(*addr)
	if err != nil {
		return err
	}
	google, err := googleClient(signIns)
	if err != nil {
		return err
	}
	withApple, err := appleLogin(signIns)
	if err != nil {
		return err
	}
	sender, err := firebaseSender()
	if err != nil {
		return err
	}
	local, err := ollamaServer(*fakes)
	if err != nil {
		return err
	}
	iphones, err := appleSender()
	if err != nil {
		return err
	}
	world := worldmap.New(worldmap.Services{
		Tiles: env("TUTTI_MAP_URL", worldmap.DefaultTiles), Search: env("TUTTI_PLACES_URL", worldmap.DefaultSearch), Near: os.Getenv("TUTTI_NEAR_URL"),
	})
	fontFolder := filepath.Join(filepath.Dir(*keyFile), "fonts")
	letters := fonts.New(fontFolder)
	if *fakes {
		world, letters = worldmap.Simulated(), fonts.Simulated(fontFolder)
	}
	// The first files here were for speech. A new name makes each hub download them again.
	deviceFiles := filepath.Join(filepath.Dir(*keyFile), "speech")
	h, err := hub.NewServer(ctx, hub.ServerConfig{
		Pool: pool, Secrets: secrets, Networks: networks, Seed: *seed,
		Translator: os.Getenv("TUTTI_TRANSLATE_URL"), Voice: voice.Find(), Google: google, Telegram: telegramApp, AppleLogin: withApple, Firebase: sender, Ollama: local, Apple: iphones, Contact: os.Getenv("TUTTI_APP_URL"), Transcriber: transcribe.Find(os.Getenv("TUTTI_WHISPER_MODEL")), Site: site, World: world, Gifs: gifLibrary(*fakes),
		Logs:     logs,
		Fonts:    letters,
		OnDevice: ondevice.New(deviceFiles, ondevice.Speech, ondevice.Translation),
		Install:  hub.Install{Image: os.Getenv("TUTTI_IMAGE"), Commands: os.Getenv("TUTTI_UPDATE_COMMANDS"), Updates: os.Getenv("TUTTI_UPDATE_FOLDER")},
	})
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr: *addr, Handler: hub.Handler(h, *web, *android, site), ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10,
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
