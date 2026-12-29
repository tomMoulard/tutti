package core

import (
	"errors"
	"strings"
	"unicode/utf16"
)

// Part is a part of a text. It counts UTF-16 units, as a browser and most of
// the networks do, so an emoji is two units.
type Part struct{ Start, Length int }

// End is the first unit after the part.
func (s Part) End() int { return s.Start + s.Length }

func units(s string) []uint16 { return utf16.Encode([]rune(s)) }

// TextLength returns the number of UTF-16 units of a text.
func TextLength(s string) int { return len(units(s)) }

// in tells if the part is in the text and is not empty.
func (s Part) in(text []uint16) bool {
	return s.Start >= 0 && s.Length > 0 && s.Length <= len(text) && s.Start <= len(text)-s.Length
}

// TextAt returns a part of a text, or nothing when the part is not in the text.
func TextAt(text string, s Part) string {
	u := units(text)
	if !s.in(u) {
		return ""
	}
	return string(utf16.Decode(u[s.Start:s.End()]))
}

// CheckMentions makes sure that each part is an "@" with a name, and that no
// part is on another one. The parts are in the order of the text.
func CheckMentions(text string, parts []Part) error {
	u, last := units(text), 0
	for _, s := range parts {
		if !s.in(u) || s.Start < last || s.Length < 2 || u[s.Start] != '@' {
			return errors.New("a mention is not at its place in the text")
		}
		last = s.End()
	}
	return nil
}

// ReplaceParts writes a new text at each part, and returns the new places. The
// parts are in the order of the text. A part that is not in the text, or that
// is on another one, has no effect, and its new place is empty.
func ReplaceParts(text string, parts []Part, with func(i int, old string) string) (string, []Part) {
	u, moved := units(text), make([]Part, len(parts))
	var out []uint16
	last := 0
	for i, s := range parts {
		if !s.in(u) || s.Start < last {
			continue
		}
		out = append(out, u[last:s.Start]...)
		written := units(with(i, string(utf16.Decode(u[s.Start:s.End()]))))
		moved[i] = Part{len(out), len(written)}
		out = append(out, written...)
		last = s.End()
	}
	return string(utf16.Decode(append(out, u[last:]...))), moved
}

// WriteParts writes a text in the form of a network: with writes the parts, and
// rest writes the text between them.
func WriteParts(text string, parts []Part, rest func(string) string, with func(i int, old string) string) string {
	u, last := units(text), 0
	var b strings.Builder
	for i, s := range parts {
		if !s.in(u) || s.Start < last {
			continue
		}
		b.WriteString(rest(string(utf16.Decode(u[last:s.Start]))))
		b.WriteString(with(i, string(utf16.Decode(u[s.Start:s.End()]))))
		last = s.End()
	}
	b.WriteString(rest(string(utf16.Decode(u[last:]))))
	return b.String()
}

// MoveParts finds the parts of a text again after a change of the text. The
// place of a part that is not there any more is empty.
func MoveParts(before, after string, parts []Part) []Part {
	out := make([]Part, len(parts))
	last := 0
	for i, s := range parts {
		name := TextAt(before, s)
		at := strings.Index(after[last:], name)
		if name == "" || at < 0 {
			continue
		}
		at += last
		out[i] = Part{TextLength(after[:at]), s.Length}
		last = at + len(name)
	}
	return out
}

// Shift moves the parts of a text to the same text in a longer one, for example
// after "Alice: ". ok is false when the longer text does not have the text.
func Shift(text, longer string, parts []Part) (out []Part, ok bool) {
	at := strings.LastIndex(longer, text)
	if at < 0 {
		return nil, false
	}
	by := TextLength(longer[:at])
	for _, s := range parts {
		out = append(out, Part{s.Start + by, s.Length})
	}
	return out, true
}

// These characters have no meaning in Unicode. They mark a mention while a
// network changes its text to plain text.
const (
	markStart  = '\ue000'
	markEnd    = '\ue001'
	markNumber = '\ue100'
	maxMarks   = 1000
)

// Unmarked removes the marks that a person wrote.
func Unmarked(text string) string {
	return strings.Map(func(r rune) rune {
		if r == markStart || r == markEnd {
			return -1
		}
		return r
	}, text)
}

// Mark puts the marks of mention i around a text.
func Mark(i int, text string) string {
	if i >= maxMarks {
		return text
	}
	return string([]rune{markStart, markNumber + rune(i)}) + text + string(markEnd) //nolint:gosec // i is less than maxMarks.
}

// ReadMarks removes the marks, and returns the place of n mentions.
func ReadMarks(text string, n int) (string, []Part) {
	parts := make([]Part, n)
	var out []uint16
	open := -1
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; {
		case r == markStart && i+1 < len(runes):
			i++
			if k := int(runes[i] - markNumber); k >= 0 && k < n {
				open = k
				parts[k].Start = len(out)
			}
		case r == markEnd:
			if open >= 0 {
				parts[open].Length = len(out) - parts[open].Start
			}
			open = -1
		default:
			out = utf16.AppendRune(out, r)
		}
	}
	return string(utf16.Decode(out)), parts
}
