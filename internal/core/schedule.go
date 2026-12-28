package core

import "time"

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
