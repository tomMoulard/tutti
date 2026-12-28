package core

import (
	"strings"
	"unicode"
)

// maxAutoTranslate keeps a newsletter away from the model. The user can still
// translate it from the menu of the message.
const maxAutoTranslate = 4000

// CanTranslate tells if an automatic translation of a text can be useful: it
// has a word that is not a link or a mention, and it is not very long.
func CanTranslate(text string) bool {
	if len([]rune(text)) > maxAutoTranslate {
		return false
	}
	for _, word := range strings.Fields(text) {
		if strings.Contains(word, "://") || strings.HasPrefix(word, "@") {
			continue
		}
		letters := 0
		for _, r := range word {
			if unicode.IsLetter(r) {
				letters++
			}
			// One character is a word in some languages, for example in Chinese.
			if letters > 1 || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
				return true
			}
		}
	}
	return false
}
