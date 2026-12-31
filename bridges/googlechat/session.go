package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/tomMoulard/tutti/bridges/internal/curl"
)

// session is what Tutti takes from the browser.
type session struct {
	Cookies map[string]string
	Browser string // The User-Agent.
	// Key is the key of the page of Google Chat for its API. It is the same for
	// each account.
	Key string
}

func (s session) clone() session {
	s.Cookies = maps.Clone(s.Cookies)
	return s
}

func (s session) header() string {
	var all []string
	for _, k := range slices.Sorted(maps.Keys(s.Cookies)) {
		all = append(all, k+"="+s.Cookies[k])
	}
	return strings.Join(all, "; ")
}

// fromForm reads the request that a browser copied as a command.
func fromForm(fields map[string]string) (session, error) {
	h, ok := curl.Read(fields["request"], host)
	if !ok {
		return session{}, errors.New("copy a request to chat.google.com with \"Copy as cURL\", and paste all of it")
	}
	// The browser sends COMPASS for a part of the page before the general one, and
	// Cookies keeps the last one.
	s := session{Cookies: curl.Cookies(h), Browser: h.Get("User-Agent"), Key: strings.TrimSpace(fields["key"])}
	for _, name := range []string{"SID", "HSID", "SSID", "OSID", "COMPASS"} {
		if s.Cookies[name] == "" {
			return session{}, fmt.Errorf("this request has no cookie %s: log in to Google Chat, load the page again, and copy its first request to chat.google.com", name)
		}
	}
	if s.Key == "" {
		return session{}, errors.New("the key of the page is missing")
	}
	return s, nil
}
