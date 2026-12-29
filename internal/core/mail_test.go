package core

import "testing"

func TestSameDiscussion(t *testing.T) {
	for _, c := range []struct {
		name         string
		chat, answer []string
		want         bool
	}{
		{"the same people", []string{"a", "b"}, []string{"b", "a"}, true},
		{"a person joins", []string{"a", "b"}, []string{"a", "b", "c"}, true},
		{"a person leaves", []string{"a", "b", "c"}, []string{"a", "c"}, true},
		{"one joins and one leaves", []string{"a", "b"}, []string{"a", "c"}, false},
		{"only one person answers only me", []string{"a", "b"}, []string{"a"}, false},
	} {
		if got := SameDiscussion(c.chat, c.answer); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestPeopleTitle(t *testing.T) {
	for want, names := range map[string][]string{
		"":           nil,
		"Ann, Bob":   {"Ann", "Bob"},
		"A, B, C":    {"A", "B", "C"},
		"Ann, B +2":  {"Ann", "B", "C", "D"},
		"Ann, B +12": append([]string{"Ann", "B"}, make([]string, 12)...),
	} {
		if got := PeopleTitle(names); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestJoinNames(t *testing.T) {
	for want, names := range map[string][]string{"": nil, "Ann": {"Ann"}, "Ann and Bob": {"Ann", "Bob"}, "Ann, Bob and Cy": {"Ann", "Bob", "Cy"}} {
		if got := JoinNames(names); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestCompany(t *testing.T) {
	for _, c := range []struct {
		own, other, company string
		outside             bool
	}{
		{"me@northlight.example", "ann@northlight.example", "Northlight", false},
		{"me@northlight.example", "ann@paris.northlight.example", "Northlight", false},
		{"me@northlight.example", "ann@other.example", "Northlight", true},
		{"me@northlight.example", "ann@gmail.com", "Northlight", true},
		{"me@shop.co.uk", "ann@other.co.uk", "Shop", true},
		{"me@gmail.com", "ann@other.example", "", false},
		{"me@free.fr", "ann@other.example", "", false},
		{"", "ann@other.example", "", false},
	} {
		if got := Company(c.own); got != c.company {
			t.Errorf("Company(%s) = %q", c.own, got)
		}
		if got := IsOutside(c.own, c.other); got != c.outside {
			t.Errorf("IsOutside(%s, %s) = %v", c.own, c.other, got)
		}
	}
}
