package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/calendar"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	calendarAge = 10 * time.Minute
	// After an error, Tutti waits before the next try.
	calendarRetry = time.Minute
	calendarDays  = 60
	busyDays      = 14
)

// calendars keeps the events in memory only. After a restart, the hub loads
// them again.
type calendars struct {
	mu   sync.Mutex
	data map[string]calendarData
}

type calendarData struct {
	events  []calendar.Event
	skipped int
	err     error
	at      time.Time
}

func (c *calendars) get(id string) (calendarData, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.data[id]
	age := calendarAge
	if d.err != nil {
		age = calendarRetry
	}
	return d, ok && time.Since(d.at) < age
}

func (c *calendars) set(id string, d calendarData) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data == nil {
		c.data = map[string]calendarData{}
	}
	c.data[id] = d
}

func (c *calendars) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.data, id)
}

func (h *Hub) loadCalendar(ctx context.Context, row db.Calendar, loc *time.Location) calendarData {
	if d, ok := h.calendars.get(row.ID); ok {
		return d
	}
	d := h.readCalendar(ctx, row, loc)
	// A client that left says nothing about the calendar. A server that is too
	// slow is an error to keep, or each new message waits for it again.
	if !errors.Is(ctx.Err(), context.Canceled) {
		h.calendars.set(row.ID, d)
	}
	return d
}

// readCalendar asks the server of the calendar, and keeps nothing.
func (h *Hub) readCalendar(ctx context.Context, row db.Calendar, loc *time.Location) calendarData {
	var d calendarData
	address, err := h.secrets.Open(row.SealedUrl, h.ownerID)
	if err == nil {
		now := time.Now().In(loc)
		d.events, d.skipped, err = calendar.Read(ctx, h.transport, address, now.Add(-24*time.Hour), now.AddDate(0, 0, calendarDays))
	}
	d.err, d.at = err, time.Now()
	return d
}

// busy returns the busy times of all the calendars. An error of one calendar is
// an error of all, because "free" is then possibly false.
func (h *Hub) busy(ctx context.Context, loc *time.Location) ([]core.Span, error) {
	rows, err := h.q.ListCalendars(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, precondition("add a calendar in the settings of the assistant first")
	}
	var out []core.Span
	for _, row := range rows {
		d := h.loadCalendar(ctx, row, loc)
		if d.err != nil {
			return nil, precondition("could not look at the calendar %s: %w", row.Name, d.err)
		}
		if d.skipped > 0 {
			return nil, precondition("Tutti cannot read %d events of the calendar %s", d.skipped, row.Name)
		}
		for _, e := range d.events {
			if e.Busy {
				out = append(out, core.Span{Start: e.Start, End: e.End})
			}
		}
	}
	return out, nil
}

// busyNow never stops a notification because of a problem.
func (h *Hub) busyNow(ctx context.Context, loc *time.Location) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	spans, err := h.busy(ctx, loc)
	if err != nil {
		slog.Warn("calendar", "error", err)
		return false
	}
	return core.BusyAt(spans, time.Now())
}

// busyFacts writes the busy times for an LLM, when the options permit it.
func (h *Hub) busyFacts(ctx context.Context, s *tuttiv1.Settings, loc *time.Location) (string, error) {
	if !s.Assistant.GetReadCalendar() {
		return "", nil
	}
	spans, err := h.busy(ctx, loc)
	if err != nil {
		return "", err
	}
	return "Your calendar in the next days:\n" + core.BusyText(spans, time.Now().In(loc), busyDays), nil
}

func protoCalendar(row db.Calendar, d calendarData) *tuttiv1.Calendar {
	out := &tuttiv1.Calendar{Id: row.ID, Name: row.Name, Host: row.Host}
	if d.err != nil {
		out.Error = d.err.Error()
	} else if d.skipped > 0 {
		out.Error = fmt.Sprintf("Tutti cannot read %d events of this calendar.", d.skipped)
	}
	return out
}

// ListCalendars implements the API.
func (h *Hub) ListCalendars(ctx context.Context, _ *tuttiv1.ListCalendarsRequest) (*tuttiv1.ListCalendarsResponse, error) {
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListCalendars(ctx, h.ownerID)
	res := &tuttiv1.ListCalendarsResponse{}
	for _, row := range rows {
		res.Calendars = append(res.Calendars, protoCalendar(row, h.loadCalendar(ctx, row, location(s))))
	}
	return res, err
}

// AddCalendar implements the API. It reads the calendar first, so that a wrong
// address gives an error immediately.
func (h *Hub) AddCalendar(ctx context.Context, r *tuttiv1.AddCalendarRequest) (*tuttiv1.AddCalendarResponse, error) {
	u, err := calendar.Clean(r.Url)
	if err != nil {
		return nil, invalid("%w", err)
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(r.Name)
	if name == "" {
		name = "Calendar"
	}
	row := db.Calendar{ID: newID(), Name: name, Host: u.Host, SealedUrl: h.secrets.Seal(u.String(), h.ownerID)}
	d := h.readCalendar(ctx, row, location(s))
	if d.err != nil {
		return nil, precondition("%w", d.err)
	}
	err = h.q.AddCalendar(ctx, db.AddCalendarParams{ID: row.ID, OwnerID: h.ownerID, Name: row.Name, Host: row.Host, SealedUrl: row.SealedUrl})
	if err == nil { // The memory keeps only a calendar that the database has.
		h.calendars.set(row.ID, d)
	}
	h.toolsChanged()
	return &tuttiv1.AddCalendarResponse{Calendar: protoCalendar(row, d)}, err
}

// DeleteCalendar implements the API.
func (h *Hub) DeleteCalendar(ctx context.Context, r *tuttiv1.DeleteCalendarRequest) (*tuttiv1.DeleteCalendarResponse, error) {
	n, err := h.q.DeleteCalendar(ctx, db.DeleteCalendarParams{OwnerID: h.ownerID, ID: r.CalendarId})
	if err == nil && n == 0 {
		err = found(pgx.ErrNoRows, "calendar")
	}
	if err == nil {
		h.calendars.forget(r.CalendarId)
	}
	h.toolsChanged()
	return &tuttiv1.DeleteCalendarResponse{}, err
}

// ListEvents implements the API.
func (h *Hub) ListEvents(ctx context.Context, r *tuttiv1.ListEventsRequest) (*tuttiv1.ListEventsResponse, error) {
	days := int(r.Days)
	if days == 0 {
		days = 7
	}
	if days < 0 || days > calendarDays {
		return nil, invalid("select 1 to %d days", calendarDays)
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListCalendars(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	res, now := &tuttiv1.ListEventsResponse{}, time.Now()
	for _, row := range rows {
		for _, e := range h.loadCalendar(ctx, row, location(s)).events {
			if e.End.After(now) && e.Start.Before(now.AddDate(0, 0, days)) {
				res.Events = append(res.Events, &tuttiv1.Event{
					Title: e.Title, Start: timestamppb.New(e.Start), End: timestamppb.New(e.End), Busy: e.Busy, AllDay: e.AllDay, CalendarId: row.ID,
				})
			}
		}
	}
	slices.SortStableFunc(res.Events, func(a, b *tuttiv1.Event) int { return a.Start.AsTime().Compare(b.Start.AsTime()) })
	return res, nil
}
