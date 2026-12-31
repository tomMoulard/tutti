package core

import (
	"slices"
	"time"
)

// Hours are the time of a space on some days of the week, in minutes after
// midnight. The end can be on the next day. Without a weekday, there are none.
type Hours struct {
	Weekdays   []time.Weekday
	Start, End int
}

// Valid tells if the times exist.
func (h Hours) Valid() bool {
	start, end := SetTime{Minute: h.Start, Weekdays: h.Weekdays}, SetTime{Minute: h.End}
	return start.Valid() && end.Valid() && (len(h.Weekdays) == 0 || h.Start != h.End)
}

// on returns the hours that start on a day.
func (h Hours) on(day time.Time) (start, end time.Time) {
	y, m, d := day.Date()
	last := d
	if h.End < h.Start {
		last++
	}
	return time.Date(y, m, d, 0, h.Start, 0, 0, day.Location()), time.Date(y, m, last, 0, h.End, 0, 0, day.Location())
}

// Last returns the last start or end before now, and tells if it is a start. It
// is zero without hours. The location of now is the time zone of the user.
func (h Hours) Last(now time.Time) (at time.Time, starts bool) {
	for ago := range 9 { // A week, and the day before it for hours that end on the next day.
		day := now.AddDate(0, 0, -ago)
		if !slices.Contains(h.Weekdays, day.Weekday()) {
			continue
		}
		start, end := h.on(day)
		if !end.After(now) {
			return end, false
		}
		if !start.After(now) {
			return start, true
		}
	}
	return time.Time{}, false
}

// Contains tells if a time is in the hours.
func (h Hours) Contains(now time.Time) bool {
	_, starts := h.Last(now)
	return starts
}

// Next returns the next start, or zero without hours.
func (h Hours) Next(now time.Time) time.Time {
	if len(h.Weekdays) == 0 {
		return time.Time{}
	}
	return SetTime{Minute: h.Start, Weekdays: h.Weekdays}.Next(now, now.Location())
}

// Space holds some of the accounts of the user.
type Space struct {
	ID       string
	Accounts []string
	Hours    Hours
	// Switches is true when the hours open and close the space.
	Switches bool
}

// SpaceAt tells which space is open now, when the user opened one at a time
// before. The hours change it at their last start or end since then. The end of
// the open space opens the first space without hours. "Everything" stays open.
func SpaceAt(spaces []Space, open string, since, now time.Time) (space string, at time.Time) {
	if open == "" {
		return open, since
	}
	space, at = open, since
	for _, s := range spaces {
		if !s.Switches {
			continue
		}
		last, starts := s.Hours.Last(now)
		switch {
		case !last.After(since):
		case starts && !last.Before(at):
			space, at = s.ID, last
		case !starts && s.ID == open && last.After(at):
			space, at = restOfTheTime(spaces, open), last
		}
	}
	return space, at
}

// restOfTheTime returns the first space without hours, or the open one when
// there is none.
func restOfTheTime(spaces []Space, open string) string {
	i := slices.IndexFunc(spaces, func(s Space) bool { return len(s.Hours.Weekdays) == 0 })
	if i < 0 {
		return open
	}
	return spaces[i].ID
}

// OutOfHours tells if an account is only in spaces that are outside their hours.
func OutOfHours(spaces []Space, account string, now time.Time) bool {
	hasSpace := false
	for _, s := range spaces {
		if !slices.Contains(s.Accounts, account) {
			continue
		}
		if len(s.Hours.Weekdays) == 0 || s.Hours.Contains(now) {
			return false
		}
		hasSpace = true
	}
	return hasSpace
}
