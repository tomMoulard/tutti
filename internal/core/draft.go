package core

import "strings"

// DraftMark starts the line of an answer that is a question to another person.
const DraftMark = "DRAFT:"

// SplitDraft takes the question to another person from the answer of a model. It
// is the last line, after DraftMark.
func SplitDraft(answer string) (text, draft string) {
	text = strings.TrimSpace(answer)
	i := strings.LastIndex(text, "\n") + 1
	line := strings.TrimSpace(strings.Trim(text[i:], "*"))
	question, ok := strings.CutPrefix(line, DraftMark)
	if question = strings.TrimSpace(strings.TrimLeft(question, "* ")); !ok || question == "" {
		return text, ""
	}
	if text = strings.TrimSpace(text[:i]); text == "" {
		text = "The file does not tell it."
	}
	return text, question
}
