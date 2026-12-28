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
