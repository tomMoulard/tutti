package core

import "testing"

func TestNextProfile(t *testing.T) {
	t.Parallel()
	all := []Profile{{ID: "work", Space: "office"}, {ID: "home", Space: "private"}, {ID: "holidays"}}
	for name, c := range map[string]struct{ current, space, want string }{
		"a space with a profile":                  {"", "office", "work"},
		"a different space":                       {"work", "private", "home"},
		"a space without a profile":               {"work", "club", ""},
		"the view of all the accounts":            {"work", "", ""},
		"one that the user turned on stays":       {"holidays", "office", "holidays"},
		"it also stays without a space":           {"holidays", "", "holidays"},
		"a profile that does not exist any more":  {"old", "", ""},
		"the profile of a space that opens again": {"work", "office", "work"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := NextProfile(all, c.current, c.space); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
