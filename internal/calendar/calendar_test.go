package calendar

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const example = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:test
BEGIN:VEVENT
UID:standup
DTSTAMP:20260101T000000Z
SUMMARY:Standup
DTSTART;TZID=Romance Standard Time:20260601T093000
DTEND;TZID=Romance Standard Time:20260601T100000
RRULE:FREQ=WEEKLY;BYDAY=MO,WE
EXDATE;TZID=Romance Standard Time:20261228T093000,20270106T093000
END:VEVENT
BEGIN:VEVENT
UID:standup
DTSTAMP:20260101T000000Z
RECURRENCE-ID;TZID=Europe/Paris:20261230T093000
SUMMARY:Standup\, later
DTSTART:20261230T130000Z
DURATION:PT30M
END:VEVENT
BEGIN:VEVENT
UID:holiday
DTSTAMP:20260101T000000Z
SUMMARY:New Year
DTSTART;VALUE=DATE:20270101
TRANSP:TRANSPARENT
END:VEVENT
BEGIN:VEVENT
UID:off
DTSTAMP:20260101T000000Z
SUMMARY:Cancelled
STATUS:CANCELLED
DTSTART:20261229T130000Z
DTEND:20261229T140000Z
END:VEVENT
BEGIN:VEVENT
UID:bad
DTSTAMP:20260101T000000Z
SUMMARY:Bad
DTSTART:tomorrow
END:VEVENT
END:VCALENDAR
`

func TestParse(t *testing.T) {
	t.Parallel()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 12, 28, 0, 0, 0, 0, paris)
	text := strings.ReplaceAll(example, "\n", "\r\n")
	events, skipped, err := Parse(strings.NewReader(text), from, from.AddDate(0, 0, 14))
	if err != nil || skipped != 1 {
		t.Fatalf("skipped = %d, %v", skipped, err)
	}
	var got []string
	for _, e := range events {
		line := e.Start.Format("01-02 15:04") + " " + e.End.Format("15:04") + " " + e.Title
		if !e.Busy {
			line += " (free)"
		}
		got = append(got, line)
	}
	want := "12-30 14:00 14:30 Standup, later|01-01 00:00 00:00 New Year (free)|01-04 09:30 10:00 Standup"
	if s := strings.Join(got, "|"); s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
	if _, _, err := Parse(strings.NewReader("<html>login</html>"), from, from.AddDate(0, 0, 1)); err == nil {
		t.Error("a page is not a calendar")
	}
}

func TestProblemsInACalendar(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	text := "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:test\n"
	for i, event := range []string{
		"SUMMARY:No start", "DTSTART:20261228T100000Z\nDTEND:late",
		"DTSTART:20261228T100000Z\nRRULE:FREQ=SECONDLY", "DTSTART:20261228T100000Z\nRRULE:FREQ=NEVER",
		"DTSTART;TZID=My office:20261228T100000\nDURATION:PT1H\nSUMMARY:Good",
	} {
		text += fmt.Sprintf("BEGIN:VEVENT\nUID:%d\nDTSTAMP:20260101T000000Z\n%s\nEND:VEVENT\n", i, event)
	}
	text = strings.ReplaceAll(text+"END:VCALENDAR\n", "\n", "\r\n")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(text)) }))
	t.Cleanup(s.Close)
	events, skipped, err := Read(t.Context(), nil, s.URL, from, from.AddDate(0, 0, 1))
	if err != nil || skipped != 4 || len(events) != 1 || events[0].Start.Hour() != 10 {
		t.Errorf("events = %+v, skipped = %d, %v", events, skipped, err)
	}
	if _, _, err := Read(t.Context(), nil, "hello", from, from); err == nil {
		t.Error("a word is a calendar")
	}
}

func TestReadHidesTheSecretAddress(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.NotFoundHandler())
	address := s.URL + "/private-s3cret/basic.ics"
	_, _, err := Read(context.Background(), nil, address, time.Now(), time.Now())
	s.Close()
	_, _, closed := Read(context.Background(), nil, address, time.Now(), time.Now())
	for _, err := range []error{err, closed} {
		if err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("error = %v", err)
		}
	}
	for address, ok := range map[string]bool{
		"webcal://p01.example.com/x": true, "https://a.example/x": true, "http://localhost:80/x": true,
		"http://a.example/x": false, "file:///etc/passwd": false, "hello": false,
	} {
		if _, err := Clean(address); (err == nil) != ok {
			t.Errorf("Clean(%q) = %v", address, err)
		}
	}
}

// A server on the internet cannot send the hub to the network of the home, or
// to an address without HTTPS.
func TestReadFollowsSafeRedirectsOnly(t *testing.T) {
	t.Parallel()
	const empty = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:test\r\nEND:VCALENDAR\r\n"
	pages := http.NewServeMux()
	for path, to := range map[string]string{
		"/home": "http://192.168.0.1/s3cret", "/this-computer": "http://localhost/s3cret", "/plain": "http://example.com/s3cret",
		"/file": "file:///etc/passwd", "/circle": "/circle", "/good": "https://example.com/final",
	} {
		pages.Handle(path, http.RedirectHandler(to, http.StatusFound))
	}
	pages.HandleFunc("/final", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(empty)) })
	s := httptest.NewTLSServer(pages)
	t.Cleanup(s.Close)
	// Each name leads to the test server, and the test sees each connection.
	var dialed []string
	transport := s.Client().Transport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		dialed = append(dialed, address)
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	read := func(address string) error {
		_, _, err := Read(t.Context(), transport, address, time.Now(), time.Now())
		return err
	}
	for path, want := range map[string]string{
		"/home": "private network", "/this-computer": "private network", "/plain": "not safe", "/file": "not safe", "/circle": "too many redirects",
	} {
		if err := read("https://example.com" + path); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%s = %v", path, err)
		}
	}
	if err := read("https://example.com/good"); err != nil {
		t.Errorf("a redirect to a safe address = %v", err)
	}
	for _, address := range dialed {
		if address != "example.com:443" {
			t.Errorf("the hub connected to %s", address)
		}
	}

	// An address in the home can lead to a different one there.
	home := http.NewServeMux()
	home.Handle("/moved", http.RedirectHandler("/final", http.StatusFound))
	home.HandleFunc("/final", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(empty)) })
	h := httptest.NewServer(home)
	t.Cleanup(h.Close)
	if _, _, err := Read(t.Context(), nil, h.URL+"/moved", time.Now(), time.Now()); err != nil {
		t.Errorf("a redirect in the home = %v", err)
	}
}
