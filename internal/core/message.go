package core

import (
	"regexp"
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

// ReadQuote splits an answer that starts with its question as text, as QuoteBody
// writes it. Without a question, or without an answer, it returns the body.
func ReadQuote(body string) (question, answer string) {
	answer = body
	for {
		line, below, _ := strings.Cut(answer, "\n")
		quoted, isQuote := strings.CutPrefix(line+" ", "> ")
		if !isQuote {
			break
		}
		question, answer = question+"\n"+strings.TrimSpace(quoted), below
	}
	question, answer = strings.TrimSpace(question), strings.TrimSpace(answer)
	if question == "" || answer == "" {
		return "", body
	}
	return question, answer
}

// QuoteStart returns the start of a question that a quote cuts, or an empty text.
func QuoteStart(question string) string {
	if start, isCut := strings.CutSuffix(question, "..."); isCut {
		return strings.TrimSpace(start)
	}
	return ""
}

// QuoteOf is what QuoteBody adds to an answer.
func QuoteOf(question string) string { return QuoteBody(question, "") }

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

// plainReasons are the errors that many networks have in different words.
var plainReasons = []struct {
	raw   *regexp.Regexp
	plain string
}{
	{regexp.MustCompile(`(?i)mailbox (is )?full|over ?quota|(^|[ -])[45]\.2\.2 `), "the mailbox is full"},
	{regexp.MustCompile(`(?i)^no (signal|service)$`), "your phone has no signal"},
	{regexp.MustCompile(`(?i)no such user|user unknown`), "this address does not exist"},
}

// PlainReason tells a common error of a network in simple words, and each other
// error as it is.
func PlainReason(problem string) string {
	for _, r := range plainReasons {
		if r.raw.MatchString(problem) {
			return r.plain
		}
	}
	return problem
}
