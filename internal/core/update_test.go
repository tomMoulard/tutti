package core

import (
	"testing"
	"time"
)

func TestUpdatesRun(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 2, 4, 0, 0, 0, time.UTC)
	for age, want := range map[time.Duration]bool{0: true, 5 * time.Minute: true, 29 * time.Minute: true, 30 * time.Minute: false, 48 * time.Hour: false} {
		if got := UpdatesRun(now.Add(-age), now); got != want {
			t.Errorf("a look %v ago = %v", age, got)
		}
	}
}

func TestParseUpdate(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"2026-12-02T04:00:00Z 0.1.12\n": "0.1.12",
		"":                              "",
		"2026-12-02T04:00:00Z":          "",
		"yesterday 0.1.12":              "",
	} {
		at, version, ok := ParseUpdate(line)
		if ok != (want != "") {
			t.Errorf("%q = %v", line, ok)
		}
		if ok && (version != want || !at.Equal(time.Date(2026, 12, 2, 4, 0, 0, 0, time.UTC))) {
			t.Errorf("%q = %v, %q", line, at, version)
		}
	}
}
