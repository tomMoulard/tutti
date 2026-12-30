package core

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDigestStart(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	day := func(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, paris) }
	now := time.Date(2026, 3, 30, 9, 15, 0, 0, paris) // The day after the change of the hour.
	for _, tt := range []struct {
		days         int
		period, read time.Time
	}{
		{1, day(3, 30), day(3, 24)},
		{7, day(3, 24), day(3, 24)},
		{30, day(3, 1), day(3, 1)},
	} {
		if period, read := DigestStart(now, tt.days); !period.Equal(tt.period) || !read.Equal(tt.read) {
			t.Errorf("%d days = %s, %s", tt.days, period, read)
		}
	}
}

func TestReadDigest(t *testing.T) {
	mine := []bool{false, true, false}
	many := `{"waiting": [`
	for i := range 30 {
		many += fmt.Sprintf(`{"message": 1, "text": "%d"},`, i)
	}
	many = strings.TrimSuffix(many, ",") + "]}"
	if d, err := ReadDigest(many, mine); err != nil || len(d.Waiting) != digestLines {
		t.Errorf("%d lines, %v", len(d.Waiting), err)
	}
	long, err := ReadDigest(`{"waiting": [{"message": 1, "text": "`+strings.Repeat("é", 300)+`"}]}`, mine)
	if err != nil || len([]rune(long.Waiting[0].Text)) != digestText {
		t.Errorf("long text = %v, %v", long, err)
	}
	for _, tt := range []struct {
		name, answer string
		want         Digest
		bad          bool
	}{
		{name: "complete", answer: `{"changed": " Lunch is at noon. ", "waiting": [{"message": 1, "text": "Alice asks for\n the code"}, {"message": 3, "text": "Bob asks you to call", "call": true}], "promised": [{"message": 2, "text": "Bring it", "due": "2026-03-30"}]}`, want: Digest{
			Changed:  "Lunch is at noon.",
			Waiting:  []DigestLine{{Message: 1, Text: "Alice asks for the code"}, {Message: 3, Text: "Bob asks you to call", Call: true}},
			Promised: []DigestLine{{Message: 2, Text: "Bring it", Due: "2026-03-30"}},
		}},
		{name: "with words around it", answer: "Here it is:\n```json\n{\"changed\": \"New\"}\n```\nBye", want: Digest{Changed: "New"}},
		{name: "a question of the owner and a promise of a different person", answer: `{"waiting": [{"message": 2, "text": "x"}], "promised": [{"message": 1, "text": "x"}]}`},
		{name: "unknown messages", answer: `{"waiting": [{"message": 0, "text": "x"}, {"message": 4, "text": "x"}, {"message": -1, "text": "x"}]}`},
		{name: "no text, and two times the same", answer: `{"waiting": [{"message": 1, "text": " "}, {"message": 1, "text": "x"}, {"message": 1, "text": "x"}]}`, want: Digest{Waiting: []DigestLine{{Message: 1, Text: "x"}}}},
		{name: "a text", answer: "Nothing new.", bad: true},
		{name: "half an answer", answer: `{"changed": "New", "waiting": [{"message": 1}`, bad: true},
		{name: "the wrong order", answer: "} {", bad: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ReadDigest(tt.answer, mine)
			if (err != nil) != tt.bad || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

func TestReadDue(t *testing.T) {
	loc := time.FixedZone("", 3600)
	for text, want := range map[string]struct {
		at         string
		allDay, ok bool
	}{
		"2026-03-30 18:00":  {"2026-03-30T18:00:00+01:00", false, true},
		" 2026-03-30T18:00": {"2026-03-30T18:00:00+01:00", false, true},
		"2026-03-30":        {"2026-03-30T12:00:00+01:00", true, true},
		"":                  {"0001-01-01T00:00:00Z", false, false},
		"tomorrow":          {"0001-01-01T00:00:00Z", false, false},
	} {
		at, allDay, ok := ReadDue(text, loc)
		if at.Format(time.RFC3339) != want.at || allDay != want.allDay || ok != want.ok {
			t.Errorf("%q = %s, %t, %t", text, at, allDay, ok)
		}
	}
}

func TestShares(t *testing.T) {
	for _, tt := range []struct {
		name         string
		counts       []int
		ofOne, total int
		want         []int
	}{
		{"no chat", nil, 40, 400, []int{}},
		{"all of them", []int{3, 0, 7}, 40, 400, []int{3, 0, 7}},
		{"at most for one chat", []int{90, 2}, 40, 400, []int{40, 2}},
		{"the busy ones share the rest", []int{90, 2, 90}, 40, 12, []int{5, 2, 5}},
		{"more chats than messages", []int{9, 9, 9}, 40, 2, []int{1, 1, 0}},
	} {
		if got := Shares(tt.counts, tt.ofOne, tt.total); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %v", tt.name, got)
		}
	}
}
