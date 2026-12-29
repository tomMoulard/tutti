// Package calendar reads a calendar in the iCal format from its address.
package calendar

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

// Event is one event, or one repetition of it.
type Event struct {
	Title      string
	Start, End time.Time
	AllDay     bool
	// Busy is false for an event that leaves the owner free.
	Busy bool
}

const maxSize = 20 << 20

// Clean returns the address for a request, and an error when it is not safe.
func Clean(address string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" {
		return nil, errors.New("this is not a web address")
	}
	if u.Scheme == "webcal" || u.Scheme == "webcals" {
		u.Scheme = "https"
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !near(u)) {
		return nil, errors.New("the address of a calendar must start with https")
	}
	return u, nil
}

// near tells if an address is on this computer or in the network of the home.
func near(u *url.URL) bool {
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || (ip != nil && (ip.IsLoopback() || ip.IsPrivate()))
}

// follow permits a redirect to an address that Clean accepts. Only an address
// that the user entered leads into the network of the home: a server on the
// internet must not send the hub there.
func follow(first *url.URL) func(*http.Request, []*http.Request) error {
	return func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if _, err := Clean(r.URL.String()); err != nil {
			return errors.New("it sends Tutti to an address that is not safe")
		}
		if near(r.URL) && !near(first) {
			return errors.New("it sends Tutti to the private network")
		}
		return nil
	}
}

// Read loads the events between two times. skipped is the number of events that
// Tutti cannot read. transport limits the places that the hub can reach, and nil
// permits all.
func Read(ctx context.Context, transport http.RoundTripper, address string, from, to time.Time) (events []Event, skipped int, err error) {
	u, err := Clean(address)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, 0, err
	}
	res, err := (&http.Client{Timeout: 20 * time.Second, Transport: transport, CheckRedirect: follow(u)}).Do(req)
	if err != nil {
		// The text of the error must not contain the secret address.
		var inner *url.Error
		if errors.As(err, &inner) {
			err = inner.Err
		}
		return nil, 0, fmt.Errorf("%s does not answer: %w", u.Host, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("%s answers %q: possibly the address changed", u.Host, res.Status)
	}
	return Parse(io.LimitReader(res.Body, maxSize), from, to)
}

// Parse reads the events between two times, the first one first. A day without
// a time zone is a day in the zone of from.
func Parse(r io.Reader, from, to time.Time) (events []Event, skipped int, err error) {
	cal, err := ical.NewDecoder(r).Decode()
	if err != nil {
		return nil, 0, errors.New("this address does not give a calendar")
	}
	loc := from.Location()
	// A change of one repetition is a separate event with the same UID.
	changed := map[string][]time.Time{}
	all := cal.Events()
	for _, e := range all {
		clean(e, loc)
		if p := e.Props.Get(ical.PropRecurrenceID); p != nil {
			if t, err := p.DateTime(loc); err == nil {
				id, _ := e.Props.Text(ical.PropUID)
				changed[id] = append(changed[id], t)
			}
		}
	}
	for _, e := range all {
		list, err := repeat(e, from, to, loc, changed)
		if err != nil {
			skipped++
			continue
		}
		events = append(events, list...)
	}
	slices.SortStableFunc(events, func(a, b Event) int { return a.Start.Compare(b.Start) })
	return events, skipped, nil
}

