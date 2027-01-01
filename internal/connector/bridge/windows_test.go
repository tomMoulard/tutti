package bridge

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	apps      = "../../../apps/"
	loginList = apps + "apple/logins.txt"
)

// question is one line for the test program of an app, and the answer.
type question struct{ words, want string }

func questions() []question {
	ask := func(want string, words ...string) question { return question{strings.Join(words, "\t"), want} }
	const x, google = "https://x.com/", "google.com,accounts.youtube.com,accounts.google.*"
	all := []question{
		// A hub cannot take the cookies of a different website.
		ask("false", "permits", "https://bank.example/", "https://bank.example/", "bank.example", "session"),
		ask("false", "permits", x+"login", "https://mail.google.com/", "x.com", "SID"),
		ask("false", "permits", x+"login", x, "x.com,bank.example", "ct0"),
		ask("false", "permits", x+"login", x, "x.com", "ct0,personalization_id"),
		ask("false", "permits", "https://bank.example/", x, "x.com", "ct0"),
		ask("false", "permits", "http://x.com/", x, "x.com", "ct0"),
		ask("true", "permits", x+"login", x, "x.com", "ct0"),

		ask("true", "isIn", "https://mobile.x.com?a=b", "x.com"),
		ask("true", "isIn", "https://x.com#a", "x.com"),
		ask("false", "isIn", "https://notx.com/", "x.com"),
		ask("false", "isIn", "https://x.com.example/", "x.com"),
		ask("false", "isIn", "https://x.com@bank.example/", "x.com"),
		ask("false", "isIn", "https://bank.example\\@x.com/", "x.com"),
		ask("false", "isIn", "https://x.com:8443/", "x.com"),
		ask("false", "isIn", "", "x.com"),
		ask("true", "isIn", "https://accounts.google.fr/accounts/SetSID", google),
		ask("true", "isIn", "https://accounts.google.co.uk/accounts/SetSID", google),
		ask("false", "isIn", "https://accounts.google.bank.example/", google),
		ask("false", "isIn", "https://www.youtube.com/", google),

		ask("true", "isUnfinished", "https://www.linkedin.com/checkpoint/a?b", "/login,/checkpoint/"),
		ask("false", "isUnfinished", "https://www.linkedin.com/feed/?from=/checkpoint/", "/login,/checkpoint/"),
		ask("true", "isUnfinished", "https://accounts.google.com/", "accounts."),
		ask("false", "isUnfinished", "https://chat.google.com/", "accounts."),
		ask("true", "isRefused", "https://accounts.google.com/v3/signin/rejected?a"),
		ask("false", "isRefused", "https://accounts.google.com/v3/signin/identifier?a=/signin/rejected"),
		ask("https://x.com/home", "place", "https://x.com/home?token=secret#a"),
	}
	for _, w := range windows {
		names := strings.Join(slices.Concat(w.Needed, w.Optional), ",")
		all = append(all, ask("true", "permits", w.Start, w.Site, strings.Join(w.Domains, ","), names))
	}
	return all
}

func TestEachWindowHasAForm(t *testing.T) {
	t.Parallel()
	programs := t.TempDir()
	for network := range windows {
		if err := os.WriteFile(filepath.Join(programs, network), nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	known := Known(programs, t.TempDir())
	if len(known) != len(windows) {
		t.Errorf("%d networks have a window, not %d", len(known), len(windows))
	}
	for _, d := range known {
		form := d.Form()
		isRequest := func(f connector.Field) bool { return f.Key == connector.RequestKey }
		if form.Copy == "" || !slices.ContainsFunc(form.Fields, isRequest) {
			t.Errorf("%s: the window does not fill %+v", d.Network(), form)
		}
	}
}

func testLogins(t *testing.T, app *exec.Cmd, all []question) {
	t.Helper()
	var in strings.Builder
	for _, q := range all {
		in.WriteString(q.words + "\n")
	}
	app.Stdin = strings.NewReader(in.String())
	out, err := app.CombinedOutput()
	answers := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if err != nil || len(answers) != len(all) {
		t.Fatalf("%v\n%s", err, out)
	}
	for i, q := range all {
		if answers[i] != q.want {
			t.Errorf("%q = %s, not %s", q.words, answers[i], q.want)
		}
	}
}

func compile(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), name, args...).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
}

