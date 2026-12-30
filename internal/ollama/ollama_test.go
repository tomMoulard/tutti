package ollama

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNew(t *testing.T) {
	folder := t.TempDir()
	t.Setenv("OLLAMA_MODELS", filepath.Join(folder, "not", "here", "yet"))
	for address, good := range map[string]bool{
		"http://localhost:11434": true, "http://127.0.0.1:1/": true, "http://[::1]:1": true,
		"http://192.168.1.2:11434": false, "https://example.com": false, "localhost:11434": false, "http://a b": false,
	} {
		if s, err := New(address); (err == nil) != good || (good && strings.HasSuffix(s.URL, "/")) {
			t.Errorf("%s = %v, %v", address, s, err)
		}
	}
	s, err := New("http://localhost:1")
	if err != nil {
		t.Fatal(err)
	}
	if free, err := s.Free(); err != nil || free <= 0 {
		t.Errorf("free = %d, %v", free, err)
	}
	if _, err := freeSpace(folder + "/a\x00b"); err == nil {
		t.Error("a folder that cannot exist has free space")
	}
	t.Setenv("OLLAMA_MODELS", "")
	t.Setenv("HOME", folder)
	if s, err := New("http://localhost:1"); err != nil || !slices.Equal(s.Folders, []string{folder + "/.ollama/models", "/usr/share/ollama/.ollama/models"}) {
		t.Errorf("the usual folders = %v, %v", s, err)
	}
	t.Setenv("HOME", "")
	if _, err := New("http://localhost:1"); err == nil {
		t.Error("no error without a home folder")
	}
}

// The service of Linux has its own folder, so the home folder tells nothing
// when it has no models.
func TestFoldersOfTheModels(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	home, service := filepath.Join(top, "home", "models"), filepath.Join(top, "service", "models")
	s := &Server{Folders: []string{home, service}}
	inUse := func(want ...string) {
		t.Helper()
		if got := s.inUse(); !slices.Equal(got, want) {
			t.Errorf("in use = %v, want %v", got, want)
		}
	}
	add := func(file string, size int) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	inUse(home, service)
	add(service+"/blobs/sha256-a", 1<<20)
	add(service+"/blobs/sha256-b-partial", 1<<20)
	add(service+"/blobs/sha256-other", 1<<20)
	inUse(service)
	// A part that starts has its complete size, but uses no space.
	add(service+"/blobs/sha256-c-partial", 0)
	if err := os.Truncate(service+"/blobs/sha256-c-partial", 1<<30); err != nil {
		t.Fatal(err)
	}
	if n := s.OnDisk([]string{"sha256:a", "sha256:b", "sha256:c", "sha256:d"}); n < 2<<20 || n >= 3<<20 {
		t.Errorf("on the disk = %d", n)
	}
	if free, err := s.free(); err != nil || free <= 0 {
		t.Errorf("free = %d, %v", free, err)
	}

	// Tutti cannot know which of two folders Ollama uses.
	add(home+"/blobs/sha256-other", 1)
	inUse(home, service)
	if n := s.OnDisk([]string{"sha256:a"}); n != 0 {
		t.Errorf("on the disk that has no part = %d", n)
	}

	// The folder of the service is closed for the user of the hub.
	closed := filepath.Join(top, "service")
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) }) //nolint:gosec // The test deletes the folder.
	inUse(home, service)
	if free, err := s.free(); err != nil || free <= 0 {
		t.Errorf("free above a closed folder = %d, %v", free, err)
	}
	s.Folders = []string{top + "/a\x00b"}
	if _, err := s.free(); err == nil {
		t.Error("a folder that cannot exist has free space")
	}
}

// server answers each request with one text.
func server(t *testing.T, status int, text string) *Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(text))
	}))
	t.Cleanup(s.Close)
	return &Server{URL: s.URL}
}

func TestInstalled(t *testing.T) {
	t.Parallel()
	got, err := server(t, 200, `{"models": [{"name": "a:1b", "size": 3}, {"name": "b:2b"}]}`).Installed(t.Context())
	if err != nil || !slices.Equal(got, []string{"a:1b", "b:2b"}) {
		t.Errorf("installed = %v, %v", got, err)
	}
	for want, s := range map[string]*Server{
		"not valid": server(t, 200, "no JSON"), "500": server(t, 500, "broken"), "does not answer": {URL: "http://127.0.0.1:1"}, "invalid": {URL: "http://a b"},
	} {
		if _, err := s.Installed(t.Context()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestPull(t *testing.T) {
	t.Parallel()
	const start = `{"status": "pulling manifest"}
		{"status": "pulling a", "digest": "a", "total": 100}
		{"status": "pulling a", "digest": "a", "total": 100, "completed": 60}
		{"status": "pulling a", "digest": "a", "total": 100, "completed": 100}
		{"status": "pulling b", "digest": "b", "total": 5, "completed": 5}
	`
	var seen []int64
	keep := func(_ string, done int64) error { seen = append(seen, done); return nil }
	if err := server(t, 200, start+`{"status": "success"}`).Pull(t.Context(), "m", keep); err != nil || !slices.Equal(seen, []int64{0, 0, 60, 100, 105}) {
		t.Errorf("progress = %v, %v", seen, err)
	}
	for want, s := range map[string]*Server{
		"no such model": server(t, 200, start+`{"error": "no such model"}`), "stopped the download": server(t, 200, start), "404": server(t, 404, ""),
	} {
		if err := s.Pull(t.Context(), "m", keep); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	full := errors.New("full")
	if err := server(t, 200, start).Pull(t.Context(), "m", func(string, int64) error { return full }); !errors.Is(err, full) {
		t.Errorf("a full disk = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := server(t, 200, start).Pull(ctx, "m", keep); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped download = %v", err)
	}
}
