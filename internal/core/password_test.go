package core

import (
	"slices"
	"testing"
)

func TestMissingInPassword(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		password string
		want     []PasswordPart
		problem  string
	}{
		{"Long-password-1", nil, ""},
		{"aaaaaaaaaA1&", nil, ""},
		{"a long Password 1", nil, ""},
		{"Motdepasse1é&", nil, ""},
		// 12 characters, and more bytes: the rule counts the characters.
		{"Éàçïôù-1Éàçï", nil, ""},
		{"ÉÀ-1éàç", []PasswordPart{PasswordLength}, "the password needs 12 characters or more"},
		{"aA1&", []PasswordPart{PasswordLength}, "the password needs 12 characters or more"},
		{"aaaaaaaaaA1", []PasswordPart{PasswordLength, PasswordOther}, "the password needs 12 characters or more, one other character, for example &"},
		{"LONG-PASSWORD-1", []PasswordPart{PasswordSmall}, "the password needs one small letter"},
		{"long-password-1", []PasswordPart{PasswordCapital}, "the password needs one capital letter"},
		{"Long-password-x", []PasswordPart{PasswordDigit}, "the password needs one digit"},
		{"Longpassword12", []PasswordPart{PasswordOther}, "the password needs one other character, for example &"},
		{"a long password", []PasswordPart{PasswordCapital, PasswordDigit}, "the password needs one capital letter, one digit"},
		// A letter without a small and a capital form is not an "other character".
		{"Longpassword1日本", []PasswordPart{PasswordOther}, "the password needs one other character, for example &"},
		{
			"",
			[]PasswordPart{PasswordLength, PasswordSmall, PasswordCapital, PasswordDigit, PasswordOther},
			"the password needs 12 characters or more, one small letter, one capital letter, one digit, one other character, for example &",
		},
	} {
		if got := MissingInPassword(c.password); !slices.Equal(got, c.want) {
			t.Errorf("MissingInPassword(%q) = %v, want %v", c.password, got, c.want)
		}
		if got := PasswordProblem(c.password); got != c.problem {
			t.Errorf("PasswordProblem(%q) = %q, want %q", c.password, got, c.problem)
		}
	}
}
