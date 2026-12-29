package hub

import (
	"errors"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Site holds the two addresses of a hub on the internet, behind a proxy with
// HTTPS: one for the page, and one for the API. A zero Site is a hub at home,
// where one address without HTTPS serves both.
type Site struct{ app, api *url.URL }

// ParseSite reads the two addresses. Give both, or two empty texts.
func ParseSite(app, api string) (Site, error) {
	if app == "" && api == "" {
		return Site{}, nil
	}
	a, errApp := url.Parse(app)
	b, errAPI := url.Parse(api)
	if errApp != nil || errAPI != nil || !isOrigin(a) || !isOrigin(b) || a.Host == b.Host {
		return Site{}, errors.New("the app and the API need two different addresses such as https://app.example.com")
	}
	return Site{a, b}, nil
}

// isOrigin tells if an address has only a scheme and a host. The session needs
// HTTPS, but a browser also trusts the names of its own computer.
func isOrigin(u *url.URL) bool {
	safe := u.Scheme == "https" || u.Scheme == "http" && strings.HasSuffix(u.Hostname(), ".localhost")
	return safe && u.Host != "" && u.String() == u.Scheme+"://"+u.Host
}

func (s Site) public() bool { return s.app != nil }

// isOurs tells if a request uses an address of this hub. A web page with a DNS
// name of a stranger does not.
func (s Site) isOurs(host string) bool {
	return isAddress(host) || s.public() && (host == s.app.Host || host == s.api.Host)
}

// split gives the address of the page to pages, and each other address to api.
// Only the page can read the answers of the API.
func (s Site) split(api, pages http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == s.app.Host {
			pages.ServeHTTP(w, r)
			return
		}
		header := w.Header()
		header.Add("Vary", "Origin")
		if r.Header.Get("Origin") == s.app.String() {
			header.Set("Access-Control-Allow-Origin", s.app.String())
			header.Set("Access-Control-Allow-Credentials", "true")
			header.Set("Access-Control-Allow-Methods", "GET, POST")
			header.Set("Access-Control-Allow-Headers", "Content-Type, Connect-Protocol-Version, Connect-Timeout-Ms, "+UnlockHeader)
			header.Set("Access-Control-Max-Age", "7200")
		}
		// The question of a browser before a request has no session. It ends here.
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		api.ServeHTTP(w, r)
	})
}

// page serves the start page, with the address of the API for its scripts.
func (s Site) page(webDir string) http.HandlerFunc {
	meta := `<meta name="tutti-api" content="` + html.EscapeString(s.api.String()) + `" /></head>`
	return func(w http.ResponseWriter, _ *http.Request) {
		text, err := os.ReadFile(filepath.Join(filepath.Clean(webDir), "index.html"))
		if err != nil {
			http.Error(w, "the hub has no page", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(strings.Replace(string(text), "</head>", meta, 1)))
	}
}