func TestTheAndroidAppLimitsTheLogins(t *testing.T) {
	t.Parallel()
	classes := t.TempDir()
	compile(t, "javac", "-d", classes, apps+"android/src/app/tutti/Logins.java", apps+"android/src/app/tutti/Problem.java", apps+"android/test/LoginsTest.java")
	app := exec.CommandContext(t.Context(), "java", "-cp", classes, "app.tutti.LoginsTest", loginList)
	testLogins(t, app, append(questions(),
		question{"cookies\tct0=a=b; lang=en; auth_token=; twid=u%3D1\tauth_token,ct0,twid", "a=b,u%3D1"},
		question{"cookies\t\tct0", ""},
		// Android tells the error of a page before its start.
		question{"problem\thttps://x.com/login?a\thttps://x.com/login?a", "refused"},
		question{"problem\thttps://x.com/login\thttps://x.com/home", "log in"},
	))
}

func TestTheAppleAppsLimitTheLogins(t *testing.T) {
	t.Parallel()
	needsMac(t)
	app := filepath.Join(t.TempDir(), "logins")
	compile(t, "swiftc", "-o", app, apps+"ios/test/logins/main.swift", apps+"apple/Logins.swift")
	testLogins(t, exec.CommandContext(t.Context(), app, loginList), questions()) //nolint:gosec // The test compiled it.
}

func needsMac(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("this needs a Mac")
	}
}

// loginSite is a website with a password, a question after it, and a link that
// leaves the website. Its pages do what the user does.
func loginSite(t *testing.T) *httptest.Server {
	t.Helper()
	page := func(script string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<form method="post" action="/check"><input name="password" value="secret"></form><script>`+script+`</script>`)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", page(`setTimeout(() => { location = "https://bank.example/" }, 700); setTimeout(() => document.forms[0].submit(), 2000)`))
	mux.HandleFunc("POST /check", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("password") == "secret" {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "a=1", Path: "/", HttpOnly: true, Secure: true})
			http.SetCookie(w, &http.Cookie{Name: "other", Value: "2", Path: "/", Secure: true})
		}
		http.Redirect(w, r, "/checkpoint/", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /checkpoint/", page(`setTimeout(() => { location = "/feed" }, 1200)`))
	mux.HandleFunc("GET /feed", page(""))
	s := httptest.NewTLSServer(mux)
	t.Cleanup(s.Close)
	return s
}

// The window of the Mac app logs in to a simulated website.
func TestTheLoginWindow(t *testing.T) {
	t.Parallel()
	needsMac(t)
	contents := filepath.Join(t.TempDir(), "Login.app", "Contents")
	program := filepath.Join(contents, "MacOS", "Login")
	resources := filepath.Join(contents, "Resources")
	for _, dir := range []string{filepath.Dir(program), resources} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	compile(t, "swiftc", "-o", program, apps+"ios/test/window/main.swift", apps+"apple/Logins.swift", apps+"apple/LoginPage.swift")
	site := loginSite(t).URL
	host := strings.TrimPrefix(site, "https://")
	if err := os.WriteFile(filepath.Join(resources, "logins.txt"), []byte(site+"/ "+host+" session,more"), 0o600); err != nil {
		t.Fatal(err)
	}
	open := func(start string) string {
		t.Helper()
		wish, err := json.Marshal(map[string]any{
			"name": "Example", "start": cmp.Or(start, site+"/login"), "site": site + "/", "domains": []string{host},
			"needed": []string{"session"}, "optional": []string{"more"}, "unfinished": []string{"/login", "/checkpoint/"},
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithTimeout(t.Context(), time.Minute)
		defer stop()
		out, err := exec.CommandContext(ctx, program, string(wish)).CombinedOutput() //nolint:gosec // The test compiled it.
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return string(out)
	}
	said := open("")
	for _, want := range []string{
		site + "/login Log in on this page. Tutti waits for session.\n",
		"bank.example is not a part of this login",
		site + "/checkpoint/ You are logged in. Finish what this page asks.\n",
		`{"cookies":{"session":"a=1"}}`,
		"The page is gone.",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("no %q in:\n%s", want, said)
		}
	}
	if said := open("https://bank.example/"); !strings.Contains(said, "does not permit the login") {
		t.Errorf("a different website opens:\n%s", said)
	}
}
