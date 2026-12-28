package hub

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuard(t *testing.T) {
	t.Parallel()
	const key = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	const phone, mac = "192.168.1.20:5000", "127.0.0.1:5000"
	page := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("the chats")) })
	for name, c := range map[string]struct {
		key, from, host, path, cookie, origin string
		method                                string
		want                                  int
	}{
		"this computer":                    {key: key, from: mac, host: "localhost:7801", want: 200},
		"this computer without a key":      {from: mac, host: "127.0.0.1:7801", want: 200},
		"a DNS name for this computer":     {from: mac, host: "evil.example", want: 403},
		"the same, with a key":             {key: key, from: mac, host: "evil.example", want: 401},
		"a phone, when there is no key":    {from: phone, host: "192.168.1.8:7801", want: 403},
		"a phone that writes a local name": {key: key, from: phone, host: "localhost:7801", want: 401},
		"the same, when there is no key":   {from: phone, host: "localhost:7801", want: 403},
		"a phone without the key":          {key: key, from: phone, host: "192.168.1.8:7801", want: 401},
		"a phone with a wrong key":         {key: key, from: phone, host: "192.168.1.8:7801", path: "/?key=ABC", want: 401},
		"a phone with a wrong cookie":      {key: key, from: phone, host: "192.168.1.8:7801", cookie: "ABC", want: 401},
		"an API call with the key only":    {key: key, from: phone, host: "192.168.1.8:7801", method: "POST", path: "/x?key=" + key, want: 401},
		"a phone with the key":             {key: key, from: phone, host: "192.168.1.8:7801", path: "/?key=" + strings.ToLower(key), want: 303},
		"a phone with the cookie":          {key: key, from: phone, host: "192.168.1.8:7801", cookie: key, want: 200},
		"a different page in the phone":    {key: key, from: phone, host: "192.168.1.8:7801", cookie: key, method: "POST", origin: "http://evil.example", want: 403},
	} {
		if c.method == "" {
			c.method = http.MethodGet
		}
		if c.path == "" {
			c.path = "/"
		}
		r := httptest.NewRequest(c.method, c.path, nil)
		r.RemoteAddr, r.Host = c.from, c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.cookie != "" {
			r.AddCookie(&http.Cookie{Name: accessCookie, Value: c.cookie})
		}
		w := httptest.NewRecorder()
		guarded(page, c.key).ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s = %d, want %d", name, w.Code, c.want)
		}
		if w.Code != 200 && strings.Contains(w.Body.String(), "the chats") {
			t.Errorf("%s shows the chats", name)
		}
		set := w.Result().Cookies()
		if (len(set) == 1) != (c.want == 303) || (len(set) == 1 && (set[0].Value != key || !set[0].HttpOnly)) {
			t.Errorf("%s: cookies = %v", name, set)
		}
	}
}

func TestAccessKey(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "access.key")
	key, err := LoadAccessKey(path)
	if err != nil || len(key) < 26 {
		t.Fatalf("a new key = %q, %v", key, err)
	}
	if again, err := LoadAccessKey(path); err != nil || again != key {
		t.Errorf("after a restart = %q, %v", again, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file = %v, %v", info, err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAccessKey(path); err == nil {
		t.Error("an empty key works")
	}
	if _, err := LoadAccessKey(t.TempDir()); err == nil {
		t.Error("a folder works")
	}
}
