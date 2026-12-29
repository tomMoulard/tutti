package core

import (
	"regexp"
	"strings"
	"unicode"
)

// ownName is a sentence where a person tells the name. The name has a capital,
// so "It is late" is not one.
var ownName = regexp.MustCompile(`(?:^|[\s,;:!.?])((?i:it is|it['’]s|this is|i am|i['’]m|my name is|c['’]est|ici|je suis|je m['’]appelle)\s+(\p{Lu}[\p{L}'’-]+(?:\s\p{Lu}[\p{L}'’-]+)?)[.!]?)`)

// OwnName returns the name that a person tells in a message, and the sentence.
// Both are empty when there is no such sentence.
func OwnName(body string) (name, sentence string) {
	m := ownName.FindStringSubmatch(body)
	if m == nil {
		return "", ""
	}
	return m[2], m[1]
}

// HasName tells if a person has a name, complete or only the first one.
func HasName(person, name string) bool {
	first, _, _ := strings.Cut(person, " ")
	return strings.EqualFold(person, name) || strings.EqualFold(first, name)
}

// SameFamily tells if two persons have the same family name. The second person
// can also have it in an email address.
func SameFamily(a, b string, addresses ...string) bool {
	family := familyName(a)
	if family == "" {
		return false
	}
	if strings.EqualFold(family, familyName(b)) {
		return true
	}
	for _, address := range addresses {
		// A family can have its own domain. The last part is only a country or a kind.
		end := strings.LastIndex(address, ".")
		if !strings.Contains(address, "@") || end < 0 {
			continue
		}
		for _, part := range strings.FieldsFunc(address[:end], func(r rune) bool { return !unicode.IsLetter(r) }) {
			if strings.EqualFold(part, family) {
				return true
			}
		}
	}
	return false
}

// familyName returns the last word of a name that has two or more. A shorter
// word, for example the "J." of "Bob J.", tells nothing.
func familyName(name string) string {
	words := strings.Fields(name)
	if len(words) < 2 {
		return ""
	}
	last := words[len(words)-1]
	if len([]rune(last)) < 3 || strings.ContainsFunc(last, unicode.IsDigit) {
		return ""
	}
	return last
}
