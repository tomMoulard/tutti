package gifs

import (
	"bytes"
	"errors"
	"image/gif"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// service starts a GIF service with one answer.
func service(t *testing.T, answer http.HandlerFunc) *Library {
	t.Helper()
	s := httptest.NewServer(answer)
	t.Cleanup(s.Close)
	l := New("secret-key")
	l.api, l.media = s.URL+"/v1/gifs", s.URL+"/media"
	return l
}

func TestFindAndGet(t *testing.T) {
	t.Parallel()
	var asked []string
	l := service(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+" "+r.URL.Query().Get("q")+" "+r.URL.Query().Get("api_key"))
		_, _ = w.Write([]byte(`{"data":[{"id":"a1","title":"A train","images":{}}]}`))
	})
	for _, words := range []string{"train & bus", ""} {
		if found, err := l.Find(t.Context(), words); err != nil || len(found) != 1 || found[0] != (GIF{"a1", "A train"}) {
			t.Errorf("%q = %v, %v", words, found, err)
		}
	}
	for _, full := range []bool{false, true} {
		if _, err := l.Get(t.Context(), "a1", full); err != nil {
			t.Error(err)
		}
	}
	want := "/v1/gifs/search train & bus secret-key,/v1/gifs/trending  secret-key,/media/a1/200w.gif  ,/media/a1/giphy-downsized.gif  "
	if got := strings.Join(asked, ","); got != want {
		t.Errorf("asked %q, want %q", got, want)
	}
}

func TestProblems(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]http.HandlerFunc{
		"an error":  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"no JSON":   func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) },
		"too large": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, maxFile+1)) },
	} {
		if _, err := service(t, answer).Find(t.Context(), "x"); err == nil {
			t.Errorf("%s has no error", name)
		}
	}
	l := service(t, http.NotFound)
	for _, id := range []string{"none", "../a", "", "a/b"} {
		if _, err := l.Get(t.Context(), id, true); !errors.Is(err, ErrUnknown) {
			t.Errorf("%q = %v", id, err)
		}
	}
	for _, api := range []string{"http://127.0.0.1:1", "http://a b"} {
		l.api = api
		if _, err := l.Find(t.Context(), "x"); err == nil || strings.Contains(err.Error(), "secret-key") {
			t.Errorf("the error = %v", err)
		}
	}
}

func TestSimulated(t *testing.T) {
	t.Parallel()
	l := Simulated()
	if all, err := l.Find(t.Context(), ""); err != nil || len(all) != len(examples) {
		t.Errorf("all = %v, %v", all, err)
	}
	found, err := l.Find(t.Context(), "TRAIN")
	if err != nil || len(found) != 1 {
		t.Fatalf("train = %v, %v", found, err)
	}
	data, err := l.Get(t.Context(), found[0].ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if film, err := gif.DecodeAll(bytes.NewReader(data)); err != nil || len(film.Image) < 2 {
		t.Errorf("the picture does not move: %v", err)
	}
	if _, err := l.Get(t.Context(), "none", false); !errors.Is(err, ErrUnknown) {
		t.Errorf("an unknown GIF = %v", err)
	}
}
