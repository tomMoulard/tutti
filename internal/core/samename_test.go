package core

import "testing"

func TestOwnName(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"It is Noor.":                      "Noor|It is Noor.",
		"Hi! it's Noor Haddad, new number": "Noor Haddad|it's Noor Haddad",
		"Hello, this is Zoé":               "Zoé|this is Zoé",
		"Salut c’est Jean-Luc !":           "Jean-Luc|c’est Jean-Luc",
		"New phone. My name is O'Brien":    "O'Brien|My name is O'Brien",
		"It is late.":                      "|",
		"I am in front of the door":        "|",
		"Visit Noor":                       "|",
		"":                                 "|",
		"The habit is Noor":                "|",
		"I am Noor. This is Theo.":         "Noor|I am Noor.",
		"Dis is it is\nTheo":               "Theo|it is\nTheo",
	} {
		name, sentence := OwnName(body)
		if name+"|"+sentence != want {
			t.Errorf("OwnName(%q) = %q, %q", body, name, sentence)
		}
	}
}

func TestSameNames(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		person, name string
		want         bool
	}{
		{"Noor Haddad", "Noor", true},
		{"Noor Haddad", "noor haddad", true},
		{"Noor", "Noor", true},
		{"Noor Haddad", "Haddad", false},
		{"Noora", "Noor", false},
		{"", "Noor", false},
	} {
		if got := HasName(tt.person, tt.name); got != tt.want {
			t.Errorf("HasName(%q, %q) = %t", tt.person, tt.name, got)
		}
	}
	for _, tt := range []struct {
		a, b, address string
		want          bool
	}{
		{"Noor Haddad", "Sami HADDAD", "", true},
		{"Noor Haddad", "Sami Diaz", "", false},
		{"Noor Haddad", "Haddad", "", false},
		{"Noor Haddad", "s.haddad@studio.example", "s.haddad@studio.example", true},
		{"Noor Haddad", "x", "noor.h@haddad.example", true},
		{"Noor Haddad", "x", "noor@studio.haddad", false},
		{"Noor Haddad", "x", "haddady@studio.example", false},
		{"Noor Haddad", "x", "haddad", false},
		{"Noor", "Noor", "noor@studio.example", false},
		{"Bob J.", "Ada J.", "", false},
		{"Bob 1234", "Ada 1234", "", false},
	} {
		if got := SameFamily(tt.a, tt.b, tt.address); got != tt.want {
			t.Errorf("SameFamily(%q, %q, %q) = %t", tt.a, tt.b, tt.address, got)
		}
	}
}
