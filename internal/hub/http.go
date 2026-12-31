package hub

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/connector/phonesms"
)

const (
	// A visitor sends a name and a password. A user also sends pictures and an
	// address book. A file has its own limit, see uploadFile.
	maxVisitor = 64 << 10
	maxRequest = 32 << 20
	// The time for the complete body of a request. A large file needs some
	// minutes on a slow connection.
	visitorTime = 20 * time.Second
	requestTime = 10 * time.Minute
)

// within limits the time that a client uses to send the body of a request. A
// limit of the server for each request would also end the open streams.
func within(limit time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := &timedBody{ReadCloser: r.Body, control: http.NewResponseController(w), end: time.Now().Add(limit)}
		r = r.WithContext(r.Context()) // The server keeps its own body.
		r.Body = body
		next.ServeHTTP(w, r)
		if !body.complete { // The server reads the rest, and drops it.
			_ = body.control.SetReadDeadline(time.Now().Add(5 * time.Second))
		}
	})
}

type timedBody struct {
	io.ReadCloser

	control  *http.ResponseController
	end      time.Time
	complete bool
}

// Read has the limit, and nothing after it: the server also reads to find out
// that the client left, for as long as an answer continues.
func (b *timedBody) Read(p []byte) (int, error) {
	_ = b.control.SetReadDeadline(b.end)
	n, err := b.ReadCloser.Read(p)
	b.complete = errors.Is(err, io.EOF)
	_ = b.control.SetReadDeadline(time.Time{})
	return n, err
}

// Handler serves the API, the web client, and the services that a simulated hub
// calls. An empty webDir serves no web client. androidApp is the file that a
// phone can install, or its https address. The files of the client are public, so that a visitor can
// log in. They hold no data of a user. On the internet, site has one address for
// the files of the client and one for the rest.
func Handler(s *Server, webDir, androidApp string, site Site) http.Handler {
	mux := http.NewServeMux()
	client := mux
	if site.public() {
		client = http.NewServeMux()
		s.servesLive(client)
		client.HandleFunc("GET "+filePath+"{secret}", s.showShared)
	}
	path, users := tuttiv1connect.NewUserServiceHandler(accounts{s}, connect.WithReadMaxBytes(maxVisitor))
	mux.Handle(path, within(visitorTime, users))
	for _, path := range []string{
		"/" + tuttiv1connect.TuttiServiceName + "/", "/" + tuttiv1connect.FakeServiceName + "/", "GET /files/{id}", "POST /files/{id}/open", "POST /files", "GET /device/{name}", "GET /fonts/{cut}/{name}", "GET /export", "GET " + tilePath, "GET " + gifPath,
	} {
		mux.Handle(path, within(requestTime, http.HandlerFunc(s.forUser)))
	}
	mux.Handle(agentPath, within(visitorTime, http.HandlerFunc(s.forAgent)))
	mux.Handle("GET "+GooglePath, sentBack(GooglePath))
	mux.Handle("POST "+GooglePath, within(visitorTime, http.HandlerFunc(s.tripBack)))
	mux.Handle("POST "+ApplePath, within(visitorTime, sentBack(appleBack)))
	mux.Handle("POST "+appleBack, within(visitorTime, http.HandlerFunc(s.tripBack)))
	if s.simulated {
		mux.HandleFunc("GET /fake/page", fakePage)
		mux.HandleFunc("GET /fake/page.png", fakePagePicture)
		mux.HandleFunc("GET /fake/calendar.ics", fakeCalendar)
		mux.HandleFunc("POST /fake/llm/v1/chat/completions", FakeLLM)
		mux.HandleFunc("GET /fake/llm/v1/models", fakeModels)
		mux.HandleFunc("POST /fake/translate", FakeTranslation)
	}
	if webDir != "" {
		files := os.DirFS(filepath.Clean(webDir))
		pages := &smallFiles{files: files, next: http.FileServerFS(files)}
		if site.public() {
			client.HandleFunc("GET /{$}", site.page(webDir))
		}
		fresh := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The browser asks each time, so it never keeps an old version.
			w.Header().Set("Cache-Control", "no-cache")
			pages.ServeHTTP(w, r)
		})
		client.Handle("/", fresh)
		if s.simulated { // The start page shows the parts of the client there, see App.tsx.
			client.Handle("GET /kit", http.StripPrefix("/kit", fresh))
		}
	}
	// The Android app knows only the address of the page.
	client.HandleFunc("GET "+directPath, s.serveDirect)
	client.Handle("GET "+phonesms.Path, s.cfg.PhoneSMS)
	client.Handle("POST "+phonesms.Path, within(requestTime, s.cfg.PhoneSMS))
	client.HandleFunc("GET /tutti.apk", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(androidApp, "https://") {
			http.Redirect(w, r, androidApp, http.StatusFound)
			return
		}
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
	// Apple sends its form from its own site. This page only repeats it.
	protection.AddInsecureBypassPattern("POST " + ApplePath)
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
