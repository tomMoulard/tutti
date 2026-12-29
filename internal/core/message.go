package core

import (
	"strings"
	"time"
)

// ForwardBody is the text that a network receives for a forwarded message. An
// empty author means that the user does not want to name the author.
func ForwardBody(author, body string) string {
	if author == "" {
		return body
	}
	return strings.TrimSpace("Forwarded from " + author + ":\n" + body)
}

// Sign adds the signature of the user below a text.
func Sign(body, signature string) string {
	if signature = strings.TrimSpace(signature); signature == "" {
		return body
	}
	return body + "\n\n" + signature
}

// QuoteBody adds the question to an answer, for a network that does not link
// the two.
func QuoteBody(question, body string) string {
	const limit = 100
	line, more, _ := strings.Cut(strings.TrimSpace(question), "\n")
	r := []rune(line)
	if len(r) > limit {
		line, more = string(r[:limit]), "more"
	}
	if line == "" {
		return body
	}
	if more != "" {
		line += "..."
	}
	return "> " + line + "\n" + body
}

// FilesNote replaces the files on a network that cannot carry them.
func FilesNote(body string, names []string) string {
	for _, n := range names {
		body += "\n[File: " + n + "]"
	}
	return strings.TrimSpace(body)
}

// InTime tells if a message can still change on each network that has it.
// limits holds the time that each one gives, and zero means never.
func InTime(sentAt, now time.Time, limits []time.Duration) bool {
	for _, limit := range limits {
		if now.Sub(sentAt) >= limit {
			return false
		}
	}
	return len(limits) > 0
}
