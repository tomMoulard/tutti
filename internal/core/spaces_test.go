package core

import (
	"testing"
	"time"
)

var weekdays = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}

// december returns a time of December 2026 in Paris. The 7th is a Monday.
func december(t *testing.T, day, hour, minute int) time.Time {
	t.Helper()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(2026, 12, day, hour, minute, 0, 0, paris)
}

func TestHoursOfASpace(t *testing.T) {
	office := Hours{Weekdays: weekdays, Start: 9 * 60, End: 18 * 60}
	night := Hours{Weekdays: []time.Weekday{time.Friday}, Start: 22 * 60, End: 6 * 60}
	at := func(day, hour, minute int) time.Time { return december(t, day, hour, minute) }
	for _, x := range []struct {
		name       string
		hours      Hours
		now        time.Time
		last, next time.Time
		in         bool
	}{
		{"before the start of a Monday", office, at(7, 8, 59), at(4, 18, 0), at(7, 9, 0), false},
		{"at the start", office, at(7, 9, 0), at(7, 9, 0), at(8, 9, 0), true},
		{"at the end", office, at(7, 18, 0), at(7, 18, 0), at(8, 9, 0), false},
		{"on a weekend", office, at(12, 12, 0), at(11, 18, 0), at(14, 9, 0), false},
		{"after midnight", night, at(12, 5, 0), at(11, 22, 0), at(18, 22, 0), true},
		{"the week after", night, at(18, 21, 0), at(12, 6, 0), at(18, 22, 0), false},
		{"without hours", Hours{}, at(7, 12, 0), time.Time{}, time.Time{}, false},
	} {
		last, starts := x.hours.Last(x.now)
		if !last.Equal(x.last) || starts != x.in || x.hours.Contains(x.now) != x.in || !x.hours.Next(x.now).Equal(x.next) {
			t.Errorf("%s: last %s, starts %v, next %s", x.name, last, starts, x.hours.Next(x.now))
		}
	}
	for _, h := range []Hours{
		{Weekdays: []time.Weekday{7}, Start: 1}, {Weekdays: weekdays, Start: 60, End: 60}, {Start: -1}, {End: 24 * 60},
	} {
		if h.Valid() {
			t.Errorf("%v is valid", h)
		}
	}
	if !office.Valid() || !night.Valid() || !(Hours{}).Valid() {
		t.Error("good hours are not valid")
	}
}

func TestSpaceAt(t *testing.T) {
	office := Hours{Weekdays: weekdays, Start: 9 * 60, End: 18 * 60}
	work, private := Space{ID: "work", Hours: office, Switches: true}, Space{ID: "private"}
	club := Space{ID: "club", Hours: Hours{Weekdays: weekdays, Start: 18 * 60, End: 20 * 60}, Switches: true}
	silent := work
	silent.Switches = false
	at := func(day, hour int) time.Time { return december(t, day, hour, 0) }
	for _, x := range []struct {
		name       string
		spaces     []Space
		open       string
		since, now time.Time
		want       string
		when       time.Time
	}{
		{"the end", []Space{work, private}, "work", at(7, 9), at(7, 18), "private", at(7, 18)},
		{"the start", []Space{work, private}, "private", at(7, 18), at(8, 9), "work", at(8, 9)},
		{"in the hours", []Space{work, private}, "work", at(7, 9), at(7, 17), "work", at(7, 9)},
		{"the user came back after the end", []Space{work, private}, "work", at(7, 19), at(7, 23), "work", at(7, 19)},
		{"the user left before the start", []Space{work, private}, "private", at(7, 10), at(7, 17), "private", at(7, 10)},
		{"late, because the server was off", []Space{work, private}, "work", at(7, 9), at(12, 12), "private", at(11, 18)},
		{"off for a night", []Space{work, private}, "work", at(7, 10), at(8, 10), "work", at(8, 9)},
		{"Everything", []Space{work, private}, "", at(7, 9), at(7, 18), "", at(7, 9)},
		{"no other space", []Space{work}, "work", at(7, 9), at(7, 18), "work", at(7, 18)},
		{"without the switch", []Space{silent, private}, "work", at(7, 9), at(7, 18), "work", at(7, 9)},
		{"a start at the same time as the end", []Space{work, private, club}, "work", at(7, 9), at(7, 18), "club", at(7, 18)},
		{"the same in the other order", []Space{club, private, work}, "work", at(7, 9), at(7, 18), "club", at(7, 18)},
		{"the end of a space that is not open", []Space{work, private, club}, "work", at(7, 9), at(7, 21), "private", at(7, 18)},
	} {
		if got, when := SpaceAt(x.spaces, x.open, x.since, x.now); got != x.want || !when.Equal(x.when) {
			t.Errorf("%s: %s at %s, want %s at %s", x.name, got, when, x.want, x.when)
		}
	}
}

func TestOutOfHours(t *testing.T) {
	office := Hours{Weekdays: weekdays, Start: 9 * 60, End: 18 * 60}
	spaces := []Space{{ID: "work", Accounts: []string{"slack", "email"}, Hours: office}, {ID: "private", Accounts: []string{"email", "sms"}}}
	evening := december(t, 7, 19, 0)
	for account, want := range map[string]bool{"slack": true, "email": false, "sms": false, "irc": false} {
		if got := OutOfHours(spaces, account, evening); got != want {
			t.Errorf("%s = %v", account, got)
		}
	}
	if OutOfHours(spaces, "slack", december(t, 7, 12, 0)) {
		t.Error("Slack is silent in its hours")
	}
}
