package core

import (
	"slices"
	"testing"
)

func TestReadChatLines(t *testing.T) {
	t.Parallel()
	unread := []int32{2, 0, 1}
	for name, c := range map[string]struct {
		answer string
		want   []ChatLine
	}{
		"each chat one time": {
			`{"chats": [{"chat": 2, "text": " Hi "}, {"chat": 2, "text": "Again"}, {"chat": 1, "text": "Yes", "waits": true}]}`,
			[]ChatLine{{Chat: 2, Text: "Hi"}, {Chat: 1, Text: "Yes", Waits: true}},
		},
		"unread only":     {`{"unread": true, "chats": [{"chat": 2, "text": "Hi"}, {"chat": 3, "text": "Yes"}]}`, []ChatLine{{Chat: 3, Text: "Yes"}}},
		"an unknown chat": {`{"chats": [{"chat": 0, "text": "a"}, {"chat": 4, "text": "b"}, {"chat": 1, "text": " "}]}`, nil},
	} {
		got, err := ReadChatLines(c.answer, unread)
		if err != nil || !slices.Equal(got.Chats, c.want) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	if _, err := ReadChatLines("no JSON", unread); err == nil {
		t.Error("a text without JSON is not a list")
	}
}

func TestPublicNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ text, private, public, want string }{
		{"Hi Mum. Are you there?", "Mum", "Anne Dupont", "Hi Anne. Are you there?"},
		{"Hi Mum.", "Mum", "", "Hi."},
		{"Hi José, thanks.", "José Plumber", "J. Silva", "Hi J., thanks."},
		{"Hi Noor.", "Noor Haddad", "Noor", "Hi Noor."},
		{"Hi Noor Work.", "Noor Work", "Noor Haddad", "Hi Noor Haddad."},
		{"Maximum", "Max", "Maxime", "Maximum"},
		{"Hi Ben.", "Ben", "Ben", "Hi Ben."},
		{"Hi.", "", "Ben", "Hi."},
	} {
		if got := PublicNames(c.text, c.private, c.public); got != c.want {
			t.Errorf("PublicNames(%q, %q, %q) = %q, and not %q", c.text, c.private, c.public, got, c.want)
		}
	}
}
