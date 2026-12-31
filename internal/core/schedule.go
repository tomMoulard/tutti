package core

import (
	"slices"
	"time"
)

// Window is the part of each day when a workflow can run, in minutes after
// midnight. EndMinute is not part of the window.
type Window struct {
	StartMinute, EndMinute int
	Location               *time.Location
}

func (w Window) on(day time.Time) (start, end time.Time) {
	y, m, d := day.In(w.Location).Date()
	return time.Date(y, m, d, 0, w.StartMinute, 0, 0, w.Location),
		time.Date(y, m, d, 0, w.EndMinute, 0, 0, w.Location)
}

// Contains tells if t is in the window.
func (w Window) Contains(t time.Time) bool {
	start, end := w.on(t)
	return !t.Before(start) && t.Before(end)
}

// NextRun returns a random time between shortest and longest after now. A time
// outside the window moves into the next window, with a random part so that
// the first message of the day is not always at the same minute. random
// returns a number in [0, 1).
func NextRun(now time.Time, shortest, longest time.Duration, w Window, random func() float64) time.Time {
	spread := longest - shortest
	t := now.Add(shortest + time.Duration(random()*float64(spread)))
	if w.Contains(t) {
		return t
	}
	start, end := w.on(t)
	if !t.Before(end) {
		start, end = w.on(t.In(w.Location).AddDate(0, 0, 1))
	}
	return start.Add(time.Duration(random() * float64(min(spread, end.Sub(start)))))
}

// WaitBeforeTry returns the time before Tutti sends a message again by itself.
// Each wait is two times longer than the one before.
func WaitBeforeTry(tries int) time.Duration { return 30 * time.Second << tries }

// Wait returns the time until the window opens, or zero inside the window.
func (w Window) Wait(now time.Time) time.Duration {
	if w.Contains(now) {
		return 0
	}
	start, end := w.on(now)
	if !now.Before(end) {
		start, _ = w.on(now.In(w.Location).AddDate(0, 0, 1))
	}
	return start.Sub(now)
}

// SetTime is a time of the day on some days of the week, or on one date of each
// year. Without weekdays and without a date, it is each day.
type SetTime struct {
	Minute   int // After midnight.
	Weekdays []time.Weekday
	Month    time.Month
	Day      int
}

// Valid tells if the time exists.
func (s SetTime) Valid() bool {
	for _, d := range s.Weekdays {
		if d < time.Sunday || d > time.Saturday {
			return false
		}
	}
	if s.Minute < 0 || s.Minute >= 24*60 {
		return false
	}
	if s.Month == 0 && s.Day == 0 {
		return true
	}
	// 2024 has the 29th of February.
	y, m, d := time.Date(2024, s.Month, s.Day, 0, 0, 0, 0, time.UTC).Date()
	return y == 2024 && m == s.Month && d == s.Day
}

func (s SetTime) on(day time.Time) bool {
	if s.Month == 0 {
		return len(s.Weekdays) == 0 || slices.Contains(s.Weekdays, day.Weekday())
	}
	if s.Month == time.February && s.Day == 29 && day.Month() == time.February && day.Day() == 28 {
		return day.AddDate(0, 0, 1).Month() == time.March // The year has no 29th.
	}
	return day.Month() == s.Month && day.Day() == s.Day
}

// Next returns the first time after now. The time must be valid.
func (s SetTime) Next(now time.Time, loc *time.Location) time.Time {
	y, m, d := now.In(loc).Date()
	for ; ; d++ {
		if at := time.Date(y, m, d, 0, s.Minute, 0, 0, loc); at.After(now) && s.on(at) {
			return at
		}
	}
}
