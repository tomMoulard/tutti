package hub_test

import (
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
	web := t.TempDir()
	for name, text := range map[string]string{"index.html": "<head></head>", "app.js": "run()"} {
		if err := os.WriteFile(filepath.Join(web, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := hub.Handler(StartReal(t).Server, web, "", Must(hub.ParseSite(appURL, apiURL))(t))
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
