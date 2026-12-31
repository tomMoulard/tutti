package main

import (
	"errors"
	"net/http"

	"go.mau.fi/mautrix-linkedin/pkg/linkedingo"

	"github.com/tomMoulard/tutti/bridges/internal/curl"
)

// session is the session of the browser. LinkedIn ends a session that
// continues with a part of its cookies, or as a different browser.
type session struct {
	Cookies *linkedingo.StringCookieJar
	// Page and Track are headers of the page: X-LI-Page-Instance and X-LI-Track.
	// The library has values for a login without them.
	Page    string      `json:",omitempty"`
	Track   string      `json:",omitempty"`
	Browser http.Header `json:",omitempty"`
}

var errCopy = errors.New("copy a request of LinkedIn with \"Copy as cURL\", and paste all of it")

// readSession reads a request to LinkedIn, or its headers.
func readSession(text string) (session, error) {
	header, ok := curl.Read(text, "www.linkedin.com")
	if !ok {
		return session{}, errCopy
	}
	jar, err := linkedingo.NewJarFromCookieHeader(header.Get("Cookie"))
	if err != nil || jar.GetCookie("li_at") == "" || jar.GetCookie(linkedingo.LinkedInCookieJSESSIONID) == "" {
		return session{}, errors.New("this login has no session of LinkedIn: log in to LinkedIn again")
	}
	s := session{Cookies: jar, Page: header.Get("X-Li-Page-Instance"), Track: header.Get("X-Li-Track"), Browser: http.Header{}}
	for _, name := range []string{"User-Agent", "Sec-Ch-Ua", "Sec-Ch-Ua-Platform", "Sec-Ch-Ua-Mobile", "Sec-Ch-Prefers-Color-Scheme"} {
		if v := header.Get(name); v != "" {
			s.Browser.Set(name, v)
		}
	}
	return s, nil
}