func repeat(e ical.Event, from, to time.Time, loc *time.Location, changed map[string][]time.Time) ([]Event, error) {
	if s, err := e.Status(); err == nil && s == ical.EventCancelled {
		return nil, nil
	}
	start, err := e.DateTimeStart(loc)
	if err != nil {
		return nil, err
	}
	if start.IsZero() {
		return nil, errors.New("the event has no start")
	}
	end, err := e.DateTimeEnd(loc)
	if err != nil {
		return nil, err
	}
	title, _ := e.Props.Text(ical.PropSummary)
	free, _ := e.Props.Text(ical.PropTransparency)
	base := Event{Title: title, AllDay: e.Props.Get(ical.PropDateTimeStart).ValueType() == ical.ValueDate, Busy: !strings.EqualFold(free, "TRANSPARENT")}
	length := end.Sub(start)
	starts := []time.Time{start}
	if e.Props.Get(ical.PropRecurrenceID) == nil && e.Props.Get(ical.PropRecurrenceRule) != nil {
		if rule := strings.ToUpper(e.Props.Get(ical.PropRecurrenceRule).Value); strings.Contains(rule, "SECONDLY") || strings.Contains(rule, "MINUTELY") {
			return nil, errors.New("the event repeats too often")
		}
		set, err := e.RecurrenceSet(start.Location())
		if err != nil {
			return nil, err
		}
		id, _ := e.Props.Text(ical.PropUID)
		starts = slices.DeleteFunc(set.Between(from.Add(-length), to, true), func(t time.Time) bool {
			return slices.ContainsFunc(changed[id], t.Equal)
		})
	}
	var out []Event
	for _, s := range starts {
		x := base
		x.Start, x.End = s.In(loc), s.Add(length).In(loc)
		if base.AllDay {
			// A day can have 23 or 25 hours.
			x.End = s.AddDate(0, 0, max(1, int(length.Hours()+12)/24)).In(loc)
		}
		if x.End.After(from) && x.Start.Before(to) {
			out = append(out, x)
		}
	}
	return out, nil
}

// clean changes what the library cannot read: the names that Microsoft gives to
// the time zones, and a list of dates in one line.
func clean(e ical.Event, loc *time.Location) {
	for name, props := range e.Props {
		var out []ical.Prop
		for _, p := range props {
			if zone := p.Params.Get(ical.ParamTimezoneID); zone != "" {
				p.Params.Set(ical.ParamTimezoneID, zoneName(zone, loc))
			}
			if name != ical.PropExceptionDates && name != ical.PropRecurrenceDates {
				out = append(out, p)
				continue
			}
			for v := range strings.SplitSeq(p.Value, ",") {
				one := p
				one.Value, _, _ = strings.Cut(v, "/")
				out = append(out, one)
			}
		}
		e.Props[name] = out
	}
}

func zoneName(name string, loc *time.Location) string {
	if known := windowsZones[name]; known != "" {
		return known
	}
	if _, err := time.LoadLocation(name); err == nil {
		return name
	}
	return loc.String()
}

var windowsZones = map[string]string{
	"Romance Standard Time": "Europe/Paris", "W. Europe Standard Time": "Europe/Berlin", "GMT Standard Time": "Europe/London",
	"Central Europe Standard Time": "Europe/Budapest", "Central European Standard Time": "Europe/Warsaw",
	"E. Europe Standard Time": "Europe/Chisinau", "FLE Standard Time": "Europe/Kiev", "GTB Standard Time": "Europe/Bucharest",
	"Turkey Standard Time": "Europe/Istanbul", "Russian Standard Time": "Europe/Moscow", "Greenwich Standard Time": "Atlantic/Reykjavik",
	"Morocco Standard Time": "Africa/Casablanca", "South Africa Standard Time": "Africa/Johannesburg", "Israel Standard Time": "Asia/Jerusalem",
	"Arabian Standard Time": "Asia/Dubai", "India Standard Time": "Asia/Kolkata", "SE Asia Standard Time": "Asia/Bangkok",
	"Singapore Standard Time": "Asia/Singapore", "China Standard Time": "Asia/Shanghai", "Tokyo Standard Time": "Asia/Tokyo",
	"Korea Standard Time": "Asia/Seoul", "AUS Eastern Standard Time": "Australia/Sydney", "New Zealand Standard Time": "Pacific/Auckland",
	"Eastern Standard Time": "America/New_York", "Central Standard Time": "America/Chicago", "Mountain Standard Time": "America/Denver",
	"US Mountain Standard Time": "America/Phoenix", "Pacific Standard Time": "America/Los_Angeles", "Atlantic Standard Time": "America/Halifax",
	"E. South America Standard Time": "America/Sao_Paulo", "Argentina Standard Time": "America/Argentina/Buenos_Aires",
	"SA Pacific Standard Time": "America/Bogota",
}
