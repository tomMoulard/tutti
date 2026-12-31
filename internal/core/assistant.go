package core

import (
	"regexp"
	"strings"
)

// Level is what the assistant does by itself in a chat when a message arrives.
type Level int

// The levels, from the least to the most. Inherit is the zero value.
const (
	Inherit    Level = iota
	LevelOff         // It does nothing, and does not read the chat by itself.
	LevelDraft       // It does nothing, but it knows the chat for a question of the user.
	LevelAsk         // It writes a draft.
	LevelAlone       // It sends a reply.
)

// AssistantLevel returns the level that applies. A chat wins over a network,
// and a network wins over the settings. LevelOff in the settings stops the
// assistant everywhere.
func AssistantLevel(settings, network, chat Level) Level {
	if settings == LevelOff {
		return LevelOff
	}
	for _, l := range []Level{chat, network, settings} {
		if l != Inherit {
			return l
		}
	}
	return LevelOff
}

var (
	secretWords = []string{
		"code", "password", "passcode", "pin", "iban", "mot de passe", "passwort", "kennwort", "contraseña",
		"otp", "cvv", "digicode",
	}
	money = regexp.MustCompile(`(?i)[$€£¥]|\b(eur|usd|gbp|chf|euros?|dollars?|bitcoin|invoice|facture|rechnung|refund|virement|transfer|payment|pay|paid|payer|bank)\b`)
	// Four to eight digits alone are possibly a code.
	digits = regexp.MustCompile(`(^|[^\d:/.-])\d{4,8}($|[^\d:/.-])`)
)

// Sensitive tells if a text is about a secret or about money. The assistant
// never sends such a text without the approval of the user.
func Sensitive(texts ...string) bool {
	for _, t := range texts {
		if money.MatchString(t) || digits.MatchString(t) {
			return true
		}
		for _, w := range secretWords {
			if HasWord(t, w) {
				return true
			}
		}
	}
	return false
}

// IsYes reads the answer of an LLM to a question with yes or no.
func IsYes(answer string) bool {
	word := strings.TrimLeft(strings.ToLower(strings.TrimSpace(answer)), `*"'_`)
	return strings.HasPrefix(word, "yes") || strings.HasPrefix(word, "oui")
}

var turnOn = regexp.MustCompile(`(?i)^((yes|good|great|perfect|ok|okay|oui|sí|ja)[\s,.!]+)?` +
	`(turn it on|switch it on|start it|active-le|allume-le|schalte es ein|actívalo)([\s,]+please)?[\s.!]*$`)

// TurnsOn tells that a text of the user turns on what the assistant proposed.
// The complete text must say it, so "when I am back, turn it on" does nothing.
func TurnsOn(text string) bool { return turnOn.MatchString(strings.TrimSpace(text)) }
