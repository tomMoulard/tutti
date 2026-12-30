package meta

import (
	"strings"
	"unicode"

	"github.com/tomMoulard/tutti/internal/core"
)

// Places returns each place of a word that is complete in a text. The
// encrypted messages of Meta have the ID of a person in place of a name.
func Places(text, word string) []core.Part {
	var out []core.Part
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return out
		}
		start, end := from+i, from+i+len(word)
		if !strings.ContainsFunc(text[end:min(end+1, len(text))], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			out = append(out, core.Part{Start: core.TextLength(text[:start]), Length: core.TextLength(word)})
		}
		from = end
	}
}
