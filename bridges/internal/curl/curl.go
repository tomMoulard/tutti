// Package curl reads a request that a browser copied with "Copy as cURL".
package curl

import (
	"net/http"
	"net/url"
	"strings"
)

// Read returns the headers of a copied request. ok is false if
// the text is not a command, or if the request goes to a different host.
func Read(command, host string) (header http.Header, ok bool) {
	words := split(command)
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
	return header, err == nil && u.Hostname() == host
}

// Cookies returns the cookies of a copied request, by name.
func Cookies(header http.Header) map[string]string {
	out := map[string]string{}
	for _, c := range (&http.Request{Header: header}).Cookies() {
		out[c.Name] = c.Value
	}
	return out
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
