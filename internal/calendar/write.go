package calendar

import (
	"bytes"
	"time"

	"github.com/emersion/go-ical"

	"github.com/tomMoulard/tutti/internal/core"
)

// eventLength is the length of an event that has only a start.
const eventLength = time.Hour

// Write returns a calendar file with one event. id stays the same for a second
// copy of the event, so that a calendar shows it one time.
func Write(id string, e core.PlannedEvent) []byte {
	event := ical.NewEvent()
	event.Props.SetText(ical.PropUID, id+"@tutti")
	event.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
	event.Props.SetText(ical.PropSummary, e.Name)
	if e.AllDay {
		event.Props.SetDate(ical.PropDateTimeStart, e.Start)
	} else {
		event.Props.SetDateTime(ical.PropDateTimeStart, e.Start.UTC())
		event.Props.SetDateTime(ical.PropDateTimeEnd, e.Start.UTC().Add(eventLength))
	}
	if e.Place != "" {
		event.Props.SetText(ical.PropLocation, e.Place)
	}
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//Tutti//EN")
	cal.Props.SetText(ical.PropMethod, "PUBLISH")
	cal.Children = append(cal.Children, event.Component)
	var b bytes.Buffer
	_ = ical.NewEncoder(&b).Encode(cal) // The event has all that the format needs.
	return b.Bytes()
}
