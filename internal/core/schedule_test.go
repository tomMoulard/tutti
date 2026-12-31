package core

import (
	"math/rand/v2"
	"testing"
	"time"
)

func TestWaitBeforeTryEndsInOneHour(t *testing.T) {
	var all time.Duration
	for tries := range 5 {
		all += WaitBeforeTry(tries)
	}
	if first := WaitBeforeTry(0); first != 30*time.Second || all > time.Hour {
		t.Errorf("the first wait is %s, all are %s", first, all)
	}
}

func TestNextRun(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	w := Window{StartMinute: 8 * 60, EndMinute: 20 * 60, Location: paris}
	at := func(day, hour int) time.Time { return time.Date(2026, 3, day, hour, 0, 0, 0, paris) }
	half := func() float64 { return 0.5 }
	tests := []struct {
		name      string
		now, want time.Time
	}{
		{"inside the window", at(10, 8), at(10, 15)},
		{"after the window moves to the next day", at(10, 14), at(11, 9)},
		{"before the window moves to the same day", at(10, 23), at(11, 9)},
		{"the day when summer time starts", at(28, 14), at(29, 9)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NextRun(tt.now, 6*time.Hour, 8*time.Hour, w, half); !got.Equal(tt.want) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
	now := at(1, 0)
	for range 2000 {
		next := NextRun(now, 6*time.Hour, 8*time.Hour, w, rand.Float64)
		if !w.Contains(next) || next.Sub(now) < 6*time.Hour {
			t.Fatalf("from %s to %s", now, next)
		}
		now = next
	}
}
