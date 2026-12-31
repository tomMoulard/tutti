package core

import (
	"strings"
	"testing"
	"time"
)

func TestFindLink(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"no link here":                                "",
		"see https://a.example/x.":                    "https://a.example/x",
		"(https://a.example/x)":                       "https://a.example/x",
		"https://a.example/Tea_(drink) is good":       "https://a.example/Tea_(drink)",
		"HTTP://A.example?q=1&r=2, then http://b.com": "HTTP://A.example?q=1&r=2",
		"https://user:secret@a.example":               "",
		"ftp://a.example and mailto:x@a.example":      "",
		"https://!":                                   "",
	} {
		if got := FindLink(text); got != want {
			t.Errorf("FindLink(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestBusyText(t *testing.T) {
	t.Parallel()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, paris) }
	spans := []Span{
		{at(28, 14), at(28, 15)}, {at(28, 15).UTC(), at(28, 16).UTC()}, // They touch.
		{at(28, 8), at(28, 9)},  // It is past.
		{at(29, 22), at(30, 7)}, // It crosses midnight.
		{at(31, 0), at(31, 0)},  // It is empty.
	}
	got := BusyText(spans, at(28, 10), 4)
	want := strings.Join([]string{
		"Monday 2026-12-28: busy 14:00 to 16:00",
		"Tuesday 2026-12-29: busy 22:00 to 24:00",
		"Wednesday 2026-12-30: busy 00:00 to 07:00",
		"Thursday 2026-12-31: free", "",
	}, "\n")
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !BusyAt(spans, at(28, 14)) || BusyAt(spans, at(28, 16)) {
		t.Error("BusyAt is wrong at the limits")
	}
}

func TestFreeText(t *testing.T) {
	t.Parallel()
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }
	spans := []Span{{at(29, 7), at(29, 10)}, {at(29, 12), at(29, 17)}, {at(30, 6), at(30, 23)}, {at(31, 20), at(32, 9)}, {at(33, 21), at(33, 23)}}
	now := at(28, 10)
	for text, want := range map[string]string{
		"Tuesday 29 December, 18:00":     "You are free from 10:00 to 12:00 and from 17:00 to 21:00",
		"on 2026-12-30":                  "You are busy all day",
		"december 31 at noon":            "You are free from 08:00 to 20:00",
		"The visit is on 28 December.":   "You are free for the rest of the day",
		"2 January 2027":                 "You are free from 08:00 to 21:00",
		"3 January 2027":                 "You are free all day",
		"129 December, or 9 December":    "You are busy at some time on 5 of the next 14 days",
		"on 28 January, after this list": "You are busy at some time on 5 of the next 14 days",
	} {
		if got := FreeText(spans, now, 14, text); got != want {
			t.Errorf("%s: got %q, want %q", text, got, want)
		}
	}
	for hour, want := range map[int]string{
		6: "You are free from 08:00 to 12:00 and from 17:00 to 21:00", 13: "You are free from 17:00 to 21:00",
		18: "You are free from 18:00 to 21:00", 22: "You are free from 22:00 to 23:00", 23: "You are busy for the rest of the day",
	} {
		busy := []Span{{at(28, 12), at(28, 17)}, {at(28, 23), at(29, 0)}}
		if got := FreeText(busy, at(28, hour), 14, "28 December"); got != want {
			t.Errorf("today at %d: got %q, want %q", hour, got, want)
		}
	}
	if got := FreeText(nil, now, 14, ""); got != "You are free in the next 14 days" {
		t.Errorf("without an event: %q", got)
	}
}
