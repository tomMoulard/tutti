package core

import (
	"slices"
	"strings"
	"testing"
)

func TestCheckMentions(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text  string
		parts []Part
		ok    bool
	}{
		"none":              {"hi", nil, true},
		"after an emoji":    {"🎉 @Bob", []Part{{3, 4}}, true},
		"two":               {"@Al @Bob", []Part{{0, 3}, {4, 4}}, true},
		"wrong order":       {"@Al @Bob", []Part{{4, 4}, {0, 3}}, false},
		"one on another":    {"@Al @Bob", []Part{{0, 6}, {4, 4}}, false},
		"no @":              {"hi Bob", []Part{{3, 3}}, false},
		"only the @":        {"@ Bob", []Part{{0, 1}}, false},
		"after the end":     {"@Bob", []Part{{0, 5}}, false},
		"before the start":  {"@Bob", []Part{{-1, 4}}, false},
		"a very large size": {"@Bob", []Part{{2, int(^uint(0) >> 1)}}, false},
	} {
		if err := CheckMentions(c.text, c.parts); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestReplaceParts(t *testing.T) {
	t.Parallel()
	text, parts := ReplaceParts("🎉 @331 and @44, @5", []Part{{3, 4}, {4, 2}, {12, 3}, {99, 1}}, func(i int, old string) string {
		return old + strings.Repeat("🙂", i)
	})
	if text != "🎉 @331 and @44🙂🙂, @5" || !slices.Equal(parts, []Part{{3, 4}, {}, {12, 7}, {}}) {
		t.Errorf("%q %v", text, parts)
	}
	if got := TextAt(text, parts[2]); got != "@44🙂🙂" {
		t.Errorf("text = %q", got)
	}
}

func TestWriteParts(t *testing.T) {
	t.Parallel()
	got := WriteParts("a & @Bob & b", []Part{{4, 4}, {5, 1}}, func(s string) string { return strings.ReplaceAll(s, "&", "&amp;") }, func(_ int, old string) string { return "<" + old + ">" })
	if got != "a &amp; <@Bob> &amp; b" {
		t.Errorf("text = %q", got)
	}
}

func TestMoveParts(t *testing.T) {
	t.Parallel()
	got := MoveParts("@Bob and @Al and @Bob", "🎉 now @Bob, and then @Bob", []Part{{0, 4}, {9, 3}, {17, 4}, {90, 1}})
	if !slices.Equal(got, []Part{{7, 4}, {}, {22, 4}, {}}) {
		t.Errorf("%v", got)
	}
	if got, ok := Shift("@Bob", "🎉: @Bob", []Part{{0, 4}}); !ok || got[0].Start != 4 {
		t.Errorf("%v %t", got, ok)
	}
	if _, ok := Shift("@Bob", "nothing", nil); ok {
		t.Error("the text is not there")
	}
}

func TestMarks(t *testing.T) {
	t.Parallel()
	text := Unmarked("a \ue000trick\ue001 ") + "🎉 " + Mark(0, "@Bob") + " " + Mark(1, "@Al") + " " + Mark(maxMarks, "@no")
	text, parts := ReadMarks(text, 3)
	if text != "a trick 🎉 @Bob @Al @no" || !slices.Equal(parts, []Part{{11, 4}, {16, 3}, {}}) {
		t.Errorf("%q %v", text, parts)
	}
	if text, parts := ReadMarks(Mark(9, "@Bob")+"\ue000", 1); text != "@Bob\ue000" || parts[0].Length != 0 {
		t.Errorf("%q %v", text, parts)
	}
}
