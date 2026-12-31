package main

import (
	"context"
	"flag"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/hubtest"
)

// start runs the program with these arguments.
func start(ctx context.Context, args ...string) error {
	flag.CommandLine = flag.NewFlagSet("hub", flag.ContinueOnError)
	os.Args = append([]string{"hub"}, args...)
	return run(ctx)
}

//nolint:paralleltest // The arguments and the variables belong to the process.
func TestStart(t *testing.T) {
	e := hubtest.StartReal(t)
	t.Setenv("TUTTI_DATABASE_URL", e.Pool.Config().ConnString())
	key := filepath.Join(t.TempDir(), "secret.key")
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close() //nolint:errcheck // The end of the test.
	short := filepath.Join(t.TempDir(), "short.key")
	if err := os.WriteFile(short, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	for want, args := range map[string][]string{
		"add -fake":                {"-seed"},
		"the secret key has":       {"-key-file", short},
		"address already in use":   {"-key-file", key, "-addr", busy.Addr().String()},
		"bind: address already in": {"-key-file", key, "-fake", "-addr", busy.Addr().String()},
	} {
		if err := start(t.Context(), args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v = %v", args, err)
		}
	}

	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	t.Setenv("TUTTI_APP_URL", "https://app.example.com")
	if err := start(t.Context()); err == nil || !strings.Contains(err.Error(), "two different addresses") {
		t.Errorf("only one address = %v", err)
	}
	t.Setenv("TUTTI_APP_URL", "")
	t.Setenv("TUTTI_APPLE_LOGIN_KEY", "a key without its names")
	if err := start(t.Context(), "-key-file", key); err == nil || !strings.Contains(err.Error(), "TUTTI_APPLE_LOGIN_KEY") {
		t.Errorf("a registration at Apple without its names = %v", err)
	}
	t.Setenv("TUTTI_APPLE_LOGIN_KEY", "")
	t.Setenv("TUTTI_OLLAMA_URL", "http://192.168.1.2:11434")
	if err := start(t.Context(), "-key-file", key); err == nil || !strings.Contains(err.Error(), "TUTTI_OLLAMA_URL") {
		t.Errorf("an Ollama on a different computer = %v", err)
	}
	t.Setenv("TUTTI_OLLAMA_URL", "http://127.0.0.1:9")
	if s, err := ollamaServer(true); err != nil {
		t.Error(err)
	} else if free, err := s.Free(); err != nil || free != 50e9 {
		t.Errorf("the simulated disk = %d, %v", free, err)
	}
	t.Setenv("TUTTI_OLLAMA_URL", "")
	t.Setenv("TUTTI_TELEGRAM_HASH", "0123456789abcdef")
	if err := start(t.Context(), "-key-file", key); err == nil || !strings.Contains(err.Error(), "TUTTI_TELEGRAM_ID") || strings.Contains(err.Error(), "0123456789abcdef") {
		t.Errorf("an API hash without its ID = %v", err)
	}
	t.Setenv("TUTTI_TELEGRAM_ID", "12345")
	t.Setenv("TUTTI_TEAMS_ID", "x")
	if err := start(t.Context(), "-key-file", key); err == nil || !strings.Contains(err.Error(), "TUTTI_TEAMS_ID") {
		t.Errorf("a wrong ID for Teams = %v", err)
	}
	t.Setenv("TUTTI_TEAMS_ID", "00000000-0000-0000-0000-000000000000")
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- start(ctx, "-key-file", key, "-fake", "-seed", "-web", "", "-addr", address) }()
	e.Eventually("the hub answers", func() bool {
		res, err := http.Post("http://"+address+"/tutti.v1.UserService/GetSession", "application/json", strings.NewReader("{}"))
		if err != nil {
			return false
		}
		defer res.Body.Close() //nolint:errcheck // The status is enough.
		return res.StatusCode == http.StatusOK
	})
	stop()
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("a normal stop = %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Error("the hub does not stop")
	}

	if err := start(t.Context(), "-forget-first-password"); err != nil {
		t.Error(err)
	}
	t.Setenv("TUTTI_DATABASE_URL", "postgres://a:b@127.0.0.1:1/x")
	if err := start(t.Context()); err == nil {
		t.Error("the hub starts without a database")
	}
	if env("TUTTI_DATABASE_URL", "x") == "x" || env("TUTTI_NOTHING", "x") != "x" {
		t.Error("the variables")
	}
}
