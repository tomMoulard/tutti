package core

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Span is a time when the owner is busy.
type Span struct{ Start, End time.Time }

// BusyAt tells if a time is inside a span.
func BusyAt(spans []Span, t time.Time) bool {
	return slices.ContainsFunc(spans, func(s Span) bool { return !t.Before(s.Start) && t.Before(s.End) })
}

// BusyText writes the busy times of the next days, one line for each day. It
// has no name of an event, because the text goes to an LLM.
func BusyText(spans []Span, now time.Time, days int) string {
	var b strings.Builder
	for i := range days {
		day := dayAfter(now, i)
		text := "free"
		if busy := during(spans, day); len(busy) > 0 {
			text = "busy " + strings.Join(clockTexts(busy, now.Location()), ", ")
		}
		b.WriteString(day.Start.Format("Monday 2006-01-02") + ": " + text + "\n")
	}
	return b.String()
}

// The hours of a day that a person can use.
const (
	firstHour = 8
	lastHour  = 21
)

// FreeText tells the user in one sentence when they are free: on the day that a
// text names, or in the next days.
func FreeText(spans []Span, now time.Time, days int, text string) string {
	busy := 0
	for i := range days {
		day := dayAfter(now, i)
		if namesDay(text, day.Start) {
			return freeOn(spans, day)
		}
		if len(during(spans, day)) > 0 {
			busy++
		}
	}
	if busy == 0 {
		return fmt.Sprintf("You are free in the next %d days", days)
	}
	return fmt.Sprintf("You are busy at some time on %d of the next %d days", busy, days)
}

// namesDay finds a day such as "29 December", "December 29", or "2026-12-29".
func namesDay(text string, day time.Time) bool {
	return slices.ContainsFunc([]string{"2 January", "January 2", "2006-01-02"}, func(form string) bool {
		return regexp.MustCompile(`(?i)\b` + day.Format(form) + `\b`).MatchString(text)
	})
}

func freeOn(spans []Span, day Span) string {
	whole := "all day"
	if day.Start.After(hourOf(day.Start, 0)) {
		whole = "for the rest of the day"
	}
	if len(during(spans, day)) == 0 {
		return "You are free " + whole
	}
	hours := Span{latest(day.Start, hourOf(day.Start, firstHour)), hourOf(day.Start, lastHour)}
	if !hours.Start.Before(hours.End) { // It is late in the evening.
		hours = day
	}
	free := clockTexts(between(during(spans, hours), hours), day.Start.Location())
	if len(free) == 0 {
		return "You are busy " + whole
	}
	return "You are free from " + strings.Join(free, " and from ")
}

func hourOf(day time.Time, hour int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, day.Location())
}

// dayAfter returns one of the next days. Today starts now.
func dayAfter(now time.Time, days int) Span {
	return Span{latest(hourOf(now.AddDate(0, 0, days), 0), now.Truncate(time.Minute)), hourOf(now.AddDate(0, 0, days+1), 0)}
}

// during returns the parts of the spans that are inside a time.
func during(spans []Span, limit Span) (out []Span) {
	for _, s := range merge(spans) {
		if in := (Span{latest(s.Start, limit.Start), earliest(s.End, limit.End)}); in.Start.Before(in.End) {
			out = append(out, in)
		}
	}
	return out
}

// between returns the times inside limit that no span has. The spans are in it,
// in their order.
func between(spans []Span, limit Span) (out []Span) {
	from := limit.Start
	for _, s := range append(slices.Clone(spans), Span{limit.End, limit.End}) {
		if from.Before(s.Start) {
			out = append(out, Span{from, s.Start})
		}
		from = s.End
	}
	return out
}

// clockTexts writes each span as "17:00 to 21:00". The end of the day is 24:00.
func clockTexts(spans []Span, loc *time.Location) (out []string) {
	for _, s := range spans {
		until := s.End.In(loc).Format("15:04")
		if until == "00:00" {
			until = "24:00"
		}
		out = append(out, s.Start.In(loc).Format("15:04")+" to "+until)
	}
	return out
}

// merge joins the spans that touch, so that two calendars give one line.
func merge(spans []Span) []Span {
	sorted := slices.SortedFunc(slices.Values(spans), func(a, b Span) int { return a.Start.Compare(b.Start) })
	var out []Span
	for _, s := range sorted {
		if n := len(out); n > 0 && !s.Start.After(out[n-1].End) {
			out[n-1].End = latest(out[n-1].End, s.End)
			continue
		}
		out = append(out, s)
	}
	return out
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
