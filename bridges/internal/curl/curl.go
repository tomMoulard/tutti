// Package curl reads the login of a website: a request that a browser copied with
// "Copy as cURL", or the headers of a request.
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

// Read returns the headers of a copied request, or of a text with its headers.
// ok is false if the text is neither, or if the request goes to a different host.
func Read(text string, hosts ...string) (header http.Header, ok bool) {
	if words := split(withoutCarets(text)); len(words) > 1 && words[0] == "curl" {
		return fromCommand(words, hosts)
	}
	return fromHeaders(text)
}

func fromCommand(words, hosts []string) (header http.Header, ok bool) {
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

// Session returns the cookies of a login, and no others.
func Session[Name ~string](text string, needed, optional []Name, hosts ...string) (map[Name]string, error) {
	header, ok := Read(text, hosts...)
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
		return nil, errors.New("this login has no session: log in to the website again")
	}
	return out, nil
}

// fromHeaders reads "Cookie: a=b; c=d", and the other headers on their own
// lines. The cookies can also be there without a name.
func fromHeaders(text string) (header http.Header, ok bool) {
	header = http.Header{}
	for line := range strings.Lines(strings.TrimSpace(text)) {
		name, value, found := strings.Cut(line, ":")
		if !found || strings.Contains(name, "=") {
			name, value = "Cookie", line
		}
		header.Set(strings.TrimSpace(name), strings.TrimSpace(value))
	}
	first, _, ok := strings.Cut(header.Get("Cookie"), "=")
	return header, ok && !strings.ContainsAny(first, " \t")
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
