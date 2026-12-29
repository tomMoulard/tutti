package hub

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
)

// Handler serves the API, the web client, and the services that a simulated hub
// calls. An empty webDir serves no web client. androidApp is the file that a
// phone can install. The files of the client are public, so that a visitor can
// log in. They hold no data of a user. On the internet, site has one address for
// the files of the client and one for the rest.
func Handler(s *Server, webDir, androidApp string, site Site) http.Handler {
	mux := http.NewServeMux()
	client := mux
	if site.public() {
		client = http.NewServeMux()
	}
	mux.Handle(tuttiv1connect.NewUserServiceHandler(accounts{s}))
	for _, path := range []string{
		"/" + tuttiv1connect.TuttiServiceName + "/", "/" + tuttiv1connect.FakeServiceName + "/", "GET /files/{id}", "POST /files", "GET /export",
	} {
		mux.HandleFunc(path, s.forUser)
	}
	mux.HandleFunc("GET "+GooglePath, googlePage)
	mux.HandleFunc("POST "+GooglePath, s.googleBack)
	if s.simulated {
		mux.HandleFunc("GET /fake/page", fakePage)
		mux.HandleFunc("GET /fake/page.png", fakePagePicture)
		mux.HandleFunc("GET /fake/calendar.ics", fakeCalendar)
		mux.HandleFunc("POST /fake/llm/v1/chat/completions", FakeLLM)
		mux.HandleFunc("GET /fake/llm/v1/models", fakeModels)
		mux.HandleFunc("POST /fake/translate", FakeTranslation)
	}
	if webDir != "" {
		pages := http.FileServerFS(os.DirFS(filepath.Clean(webDir)))
		if site.public() {
			client.HandleFunc("GET /{$}", site.page(webDir))
		}
		client.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			// The browser asks each time, so it never keeps an old version.
			w.Header().Set("Cache-Control", "no-cache")
			pages.ServeHTTP(w, r)
		})
	}
	client.HandleFunc("GET /tutti.apk", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		http.ServeFile(w, r, androidApp)
	})
	if site.public() {
		return noOtherSites(site.split(mux, client), site)
	}
	return noOtherSites(mux, site)
}

// noOtherSites refuses requests that a web page sends through a DNS name that it
// controls, and requests from other origins. Then it reads the session, but it
// lets a visitor without one pass.
func noOtherSites(next http.Handler, site Site) http.Handler {
	protection := http.NewCrossOriginProtection()
	if site.public() {
		_ = protection.AddTrustedOrigin(site.app.String()) // ParseSite made sure that it is an origin.
	}
	next = protection.Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !site.isOurs(r.Host) {
			http.Error(w, "open Tutti with localhost or with the numbers of the address", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, newVisitor(r, site.public()))))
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
