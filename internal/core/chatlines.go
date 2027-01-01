package core

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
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
func PublicNames(text, private, public string) string {
	if private == public {
		return text
	}
	privateFirst, _, isLong := strings.Cut(private, " ")
	if isLong {
		text = replaceName(text, private, public)
	}
	publicFirst, _, _ := strings.Cut(public, " ")
	if slices.Contains(strings.Fields(public), privateFirst) {
		return text
	}
	return replaceName(text, privateFirst, publicFirst)
}

func replaceName(text, name, by string) string {
	if name == "" {
		return text
	}
	if by != "" {
		by = "${1}" + strings.ReplaceAll(by, "$", "$$")
	}
	return regexp.MustCompile(`(^|[^\pL\pN])`+regexp.QuoteMeta(name)+`([^\pL\pN]|$)`).ReplaceAllString(text, by+"${2}")
}
