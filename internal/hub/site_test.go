package hub_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const (
	appURL = "https://app.example.com"
	apiURL = "https://api.example.com"
)

func TestParseSite(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		app, api string
		ok       bool
	}{
		{"", "", true},
		{appURL, apiURL, true},
		{"http://app.tutti.localhost:7800", "http://api.tutti.localhost:7800", true},
		{appURL, "", false},
		{appURL, appURL, false},
		{appURL, "http://api.example.com", false},
		{appURL, apiURL + "/", false},
		{appURL, "https://me@api.example.com", false},
		{"https://", apiURL, false},
		{":", apiURL, false},
	} {
		if _, err := hub.ParseSite(c.app, c.api); (err == nil) != c.ok {
			t.Errorf("ParseSite(%q, %q) = %v", c.app, c.api, err)
		}
	}
}

// answer is a complete answer of the hub.
type answer struct {
	status  int
	body    string
	header  http.Header
	cookies []*http.Cookie
}

// publicHub returns a function that sends a request to a hub on the internet,
// as the proxy does. The headers are pairs of a name and a value.
func publicHub(t *testing.T) func(method, url, body string, headers ...string) answer {
	t.Helper()
	return onTheInternet(t, StartReal(t).Server)
}

func onTheInternet(t *testing.T, s *hub.Server) func(method, url, body string, headers ...string) answer {
	t.Helper()
	web := t.TempDir()
	for name, text := range map[string]string{"index.html": "<head></head>", "app.js": "run()"} {
		if err := os.WriteFile(filepath.Join(web, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := hub.Handler(s, web, "", Must(hub.ParseSite(appURL, apiURL))(t))
	return func(method, url, body string, headers ...string) answer {
		r := httptest.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		res := w.Result()
		defer res.Body.Close() //nolint:errcheck // It is in memory.
		return answer{res.StatusCode, w.Body.String(), res.Header, res.Cookies()}
	}
}

func TestSiteHasTwoAddresses(t *testing.T) {
	t.Parallel()
	send := publicHub(t)
	const session = "/tutti.v1.UserService/GetSession"
	for _, c := range []struct {
		method, url string
		status      int
		body        string
	}{
		{"GET", appURL + "/", 200, `<meta name="tutti-api" content="` + apiURL + `" /></head>`},
		{"GET", appURL + "/app.js", 200, "run()"},
		{"POST", appURL + session, 404, ""},
		{"GET", appURL + "/phone", 410, ""},
		{"GET", apiURL + "/", 404, ""},
		{"GET", apiURL + "/app.js", 404, ""},
		{"GET", apiURL + "/export", 401, ""},
		{"POST", apiURL + session, 200, "needsSetUp"},
		{"POST", "http://127.0.0.1:7800" + session, 200, "needsSetUp"},
		{"POST", "https://evil.example" + session, 403, ""},
	} {
		res := send(c.method, c.url, "{}", "Content-Type", "application/json")
		if res.status != c.status || !strings.Contains(res.body, c.body) {
			t.Errorf("%s %s = %d %s", c.method, c.url, res.status, res.body)
		}
	}
}

func TestOnlyThePageReadsTheAPI(t *testing.T) {
	t.Parallel()
	send := publicHub(t)
	const url = apiURL + "/tutti.v1.UserService/GetSession"
	for origin, want := range map[string]struct {
		allowed string
		status  int
	}{
		appURL:                     {appURL, 200},
		"https://evil.example":     {"", 403},
		"https://blog.example.com": {"", 403},
		"null":                     {"", 403},
	} {
		question := send("OPTIONS", url, "", "Origin", origin, "Access-Control-Request-Method", "POST")
		reply := send("POST", url, "{}", "Origin", origin, "Content-Type", "application/json", "Sec-Fetch-Site", "same-site")
		if question.status != 204 || reply.status != want.status {
			t.Errorf("%s: %d, %d", origin, question.status, reply.status)
		}
		for _, res := range []answer{question, reply} {
			if got := res.header.Get("Access-Control-Allow-Origin"); got != want.allowed {
				t.Errorf("%s may read: %q", origin, got)
			}
		}
	}
}

func TestSessionOnTheInternet(t *testing.T) {
	t.Parallel()
	send := publicHub(t)
	const users = apiURL + "/tutti.v1.UserService/"
	res := send("POST", users+"SetUp", `{"name":"Tom","password":"`+password+`"}`, "Content-Type", "application/json")
	if len(res.cookies) != 1 {
		t.Fatalf("cookies = %v, %d", res.cookies, res.status)
	}
	c := res.cookies[0]
	if c.Name != "__Host-tutti" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Domain != "" || c.Path != "/" {
		t.Errorf("cookie = %s", c)
	}
	res = send("POST", users+"GetSession", "{}", "Content-Type", "application/json", "Cookie", c.Name+"="+c.Value)
	if !strings.Contains(res.body, "Tom") {
		t.Errorf("session = %s", res.body)
	}

	// All connections come from the proxy. A device that tries passwords must not
	// lock the others, and it cannot choose its own address.
	logIn := func(password, forwarded string) int {
		return send("POST", users+"LogIn", `{"name":"Tom","password":"`+password+`"}`,
			"Content-Type", "application/json", "X-Forwarded-For", forwarded).status
	}
	for range 5 {
		logIn("a wrong password", "203.0.113.1")
	}
	if got := logIn(password, "198.51.100.7, 203.0.113.1"); got != http.StatusTooManyRequests {
		t.Errorf("the device that tried passwords = %d", got)
	}
	if got := logIn(password, "203.0.113.1, 198.51.100.7"); got != http.StatusOK {
		t.Errorf("a different device = %d", got)
	}
}

// A browser that accepts it gets the files of the page in a smaller form, with
// the same content. The other browsers and the other files stay as they are.
func TestPagesAreSmallForABrowserThatAcceptsIt(t *testing.T) {
	t.Parallel()
	web := t.TempDir()
	script := strings.Repeat("show(the, chats);\n", 2000)
	for name, text := range map[string]string{"index.html": "<head></head>", "app.js": script, "icon.png": script} {
		if err := os.WriteFile(filepath.Join(web, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := hub.Handler(StartReal(t).Server, web, "", hub.Site{})
	// page is an answer with its content read, and the bytes as the hub sent them.
	type page struct {
		status int
		header http.Header
		body   string
		sent   int
	}
	get := func(path string, headers ...string) page {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:7800"+path, nil)
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		raw := w.Body.Bytes()
		out := page{w.Code, w.Header(), string(raw), len(raw)}
		if w.Header().Get("Content-Encoding") == "gzip" {
			out.body = string(Must(io.ReadAll(Must(gzip.NewReader(bytes.NewReader(raw)))(t)))(t))
		}
		return out
	}

	plain := get("/app.js")
	small := get("/app.js", "Accept-Encoding", "gzip, deflate, br")
	if plain.header.Get("Content-Encoding") != "" || small.header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("encodings: %q and %q", plain.header.Get("Content-Encoding"), small.header.Get("Content-Encoding"))
	}
	if got := small.header.Get("Content-Type"); !strings.Contains(got, "javascript") {
		t.Errorf("type = %q", got)
	}
	for name, res := range map[string]page{"plain": plain, "small": small} {
		if res.header.Get("Vary") != "Accept-Encoding" || res.header.Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: headers = %v", name, res.header)
		}
	}
	if plain.body != script || small.body != script {
		t.Error("the two forms do not have the same content")
	}
	if small.sent == 0 || small.sent*10 > len(script) {
		t.Errorf("the small form has %d of %d bytes", small.sent, len(script))
	}
	// The browser asks each time, and the file did not change.
	changed := small.header.Get("Last-Modified")
	if res := get("/app.js", "Accept-Encoding", "gzip", "If-Modified-Since", changed); res.status != http.StatusNotModified {
		t.Errorf("status = %d", res.status)
	}
	// A second request uses the form that the hub has, and a new build replaces it.
	if res := get("/app.js", "Accept-Encoding", "gzip"); res.body != script {
		t.Error("the second answer is different")
	}
	if err := os.WriteFile(filepath.Join(web, "app.js"), []byte("run(); // A new build."), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := get("/app.js", "Accept-Encoding", "gzip"); res.body != "run(); // A new build." {
		t.Error("the hub gave the old build")
	}

	for name, c := range map[string]struct {
		path    string
		headers []string
		status  int
		small   bool
		body    string
	}{
		"the first page":   {"/", []string{"Accept-Encoding", "gzip"}, 200, true, "<head></head>"},
		"its own name":     {"/index.html", []string{"Accept-Encoding", "gzip"}, 301, false, ""},
		"a picture":        {"/icon.png", []string{"Accept-Encoding", "gzip"}, 200, false, script},
		"a part of a file": {"/app.js", []string{"Accept-Encoding", "gzip", "Range", "bytes=0-4"}, 206, false, "run()"},
		"gzip is refused":  {"/app.js", []string{"Accept-Encoding", "br, gzip;q=0"}, 200, false, "run(); // A new build."},
		"no such file":     {"/none.js", []string{"Accept-Encoding", "gzip"}, 404, false, ""},
		"a folder":         {"/folder.js/", []string{"Accept-Encoding", "gzip"}, 404, false, ""},
	} {
		res := get(c.path, c.headers...)
		isSmall := res.header.Get("Content-Encoding") == "gzip"
		if res.status != c.status || isSmall != c.small || (c.body != "" && res.body != c.body) {
			t.Errorf("%s: %d, small %v, %q", name, res.status, isSmall, res.body)
		}
	}
}

// The gallery of the parts is for the developers. A hub with real accounts does
// not have its address.
func TestOnlyASimulatedHubHasTheGallery(t *testing.T) {
	t.Parallel()
	web := t.TempDir()
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("the page"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		server *hub.Server
		status int
	}{
		"simulated": {Start(t).Server, http.StatusOK},
		"real":      {StartReal(t).Server, http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:7800/kit", nil)
		hub.Handler(c.server, web, "", hub.Site{}).ServeHTTP(w, r)
		if w.Code != c.status || strings.Contains(w.Body.String(), "the page") != (c.status == http.StatusOK) {
			t.Errorf("%s hub: %d %q", name, w.Code, w.Body)
		}
	}
}

func TestAPhoneGetsTheAndroidApp(t *testing.T) {
	file := filepath.Join(t.TempDir(), "Tutti.apk")
	if err := os.WriteFile(file, []byte("an app"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := StartReal(t).Server
	get := func(app string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost/tutti.apk", nil)
		w := httptest.NewRecorder()
		hub.Handler(s, "", app, hub.Site{}).ServeHTTP(w, r)
		return w
	}
	if w := get(file); w.Code != http.StatusOK || w.Body.String() != "an app" {
		t.Errorf("a file: %d %q", w.Code, w.Body)
	}
	const published = "https://github.com/tomMoulard/tutti/releases/download/v0.1.333/Tutti.apk"
	if w := get(published); w.Code != http.StatusFound || w.Header().Get("Location") != published {
		t.Errorf("an address: %d %q", w.Code, w.Header().Get("Location"))
	}
}
