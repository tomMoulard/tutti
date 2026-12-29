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
	Page    string      `json:",omitempty"` // X-LI-Page-Instance
	Track   string      `json:",omitempty"` // X-LI-Track
	Browser http.Header `json:",omitempty"`
}

var errCopy = errors.New("copy a request of LinkedIn with \"Copy as cURL\", and paste all of it")

// fromCurl reads a request that a browser copied as a command.
func fromCurl(command string) (session, error) {
	header, ok := curl.Read(command, "www.linkedin.com")
	if !ok {
		return session{}, errCopy
	}
	jar, err := linkedingo.NewJarFromCookieHeader(header.Get("Cookie"))
	if err != nil || jar.GetCookie("li_at") == "" || jar.GetCookie(linkedingo.LinkedInCookieJSESSIONID) == "" {
		return session{}, errors.New("this request has no session: log in to LinkedIn, and copy a request with \"graphql\" in its name")
	}
	s := session{Cookies: jar, Page: header.Get("X-Li-Page-Instance"), Track: header.Get("X-Li-Track"), Browser: http.Header{}}
	if s.Page == "" || s.Track == "" {
		return session{}, errors.New("this request is the wrong one: copy a request with \"graphql\" in its name")
	}
	for _, name := range []string{"User-Agent", "Sec-Ch-Ua", "Sec-Ch-Ua-Platform", "Sec-Ch-Ua-Mobile", "Sec-Ch-Prefers-Color-Scheme"} {
		if v := header.Get(name); v != "" {
			s.Browser.Set(name, v)
		}
	}
	return s, nil
}
