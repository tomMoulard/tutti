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
		{"Hi mum I am late", "mum", "Anne Dupont", "Hi Anne I am late"},
		{"Hi Mum Mum!", "Mum", "Anne", "Hi Anne Anne!"},
		{"Mum, are you there?", "Mum", "Anne", "Anne, are you there?"},
		// A usual word of the language stays.
		{"Hi Paul. My train is late.", "My landlord", "Paul Martin", "Hi Paul. My train is late."},
		{"Hi. My train is late.", "My landlord", "", "Hi. My train is late."},
		{"Hi My landlord. I lost my key.", "My landlord", "Paul Martin", "Hi Paul Martin. I lost my key."},
		{"Hi, it is my train.", "my landlord", "Paul Martin", "Hi, it is my train."},
		{"Will you come?", "Will Smith", "William Smith", "Will you come?"},
		{"Hi Will. Will you come?", "Will Smith", "William Smith", "Hi William. Will you come?"},
	} {
		if got := PublicNames(c.text, c.private, c.public); got != c.want {
			t.Errorf("PublicNames(%q, %q, %q) = %q, and not %q", c.text, c.private, c.public, got, c.want)
		}
	}
}
