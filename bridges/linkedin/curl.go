package main

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"go.mau.fi/mautrix-linkedin/pkg/linkedingo"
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
	words := split(command)
	if len(words) < 2 || words[0] != "curl" {
		return session{}, errCopy
	}
	s := session{Browser: http.Header{}}
	header, address := http.Header{}, ""
	for i := 1; i < len(words); i++ {
		next := func() string {
			if i++; i < len(words) {
				return words[i]
			}
			return ""
		}
		switch w := words[i]; {
		case w == "-H" || w == "--header":
			if name, value, ok := strings.Cut(next(), ":"); ok {
				header.Set(name, strings.TrimSpace(value))
			}
		case w == "-b" || w == "--cookie":
			header.Set("Cookie", next())
		case address == "" && strings.HasPrefix(w, "https://"):
			address = w
		}
	}
	if u, err := url.Parse(address); err != nil || u.Hostname() != "www.linkedin.com" {
		return session{}, errCopy
	}
	jar, err := linkedingo.NewJarFromCookieHeader(header.Get("Cookie"))
	if err != nil || jar.GetCookie("li_at") == "" || jar.GetCookie(linkedingo.LinkedInCookieJSESSIONID) == "" {
		return session{}, errors.New("this request has no session: log in to LinkedIn, and copy a request with \"graphql\" in its name")
	}
	s.Cookies, s.Page, s.Track = jar, header.Get("X-Li-Page-Instance"), header.Get("X-Li-Track")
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

// split cuts a command into its words, as a shell does. A field of a form can
// remove the end of each line, so a backslash before a space also ends a word.
func split(command string) []string {
	var words []string
	var word strings.Builder
	var quote rune
	started, escaped, dollar := false, false, false
	for _, r := range command {
		switch {
		case escaped:
			escaped = false
			switch {
			case quote == 0 && strings.ContainsRune(" \t\r\n", r):
				continue
			case quote == '$' && r == 'n':
				r = '\n'
			case quote == '"' && !strings.ContainsRune("\"\\$`", r):
				word.WriteRune('\\')
			}
			word.WriteRune(r)
			started = true
		case r == '\\' && quote != '\'':
			escaped = true
		case quote == '\'' || quote == '$':
			if r == '\'' {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case quote == '"':
			if r == '"' {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '$':
			dollar = true
			continue
		case r == '\'':
			if quote, started = r, true; dollar {
				quote = '$'
			}
		case r == '"':
			quote, started = r, true
		case strings.ContainsRune(" \t\r\n", r):
			if started {
				words = append(words, word.String())
			}
			word.Reset()
			started = false
		default:
			word.WriteRune(r)
			started = true
		}
		dollar = false
	}
	if started {
		words = append(words, word.String())
	}
	return words
}
