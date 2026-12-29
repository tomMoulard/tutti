package core

import (
	"strings"
	"unicode"
)

// MinPassword is the number of characters that a new password needs.
const MinPassword = 12

// PasswordPart is one part of the rule for a new password.
type PasswordPart int

// The parts of the rule, in the order that the user reads them.
const (
	PasswordLength PasswordPart = iota
	PasswordSmall
	PasswordCapital
	PasswordDigit
	PasswordOther
)

var passwordParts = map[PasswordPart]string{
	PasswordLength:  "12 characters or more",
	PasswordSmall:   "one small letter",
	PasswordCapital: "one capital letter",
	PasswordDigit:   "one digit",
	PasswordOther:   "one other character, for example &",
}

func (p PasswordPart) String() string { return passwordParts[p] }

// MissingInPassword gives the parts of the rule that a new password does not
// have. The rule is for a password that a person sets, and never for a login:
// a password from before the rule continues to work. A space, a sign, and each
// character that is not a letter and not a digit is an "other character".
func MissingInPassword(password string) []PasswordPart {
	has := map[PasswordPart]bool{}
	n := 0
	for _, r := range password {
		n++
		switch {
		case unicode.IsLower(r):
			has[PasswordSmall] = true
		case unicode.IsUpper(r):
			has[PasswordCapital] = true
		case unicode.IsDigit(r):
			has[PasswordDigit] = true
		case !unicode.IsLetter(r):
			has[PasswordOther] = true
		}
	}
	has[PasswordLength] = n >= MinPassword
	var missing []PasswordPart
	for p := PasswordLength; p <= PasswordOther; p++ {
		if !has[p] {
			missing = append(missing, p)
		}
	}
	return missing
}

// PasswordProblem is the text for a new password that the rule refuses, and
// the empty text for a good one.
func PasswordProblem(password string) string {
	missing := MissingInPassword(password)
	if len(missing) == 0 {
		return ""
	}
	parts := make([]string, len(missing))
	for i, p := range missing {
		parts[i] = p.String()
	}
	return "the password needs " + strings.Join(parts, ", ")
}
