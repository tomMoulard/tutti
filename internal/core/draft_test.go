package core

import "testing"

func TestSplitDraft(t *testing.T) {
	t.Parallel()
	for answer, want := range map[string][2]string{
		"It has four rooms.":                              {"It has four rooms.", ""},
		"I cannot tell.\n\nDRAFT: How long is the wall?":  {"I cannot tell.", "How long is the wall?"},
		"I cannot tell.\n**DRAFT:** How long is it?\n":    {"I cannot tell.", "How long is it?"},
		"DRAFT: How long is it?":                          {"The file does not tell it.", "How long is it?"},
		"I cannot tell.\nDRAFT:":                          {"I cannot tell.\nDRAFT:", ""},
		"DRAFT: this is not the last line\nIt is a plan.": {"DRAFT: this is not the last line\nIt is a plan.", ""},
	} {
		if text, draft := SplitDraft(answer); text != want[0] || draft != want[1] {
			t.Errorf("SplitDraft(%q) = %q, %q", answer, text, draft)
		}
	}
}
