package core

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ChatLine is what an LLM wrote about one chat, or for it.
type ChatLine struct {
	// Chat is the number of the chat in the prompt. The first one is 1.
	Chat int    `json:"chat"`
	Text string `json:"text"`
	// Waits tells that the chat waits for an answer of the owner.
	Waits bool `json:"waits"`
}

// ChatLines is what an LLM wrote about many chats, or for them.
type ChatLines struct {
	// Unread tells that it is only about the chats with unread messages.
	Unread bool       `json:"unread"`
	Chats  []ChatLine `json:"chats"`
}

// ReadChatLines reads the answer of an LLM. unread has the number of unread
// messages of each chat of the prompt. A second line for a chat, a line for an
// unknown chat, and one for a read chat when Unread is true are mistakes, so
// they go away.
func ReadChatLines(answer string, unread []int32) (ChatLines, error) {
	var all ChatLines
	if json.Unmarshal([]byte(answer), &all) != nil {
		return ChatLines{}, errors.New("the answer of the model is not a list of chats")
	}
	out := ChatLines{Unread: all.Unread}
	seen := map[int]bool{}
	for _, l := range all.Chats {
		l.Text = strings.TrimSpace(l.Text)
		if l.Text == "" || l.Chat < 1 || l.Chat > len(unread) || seen[l.Chat] || (all.Unread && unread[l.Chat-1] == 0) {
			continue
		}
		seen[l.Chat] = true
		out.Chats = append(out.Chats, l)
	}
	return out, nil
}

// PublicNames puts the name that a person uses on a network in place of the
// private one of the address book. Without a public name, the text has no name.
// The first word of a private name can also be a usual word, such as "My" or
// "Will", so it changes only where it is a name.
func PublicNames(text, private, public string) string {
	if private == public {
		return text
	}
	privateFirst, _, isLong := strings.Cut(private, " ")
	if isLong {
		text = replaceName(text, private, public, func(_, _ string) bool { return true })
	}
	publicFirst, _, _ := strings.Cut(public, " ")
	if slices.Contains(strings.Fields(public), privateFirst) {
		return text
	}
	first, _ := utf8.DecodeRuneInString(privateFirst)
	isClear := !isLong || unicode.IsUpper(first)
	return replaceName(text, privateFirst, publicFirst, func(before, after string) bool {
		return endsPhrase.MatchString(after) || (isClear && !startsSentence.MatchString(before))
	})
}

var (
	startsSentence = regexp.MustCompile(`(^|[.!?:\n])[^\pL\pN]*$`)
	endsPhrase     = regexp.MustCompile(`^\s*($|[^\pL\pN\s])`)
)

// replaceName replaces each complete name for which isName is true. isName gets
// the text before the name and after it.
func replaceName(text, name, by string, isName func(before, after string) bool) string {
	if name == "" {
		return text
	}
	var out strings.Builder
	end := 0
	for _, at := range regexp.MustCompile(regexp.QuoteMeta(name)).FindAllStringIndex(text, -1) {
		before, after := text[:at[0]], text[at[1]:]
		last, size := utf8.DecodeLastRuneInString(before)
		next, _ := utf8.DecodeRuneInString(after)
		if isLetter(last) || isLetter(next) || !isName(before, after) {
			continue
		}
		start := at[0]
		if by == "" { // The space before the name goes away too.
			start -= size
		}
		out.WriteString(text[end:max(end, start)] + by)
		end = at[1]
	}
	return out.String() + text[end:]
}

func isLetter(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }
