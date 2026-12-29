package core

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Search is a question to the message search.
type Search struct {
	Words    []string
	Networks []string
	FromMe   bool
	// From is the start of the name of the sender.
	From    string
	HasFile bool
}

// ParseSearch reads words and the filters "network:", "from:", and "has:file".
// A filter with an unknown value is a normal word.
func ParseSearch(query string) Search {
	var s Search
	for _, word := range strings.Fields(query) {
		name, value, _ := strings.Cut(strings.ToLower(word), ":")
		switch {
		case name == "network" && value != "":
			for id := range strings.SplitSeq(value, ",") {
				if _, ok := FindNetwork(id); ok {
					s.Networks = append(s.Networks, id)
				}
			}
			if len(s.Networks) > 0 {
				continue
			}
		case name == "from" && value == "me":
			s.FromMe = true
			continue
		case name == "from" && value != "":
			s.From = value
			continue
		case name == "has" && value == "file":
			s.HasFile = true
			continue
		}
		s.Words = append(s.Words, word)
	}
	return s
}

// Empty is true when the question has no word and no filter.
func (s Search) Empty() bool {
	return len(s.Words) == 0 && len(s.Networks) == 0 && !s.FromMe && s.From == "" && !s.HasFile
}

// Patterns returns the words for the LIKE operator of the database.
func (s Search) Patterns() []string {
	out := make([]string, len(s.Words))
	for i, w := range s.Words {
		out[i] = "%" + escapeLike(w) + "%"
	}
	return out
}

// IndexPattern returns the pattern of the longest word, for the index of the
// text. The index knows groups of three characters, so it is empty when no
// word is that long.
func (s Search) IndexPattern() string {
	longest := ""
	for _, w := range s.Words {
		if utf8.RuneCountInString(w) > utf8.RuneCountInString(longest) {
			longest = w
		}
	}
	if utf8.RuneCountInString(longest) < 3 {
		return ""
	}
	return "%" + escapeLike(longest) + "%"
}

// FromPattern is From for the LIKE operator, or an empty text.
func (s Search) FromPattern() string {
	if s.From == "" {
		return ""
	}
	return escapeLike(s.From) + "%"
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// Section is a group of chats that takes the chats of some networks.
type Section struct {
	ID       string
	Networks []string
	Quiet    bool // Silent at night and on weekends.
}

// SectionOf returns the section of a chat that the user did not move.
func SectionOf(sections []Section, networks []string) string {
	for _, s := range sections {
		if slices.ContainsFunc(networks, func(n string) bool { return slices.Contains(s.Networks, n) }) {
			return s.ID
		}
	}
	return ""
}
