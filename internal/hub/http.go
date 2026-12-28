package hub

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
)

// Handler serves the API, the web client, and the fake services when fakes is
// not nil. An empty webDir serves no web client.
func Handler(h *Hub, fakes *FakeService, webDir string) http.Handler {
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
	return noOtherSites(mux)
}

// noOtherSites refuses requests that a web page sends through a DNS name that it
// controls, and requests from other origins. The API has no login yet, so this
// is the only protection against other pages in the browser.
func noOtherSites(next http.Handler) http.Handler {
	next = http.NewCrossOriginProtection().Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAddress(r.Host) {
			http.Error(w, "open Tutti with localhost or with the numbers of the address", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isAddress tells if a host, with or without a port, is not a DNS name.
func isAddress(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	return host == "localhost" || net.ParseIP(host) != nil
}
