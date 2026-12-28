package core

import (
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
		start := time.Date(now.Year(), now.Month(), now.Day()+i, 0, 0, 0, 0, now.Location())
		end := time.Date(now.Year(), now.Month(), now.Day()+i+1, 0, 0, 0, 0, now.Location())
		if i == 0 {
			start = now.Truncate(time.Minute)
		}
		var parts []string
		for _, s := range merge(spans) {
			from, to := latest(s.Start, start), earliest(s.End, end)
			if !from.Before(to) {
				continue
			}
			until := to.In(now.Location()).Format("15:04")
			if to.Equal(end) {
				until = "24:00"
			}
			parts = append(parts, from.In(now.Location()).Format("15:04")+" to "+until)
		}
		b.WriteString(start.Format("Monday 2006-01-02") + ": ")
		if len(parts) == 0 {
			b.WriteString("free\n")
		} else {
			b.WriteString("busy " + strings.Join(parts, ", ") + "\n")
		}
	}
	return b.String()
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
