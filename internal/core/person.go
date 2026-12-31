package core

import (
	"net/mail"
	"slices"
	"strings"
	"unicode"

	"github.com/nyaruka/phonenumbers"
)

// An international number has 15 digits at most.
const (
	minPhoneDigits = 7
	maxPhoneDigits = 15
)

// NormalizePhone keeps only the digits of an international number. It returns
// an empty string for a local number, because "06 00..." is not unique in the
// world and a wrong merge suggestion is worse than none. Two numbers in one text
// are also not a number.
func NormalizePhone(s string) string {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "00"); ok {
		s = "+" + rest
	}
	if !strings.HasPrefix(s, "+") {
		return ""
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if len(digits) < minPhoneDigits || len(digits) > maxPhoneDigits {
		return ""
	}
	return "+" + digits
}

// NormalizePhoneIn also accepts the local numbers of a country, for example
// "06..." in "FR". It returns an empty string for a number that is not valid.
func NormalizePhoneIn(s, region string) string {
	n, err := phonenumbers.Parse(s, region)
	if err != nil || !phonenumbers.IsValidNumber(n) {
		return ""
	}
	return phonenumbers.Format(n, phonenumbers.E164)
}

// FullPhone returns the international number that a user entered. A local
// number belongs to the first region where it is valid.
func FullPhone(s string, regions ...string) string {
	for _, region := range append(regions, "ZZ") { // ZZ accepts only "+".
		if n := NormalizePhoneIn(s, region); n != "" {
			return n
		}
	}
	return NormalizePhone(s)
}

// SpacedPhone writes a number for a person, for example "+33 6 55 50 41 18".
func SpacedPhone(phone string) string {
	n, err := phonenumbers.Parse(phone, "ZZ")
	if err != nil {
		return phone
	}
	return phonenumbers.Format(n, phonenumbers.INTERNATIONAL)
}

// RegionOf returns the country of an international number, for example "FR".
// It returns an empty string for a different text.
func RegionOf(phone string) string {
	n, err := phonenumbers.Parse(phone, "ZZ")
	if err != nil {
		return ""
	}
	return phonenumbers.GetRegionCodeForNumber(n)
}

// IsNumber tells if the name of a person is only a phone number. A network can
// hide a part of it, so two persons can have the same one.
func IsNumber(name string) bool {
	rest, ok := strings.CutPrefix(name, "+")
	return ok && rest != "" && rest[0] >= '0' && rest[0] <= '9' && !strings.ContainsFunc(rest, unicode.IsLetter)
}

// maxEmail is the longest address of the standard. A longer text does not fit in
// the index of the database.
const maxEmail = 320

// NormalizeEmail returns a comparable email address, or an empty string.
func NormalizeEmail(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if !strings.Contains(s, "@") || len(s) > maxEmail {
		return ""
	}
	return s
}

// FullEmail returns the email address that a user entered. It returns an empty
// string for a text that is not one address.
func FullEmail(s string) string {
	s = NormalizeEmail(s)
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s {
		return ""
	}
	return s
}

// DefaultNetwork selects where the send selector starts. available holds the
// networks of the person. filter and topicNetworks (the networks with a rule
// for the topic filter) are empty when they do not apply. last is the network
// of the last message, sent or received.
func DefaultNetwork(available, filter, topicNetworks []string, last string) string {
	keep := func(in, allowed []string) []string {
		var out []string
		for _, n := range in {
			if slices.Contains(allowed, n) {
				out = append(out, n)
			}
		}
		return out
	}
	options := available
	for _, limit := range [][]string{filter, topicNetworks} {
		if len(limit) == 0 {
			continue
		}
		if kept := keep(options, limit); len(kept) > 0 {
			options = kept
		}
	}
	if len(options) == 0 {
		return ""
	}
	if slices.Contains(options, last) {
		return last
	}
	return options[0]
}

// LongestKeep returns the longest time that messages stay, in days. 0 is
// always, so it is longer than each number.
func LongestKeep(days ...int32) int32 {
	if len(days) == 0 || slices.Contains(days, 0) {
		return 0
	}
	return slices.Max(days)
}
