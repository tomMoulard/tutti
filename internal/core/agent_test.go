package core

import "testing"

func TestReadAgentMove(t *testing.T) {
	t.Parallel()
	for answer, want := range map[string][2]string{
		"CODE: 1 + 1":                  {"CODE", "1 + 1"},
		"CODE:\n```js\nlet a: b\n```":  {"CODE", "let a: b"},
		"PAGE: https://example.com/a ": {"PAGE", "https://example.com/a"},
		"DONE: 12 euros: cheap":        {"DONE", "12 euros: cheap"},
		"The price: 12 euros":          {"DONE", "The price: 12 euros"},
		"":                             {"DONE", ""},
	} {
		if move, text := ReadAgentMove(answer); string(move) != want[0] || text != want[1] {
			t.Errorf("%q = %s, %q", answer, move, text)
		}
	}
}

func TestHasLink(t *testing.T) {
	t.Parallel()
	const task = "Read https://example.com/menu, then (https://example.org)."
	for address, want := range map[string]bool{
		"https://example.com/menu": true, "https://example.org": true, "https://example.com": false, "https://example.com/menu?q=secret": false, "": false,
	} {
		if HasLink(task, address) != want {
			t.Errorf("HasLink(%q) = %v", address, !want)
		}
	}
}
