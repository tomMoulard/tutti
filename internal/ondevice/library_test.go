package ondevice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// publisher serves "content" at each address, and counts the requests.
func publisher(t *testing.T) (url string, asked *atomic.Int32) {
	t.Helper()
	asked = &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path == "/gone" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, "content")
	}))
	t.Cleanup(server.Close)
	return server.URL, asked
}

func file(name, url, content string) File {
	sum := sha256.Sum256([]byte(content))
	return File{Name: name, Bytes: int64(len(content)), URL: url, Sum: hex.EncodeToString(sum[:])}
}

func TestOpen(t *testing.T) {
	t.Parallel()
	url, asked := publisher(t)
	folder := filepath.Join(t.TempDir(), "new")
	l := New(folder, []File{file("pack", url, "content")}, nil)
	texts := make(chan string, 3)
	for range cap(texts) {
		go func() {
			f, err := l.Open(t.Context(), "pack")
			if err != nil {
				texts <- err.Error()
				return
			}
			defer f.Close() //nolint:errcheck // It only reads.
			text, _ := io.ReadAll(f)
			texts <- string(text)
		}()
	}
	for range cap(texts) {
		if text := <-texts; text != "content" {
			t.Errorf("a device got %q", text)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("the hub downloaded the pack %d times", n)
	}
}

func TestOpenKeepsNoWrongFile(t *testing.T) {
	t.Parallel()
	url, _ := publisher(t)
	folder := t.TempDir()
	blocked := filepath.Join(folder, "blocked")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for problem, f := range map[string]File{
		"checksum is wrong":  file("other", url, "CONTENT"),
		"404":                file("gone", url+"/gone", ""),
		"unsupported":        file("no address", "x://", ""),
		"missing protocol":   file("bad address", ":", ""),
		"checksum is wrong ": file("long", url, "conten"),
	} {
		_, err := New(folder, []File{f}, nil).Open(t.Context(), f.Name)
		if err == nil || !strings.Contains(err.Error(), strings.TrimSpace(problem)) {
			t.Errorf("%s = %v", f.Name, err)
		}
	}
	good := file("pack", url, "content")
	if _, err := New(filepath.Join(blocked, "folder"), []File{good}, nil).Open(t.Context(), "pack"); err == nil {
		t.Error("a file is not a folder")
	}
	if err := os.Mkdir(filepath.Join(folder, "pack.part"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := New(folder, []File{good}, nil).Open(t.Context(), "pack"); err == nil {
		t.Error("a folder is not a file")
	}
	names, _ := filepath.Glob(filepath.Join(folder, "*"))
	if len(names) != 1 || names[0] != blocked {
		t.Errorf("the folder keeps %q", names)
	}
}

func TestOpenWaits(t *testing.T) {
	t.Parallel()
	l := New(t.TempDir(), []File{file("pack", "", "")}, nil)
	l.free <- struct{}{} // A different device downloads.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := l.Open(ctx, "pack"); !errors.Is(err, context.Canceled) {
		t.Errorf("a device that left = %v", err)
	}
	if _, err := l.Open(t.Context(), "../pack"); !errors.Is(err, ErrUnknown) {
		t.Errorf("an unknown name = %v", err)
	}
}

func TestPinned(t *testing.T) {
	t.Parallel()
	names := map[string]bool{}
	for _, f := range slices.Concat(Speech, Translation) {
		if names[f.Name] || len(f.Sum) != 64 || f.Bytes == 0 || !strings.HasPrefix(f.URL, "https://") {
			t.Errorf("a wrong line: %+v", f)
		}
		names[f.Name] = true
	}
}

// All the pairs go through English, so each language needs both directions.
func TestTranslationPairs(t *testing.T) {
	t.Parallel()
	pairs := map[string][]string{}
	for _, f := range Translation {
		if len(f.Languages) == 2 {
			kind, _, _ := strings.Cut(f.Name, ".")
			pair := strings.Join(f.Languages, "-")
			pairs[pair] = append(pairs[pair], kind)
		}
	}
	for pair, kinds := range pairs {
		from, to, _ := strings.Cut(pair, "-")
		if (from == "en") == (to == "en") || pairs[to+"-"+from] == nil {
			t.Errorf("%s has no way back, or misses English", pair)
		}
		if k := strings.Join(kinds, " "); k != "model lex vocab" && k != "model lex srcvocab trgvocab" {
			t.Errorf("%s has the files %s", pair, k)
		}
	}
	if len(pairs) != 28 {
		t.Errorf("%d pairs", len(pairs))
	}
}
