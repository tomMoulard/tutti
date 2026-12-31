// Package curl reads a request that a browser copied with "Copy as cURL".
package curl

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Read returns the headers of a copied request. ok is false if
// the text is not a command, or if the request goes to a different host.
func Read(command string, hosts ...string) (header http.Header, ok bool) {
	words := split(withoutCarets(command))
	if len(words) < 2 || words[0] != "curl" {
		return nil, false
	}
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
	u, err := url.Parse(address)
	return header, err == nil && slices.Contains(hosts, u.Hostname())
}

// Cookies returns the cookies of a copied request, by name.
func Cookies(header http.Header) map[string]string {
	out := map[string]string{}
	for _, c := range (&http.Request{Header: header}).Cookies() {
		out[c.Name] = c.Value
	}
	return out
}

// Session returns the cookies of a login, and no others. It reads a copied
// request to one of the hosts, or the text of its Cookie header.
func Session[Name ~string](text string, needed, optional []Name, hosts ...string) (map[Name]string, error) {
	header, ok := Read(text, hosts...)
	if !ok {
		header, ok = cookieHeader(text)
	}
	if !ok {
		return nil, fmt.Errorf("copy a request to %s with \"Copy as cURL\", and paste all of it", hosts[0])
	}
	all, out := Cookies(header), map[Name]string{}
	for _, name := range slices.Concat(needed, optional) {
		if value := all[string(name)]; value != "" {
			out[name] = value
		}
	}
	if slices.ContainsFunc(needed, func(name Name) bool { return out[name] == "" }) {
		return nil, errors.New("this request has no session: log in to the website, load the page again, and copy the request again")
	}
	return out, nil
}

// cookieHeader reads "Cookie: a=b; c=d", with or without its name.
func cookieHeader(text string) (header http.Header, ok bool) {
	if name, value, found := strings.Cut(text, ":"); found && strings.EqualFold(strings.TrimSpace(name), "cookie") {
		text = value
	}
	first, _, ok := strings.Cut(strings.TrimSpace(text), "=")
	return http.Header{"Cookie": {text}}, ok && !strings.ContainsAny(first, " \t\r\n")
}

var caret = regexp.MustCompile(`(?s)\^(.)`)

// withoutCarets removes the ^ before each special character of "Copy as cURL
// (cmd)", the format for the command prompt of Windows.
func withoutCarets(command string) string {
	if !strings.HasPrefix(strings.TrimSpace(command), `curl ^"`) {
		return command
	}
	return caret.ReplaceAllString(command, "$1")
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
