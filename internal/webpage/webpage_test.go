package webpage

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	t.Parallel()
	pixel, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	page := func(path, mediaType, text string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", mediaType)
			_, _ = w.Write([]byte(text))
		})
	}
	page("/good", "text/html; charset=iso-8859-1", "<title>No</title><meta property='og:title' content='Two  rooms, caf\xe9'>"+
		"<meta name=description content=Bright><meta property=og:image content=/pixel>")
	page("/pixel", "text/plain", string(pixel))
	page("/script", "text/html", "<title>Bad picture</title><meta property=og:image content=/svg>")
	page("/svg", "image/png", "<svg onload='alert(1)'/>")
	page("/none", "text/html", "<p>nothing")
	page("/long", "text/html", "<title>"+strings.Repeat("é", 300)+"</title>")
	page("/file", "application/zip", "PK")
	mux.Handle("/away", http.RedirectHandler("file:///etc/passwd", http.StatusFound))
	mux.Handle("/loop", http.RedirectHandler("/loop", http.StatusFound))
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)

	r := New(true)
	p, err := r.Read(t.Context(), s.URL+"/good")
	if err != nil || p.Title != "Two rooms, café" || p.Description != "Bright" || p.ImageType != "image/png" || len(p.Image) != len(pixel) {
		t.Errorf("page = %+v, %v", p, err)
	}
	if p, err := r.Read(t.Context(), s.URL+"/script"); err != nil || p.Image != nil {
		t.Errorf("a picture with a script: %+v, %v", p, err)
	}
	if p, err := r.Read(t.Context(), s.URL+"/long"); err != nil || p.Title != strings.Repeat("é", 200)+"..." {
		t.Errorf("a long title = %q, %v", p.Title, err)
	}
	for _, address := range []string{"http://a b", "file:///etc/passwd"} {
		if _, err := r.Read(t.Context(), address); err == nil {
			t.Errorf("%s works", address)
		}
	}
	for _, path := range []string{"/none", "/file", "/away", "/loop", "/missing"} {
		if p, err := r.Read(t.Context(), s.URL+path); err == nil {
			t.Errorf("%s = %+v, want an error", path, p)
		}
	}
	// The real reader must not reach this computer, also not by its name.
	for _, address := range []string{s.URL + "/good", strings.Replace(s.URL, "127.0.0.1", "localhost", 1) + "/good"} {
		if _, err := New(false).Read(t.Context(), address); !errors.Is(err, ErrPrivate) || strings.Contains(err.Error(), "dial") {
			t.Errorf("%s: error = %v", address, err)
		}
	}
}

func TestPublic(t *testing.T) {
	t.Parallel()
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "10.0.0.1": false, "192.168.1.1": false,
		"172.16.0.1": false, "169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "::1": false,
		"fe80::1": false, "fd00::1": false, "224.0.0.1": false, "64:ff9b::7f00:1": false,
	} {
		if got := public(netip.MustParseAddr(ip)); got != want {
			t.Errorf("public(%s) = %v", ip, got)
		}
	}
}

func TestFile(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("12345")) }))
	t.Cleanup(s.Close)
	if data, err := New(true).File(t.Context(), s.URL, 5); err != nil || string(data) != "12345" {
		t.Errorf("file = %q, %v", data, err)
	}
	if _, err := New(true).File(t.Context(), s.URL, 4); err == nil {
		t.Error("a large file has no error")
	}
	if _, err := New(false).File(t.Context(), s.URL, 5); err == nil {
		t.Error("a private address has no error")
	}
}
