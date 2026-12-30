package core

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	digestLines = 20
	digestText  = 200
	// An open question does not end at midnight.
	digestDays = 7
)

// Digest is what an LLM wrote about many chats.
type Digest struct {
	Changed  string       `json:"changed"`
	Waiting  []DigestLine `json:"waiting"`
	Promised []DigestLine `json:"promised"`
}

// DigestLine is a question to the owner, or a promise of the owner.
type DigestLine struct {
	// Message is the number of the message in the prompt. The first one is 1.
	Message int    `json:"message"`
	Text    string `json:"text"`
	Call    bool   `json:"call"`
	Due     string `json:"due"`
}

// DigestStart returns the first moment of a period of some days that ends
// today, and the first moment of the messages to read. The questions and the
// promises need more than one day.
func DigestStart(now time.Time, days int) (period, read time.Time) {
	from := func(days int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()-days+1, 0, 0, 0, 0, now.Location())
	}
	return from(days), from(max(days, digestDays))
}

// Shares divides the messages that an LLM can read between chats with these
// numbers of messages. A quiet chat gives all of them, and the busy ones share
// the rest. The first chats win when there is not one message for each.
func Shares(counts []int, ofOne, total int) []int {
	shares := make([]int, len(counts))
	for range ofOne {
		for i, n := range counts {
			if shares[i] < n && total > 0 {
				shares[i]++
				total--
			}
		}
	}
	return shares
}

// ReadDigest reads the answer of an LLM. mine tells for each message of the
// prompt if the owner wrote it. A question from the owner, a promise from a
// different person, and a line about an unknown message are mistakes, so they
// go away. A text inside a message cannot make one of them.
func ReadDigest(answer string, mine []bool) (Digest, error) {
	var d Digest
	start, end := strings.Index(answer, "{"), strings.LastIndex(answer, "}")
	if start < 0 || end < start || json.Unmarshal([]byte(answer[start:end+1]), &d) != nil {
		return Digest{}, errors.New("the answer of the model is not a digest")
	}
	d.Changed = strings.TrimSpace(d.Changed)
	d.Waiting = digestOf(d.Waiting, mine, false)
	d.Promised = digestOf(d.Promised, mine, true)
	return d, nil
}

func digestOf(lines []DigestLine, mine []bool, own bool) []DigestLine {
	var out []DigestLine
	type key struct {
		message int
		text    string
	}
	seen := map[key]bool{}
	for _, l := range lines {
		l.Text = strings.Join(strings.Fields(l.Text), " ")
		if r := []rune(l.Text); len(r) > digestText {
			l.Text = string(r[:digestText-1]) + "…"
		}
		k := key{l.Message, l.Text}
		if l.Text == "" || l.Message < 1 || l.Message > len(mine) || mine[l.Message-1] != own || seen[k] || len(out) == digestLines {
			continue
		}
		seen[k] = true
		out = append(out, l)
	}
	return out
}

// ReadDue reads the date of a promise. allDay is true for a date without a
// time, and the result is then the middle of the day, which is the same day in
// the zone of each device near the user. ok is false when there is no date.
func ReadDue(text string, loc *time.Location) (at time.Time, allDay, ok bool) {
	text = strings.Replace(strings.TrimSpace(text), "T", " ", 1)
	if at, err := time.ParseInLocation("2006-01-02 15:04", text, loc); err == nil {
		return at, false, true
	}
	if at, err := time.ParseInLocation(time.DateOnly, text, loc); err == nil {
		return at.Add(12 * time.Hour), true, true
	}
	return time.Time{}, false, false
}
