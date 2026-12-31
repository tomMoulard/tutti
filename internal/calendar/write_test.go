package calendar

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/core"
)

func TestWrite(t *testing.T) {
	t.Parallel()
	start := time.Date(2030, 1, 9, 20, 0, 0, 0, time.FixedZone("CET", 3600))
	for name, allDay := range map[string]bool{"with a time": false, "a complete day": true} {
		data := Write("m1", core.PlannedEvent{Name: "Dinner, late", Start: start, AllDay: allDay, Place: "1 Long Road"})
		events, skipped, err := Parse(bytes.NewReader(data), start.AddDate(0, 0, -1), start.AddDate(0, 0, 2))
		if err != nil || skipped > 0 || len(events) != 1 {
			t.Fatalf("%s: %v, %d, %v", name, events, skipped, err)
		}
		if e := events[0]; e.Title != "Dinner, late" || e.AllDay != allDay || !allDay && !e.Start.Equal(start) {
			t.Errorf("%s = %+v", name, e)
		}
		if !strings.Contains(string(data), "LOCATION:1 Long Road") {
			t.Errorf("%s has no place: %s", name, data)
		}
	}
}
