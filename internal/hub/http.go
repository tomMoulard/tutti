package hub

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
)

// Handler serves the API, the web client, and the fake services when fakes is
// not nil. An empty webDir serves no web client. An empty accessKey refuses each
// other computer.
func Handler(h *Hub, fakes *FakeService, webDir, accessKey string) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(tuttiv1connect.NewTuttiServiceHandler(h))
	mux.HandleFunc("GET /files/{id}", h.serveFile)
	mux.HandleFunc("POST /files", h.uploadFile)
	mux.HandleFunc("GET /export", h.serveExport)
	if fakes != nil {
		mux.Handle(tuttiv1connect.NewFakeServiceHandler(fakes))
		mux.HandleFunc("GET /fake/page", fakePage)
		mux.HandleFunc("GET /fake/page.png", fakePagePicture)
		mux.HandleFunc("GET /fake/calendar.ics", fakeCalendar)
		mux.HandleFunc("POST /fake/llm/v1/chat/completions", FakeLLM)
		mux.HandleFunc("GET /fake/llm/v1/models", fakeModels)
	}
	if webDir != "" {
		mux.Handle("/", http.FileServerFS(os.DirFS(filepath.Clean(webDir))))
	}
	return guarded(mux, accessKey)
}

// accessCookie holds the access key in the browser of a different device.
const accessCookie = "tutti_access"

// guarded refuses requests from other origins. This computer needs no key, but
// only with a local name in the address, because a web page can point its own
// DNS name to this computer. A different device needs the access key.
func guarded(next http.Handler, key string) http.Handler {
	next = http.NewCrossOriginProtection().Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The device can write any name in Host, so the real address counts too.
		if IsLoopback(r.Host) && IsLoopback(r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		if key == "" {
			http.Error(w, "Tutti answers only on this computer", http.StatusForbidden)
			return
		}
		if c, err := r.Cookie(accessCookie); err == nil && sameKey(c.Value, key) {
			next.ServeHTTP(w, r)
			return
		}
		given := r.URL.Query().Get("key")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodGet && r.URL.Path == "/" && sameKey(given, key) {
			http.SetCookie(w, &http.Cookie{ //nolint:gosec // The Wi-Fi address has no certificate, so Secure is not possible.
				Name: accessCookie, Value: key, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode,
			})
			http.Redirect(w, r, "/", http.StatusSeeOther) // The key leaves the address bar.
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(accessPage))
	})
}

func sameKey(given, key string) bool {
	return subtle.ConstantTimeCompare([]byte(strings.ToUpper(strings.TrimSpace(given))), []byte(key)) == 1
}

const accessPage = `<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>Tutti</title>
<style>body{font:16px system-ui;max-width:22rem;margin:20vh auto;padding:0 1rem;color-scheme:light dark}input,button{font:inherit;padding:.6rem;width:100%;box-sizing:border-box;margin-top:.6rem}</style>
<h1>Tutti</h1><form action="/"><label for="key">Access key of the computer that runs Tutti</label>
<input id="key" name="key" type="password" autocomplete="current-password" autofocus required><button>Open</button></form></html>
`

// LoadAccessKey reads the key that other devices need. It creates the file when
// the file does not exist.
func LoadAccessKey(path string) (string, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // The operator selects the path.
	if errors.Is(err, fs.ErrNotExist) {
		key := rand.Text()
		return key, os.WriteFile(path, []byte(key+"\n"), 0o600)
	}
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(raw))
	if len(key) < 26 {
		return "", fmt.Errorf("the access key in %s is too short: delete the file to get a new one", path)
	}
	return key, nil
}

// IsLoopback tells if a host, with or without a port, is this computer.
func IsLoopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}
