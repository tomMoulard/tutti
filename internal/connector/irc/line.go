package irc

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// line is one line of the protocol.
type line struct {
	tags map[string]string
	// nick is the start of the prefix, and mask is all of it.
	nick, mask string
	command    string
	params     []string
}

var (
	unescape = strings.NewReplacer(`\:`, ";", `\s`, " ", `\\`, `\`, `\r`, "\r", `\n`, "\n")
	// format is a color or a style in a text.
	format = regexp.MustCompile("\x03(?:\\d{1,2}(?:,\\d{1,2})?)?|\x04(?:[0-9a-fA-F]{6})?|[\x00\x02\x0f\x11\x16\x1d\x1e\x1f]")
)

func parse(text string) line {
	text = strings.TrimRight(text, "\r\n")
	if !utf8.ValidString(text) { // An old client writes in Latin-1.
		runes := make([]rune, len(text))
		for i := range len(text) {
			runes[i] = rune(text[i])
		}
		text = string(runes)
	}
	out := line{tags: map[string]string{}}
	if rest, ok := strings.CutPrefix(text, "@"); ok {
		var tags string
		tags, text, _ = strings.Cut(rest, " ")
		for tag := range strings.SplitSeq(tags, ";") {
			key, value, _ := strings.Cut(tag, "=")
			out.tags[key] = unescape.Replace(value)
		}
	}
	text = strings.TrimLeft(text, " ")
	if rest, ok := strings.CutPrefix(text, ":"); ok {
		out.mask, text, _ = strings.Cut(rest, " ")
		out.nick, _, _ = strings.Cut(out.mask, "!")
	}
	text, last, long := strings.Cut(" "+text, " :")
	if fields := strings.Fields(text); len(fields) > 0 {
		out.command, out.params = strings.ToUpper(fields[0]), fields[1:]
	}
	if long {
		out.params = append(out.params, last)
	}
	return out
}

// arg returns a parameter, or nothing.
func (l line) arg(i int) string {
	if i < 0 {
		i += len(l.params)
	}
	if i < 0 || i >= len(l.params) {
		return ""
	}
	return l.params[i]
}

// at is the time of a message. An old server gives no time.
func (l line) at() time.Time {
	at, err := time.Parse(time.RFC3339Nano, l.tags["time"])
	if err != nil {
		return time.Now()
	}
	return at
}

// own starts the ID of a message that the server gives no ID.
const own = "tutti-"

// id is the ID of a message. Without an ID from the server, it comes from the
// content, so the same message of the history has the same ID.
func (l line) id() string {
	if id := l.tags["msgid"]; id != "" {
		return id
	}
	at := l.at()
	sum := sha256.Sum256([]byte(at.UTC().Format(time.RFC3339Nano) + "\n" + fold(l.nick) + "\n" + fold(l.arg(0)) + "\n" + l.arg(1)))
	return own + hex.EncodeToString(sum[:12])
}

// fold makes a name equal to its other forms. Some servers also see "[" and "{"
// as one letter. Tutti does not, so it never sends to a different person.
func fold(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, name)
}

const action = "\x01ACTION "

// readText returns the text of a message. ok is false for a request between two
// programs, which is not for the user.
func readText(s string) (text string, ok bool) {
	if rest, isAction := strings.CutPrefix(s, action); isAction {
		s = "/me " + strings.TrimSuffix(rest, "\x01")
	} else if strings.HasPrefix(s, "\x01") {
		return "", false
	}
	return format.ReplaceAllString(s, ""), true
}

// writeText splits a text in lines that the server accepts. limit is the number
// of bytes of a line.
func writeText(s string, limit int) []string {
	var out []string
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "", "\x01", "").Replace(s)
	for text := range strings.SplitSeq(s, "\n") {
		text = strings.TrimRight(text, " \t")
		rest, isAction := strings.CutPrefix(text, "/me ")
		if isAction {
			text = rest
		}
		for text != "" {
			part := text
			if len(part) > limit {
				end := limit
				for !utf8.RuneStart(part[end]) {
					end--
				}
				if space := strings.LastIndexByte(part[:end], ' '); space > limit/2 {
					end = space
				}
				part = part[:end]
			}
			text = strings.TrimLeft(text[len(part):], " ")
			if isAction {
				part = action + part + "\x01"
			}
			out = append(out, part)
		}
	}
	return out
}

// names tells if a text has a nickname as a word.
func names(text, nick string) bool {
	text, nick = fold(text), fold(nick)
	inWord := func(s string) bool {
		return s != "" && (s[0] >= 'a' && s[0] <= 'z' || s[0] >= '0' && s[0] <= '9' || strings.IndexByte("_-[]{}\\|^`", s[0]) >= 0)
	}
	for at := 0; nick != ""; {
		i := strings.Index(text[at:], nick)
		if i < 0 {
			return false
		}
		start, end := at+i, at+i+len(nick)
		if (start == 0 || !inWord(text[start-1:])) && !inWord(text[end:]) {
			return true
		}
		at = end
	}
	return false
}
