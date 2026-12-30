package core

import (
	"fmt"
	"maps"
	"slices"
	"testing"
)

func TestRepeated(t *testing.T) {
	t.Parallel()
	card := func(id, name string, made bool, points ...string) Card {
		return Card{ID: id, Name: name, Made: made, Points: points}
	}
	for name, tt := range map[string]struct {
		cards []Card
		want  []string
	}{
		"different people":          {[]Card{card("a", "Ana", false, "+1"), card("b", "Bob", false, "+2")}, nil},
		"the same in two books":     {[]Card{card("a", "Ana", false, "+1"), card("b", "ana", false, "+1")}, []string{"b"}},
		"the one with more stays":   {[]Card{card("a", "Ana", false, "+1"), card("b", "Ana", false, "+1", "+2")}, []string{"a"}},
		"each has something":        {[]Card{card("a", "Ana", false, "+1", "+3"), card("b", "Ana", false, "+1", "+2")}, nil},
		"a family number":           {[]Card{card("a", "Ana", false, "+1"), card("b", "Bob", false, "+1")}, nil},
		"changed in Tutti":          {[]Card{card("a", "Ana", false, "+1", "+2"), card("b", "Mum", true, "+1")}, []string{"a"}},
		"two of the user stay":      {[]Card{card("a", "Ana", true, "+1"), card("b", "Ana", true, "+1")}, nil},
		"a contact without address": {[]Card{card("a", "Ana", true), card("b", "Ana", false, "+1")}, nil},
	} {
		if got := slices.Sorted(maps.Keys(Repeated(tt.cards))); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
}

func TestOnePerson(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		links []ContactPerson
		apart [][2]string
		want  string
	}{
		"nobody":                       {nil, nil, "[]"},
		"one person":                   {[]ContactPerson{{"c", "a"}}, nil, "[]"},
		"two contacts":                 {[]ContactPerson{{"c", "a"}, {"d", "b"}}, nil, "[]"},
		"one contact":                  {[]ContactPerson{{"c", "a"}, {"c", "b"}, {"c", "d"}}, nil, "[[a b d]]"},
		"the same in two books":        {[]ContactPerson{{"c", "a"}, {"c", "b"}, {"d", "b"}, {"d", "e"}}, nil, "[[a b e]]"},
		"two groups become one":        {[]ContactPerson{{"c", "a"}, {"c", "b"}, {"d", "e"}, {"d", "f"}, {"g", "b"}, {"g", "f"}}, nil, "[[a b e f]]"},
		"kept apart":                   {[]ContactPerson{{"c", "a"}, {"c", "b"}}, [][2]string{{"b", "a"}}, "[]"},
		"only one of them stays apart": {[]ContactPerson{{"c", "a"}, {"c", "b"}, {"c", "d"}}, [][2]string{{"b", "d"}}, "[[a b]]"},
	} {
		if got := fmt.Sprint(OnePerson(tt.links, tt.apart)); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
}

func TestSplitName(t *testing.T) {
	t.Parallel()
	for _, tt := range [][3]string{{"Ana", "Ana", ""}, {" Jean  Pierre Martin ", "Jean", "Pierre Martin"}, {}} {
		if first, last := SplitName(tt[0]); first != tt[1] || last != tt[2] {
			t.Errorf("SplitName(%q) = %q, %q", tt[0], first, last)
		}
	}
}

func TestFullEmail(t *testing.T) {
	t.Parallel()
	for _, tt := range [][2]string{
		{" Bob@Chen.example ", "bob@chen.example"}, {"bob"}, {"a@b@c"}, {"Bob <bob@chen.example>"}, {"a@b, c@d"},
	} {
		if got := FullEmail(tt[0]); got != tt[1] {
			t.Errorf("FullEmail(%q) = %q", tt[0], got)
		}
	}
}
