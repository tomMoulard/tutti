package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseSearch(t *testing.T) {
	now := time.Date(2027, 1, 6, 1, 30, 0, 0, time.FixedZone("Paris", 3600)) // A Wednesday, and still Tuesday in UTC.
	parse := func(query string) Search { return ParseSearch(query, now) }
	got := parse("lease 100% network:email,slack from:In has:file http://x")
	if !slices.Equal(got.Words, []string{"lease", "100%", "http://x"}) || !slices.Equal(got.Networks, []string{"email", "slack"}) ||
		got.From != "in" || !got.HasFile || got.FromMe {
		t.Errorf("search = %+v", got)
	}
	if p := got.Patterns(); p[1] != `%100\%%` {
		t.Errorf("patterns = %v", p)
	}
	// The index of the text takes the longest word, and needs three characters.
	if p := got.IndexPattern(); p != `%http://x%` {
		t.Errorf("index pattern = %s", p)
	}
	if p := parse("ab 10% é_").IndexPattern() + parse("from:me").IndexPattern(); p != `%10\%%` {
		t.Errorf("index pattern of short words = %q", p)
	}
	if s := parse("from:me"); !s.FromMe || s.From != "" || s.Empty() {
		t.Errorf("from me = %+v", s)
	}
	if s := parse("network:nothing"); len(s.Words) != 1 {
		t.Errorf("unknown network = %+v", s)
	}
	if !parse("  ").Empty() {
		t.Error("spaces are not a question")
	}
	if p := parse("Inès from:éva"); p.Patterns()[0] != "%Ines%" || p.FromPattern() != "eva%" {
		t.Errorf("the accents stay: %v, %s", p.Patterns(), p.FromPattern())
	}
	for value, want := range map[string]string{
		"today": "2027-01-06", "yesterday": "2027-01-05", "Wednesday": "2027-01-06", "thu": "2026-12-31", "monday": "2027-01-04",
		"2026": "2026-01-01", "2026-03": "2026-03-01", "2026-03-31": "2026-03-31",
	} {
		s := parse("since:" + value)
		if got := s.Since.Format(time.DateOnly); got != want || !s.Since.Equal(s.Since.Truncate(time.Hour)) || s.Since.Location() != now.Location() || s.Empty() || len(s.Words) != 0 {
			t.Errorf("since:%s = %+v, want %s", value, s, want)
		}
	}
	for _, word := range []string{"since:", "since:never", "since:2026-13", "since"} {
		if s := parse(word); len(s.Words) != 1 || !s.Since.IsZero() {
			t.Errorf("%s = %+v", word, s)
		}
	}
}

func TestSectionOf(t *testing.T) {
	sections := []Section{{ID: "work", Networks: []string{"slack", "teams"}}, {ID: "mail", Networks: []string{"email"}}}
	for want, networks := range map[string][]string{"work": {"email", "slack"}, "mail": {"email"}, "": {"sms"}} {
		if got := SectionOf(sections, networks); got != want {
			t.Errorf("%v = %q, want %q", networks, got, want)
		}
	}
}

func TestNotifiedAt(t *testing.T) {
	now := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct{ sentAt, want time.Time }{
		"no message":              {time.Time{}, now},
		"a message from before":   {now.Add(-time.Minute), now},
		"a network that is ahead": {now.Add(time.Second), now.Add(time.Second)},
	} {
		if got := NotifiedAt(now, c.sentAt); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestNotify(t *testing.T) {
	monday := time.Date(2027, 1, 4, 23, 0, 0, 0, time.UTC)
	saturday := time.Date(2027, 1, 9, 12, 0, 0, 0, time.UTC)
	all, none := Way{true, true, true, true}, Way{}
	night := Quiet{22 * 60, 7 * 60}
	for name, c := range map[string]struct {
		news News
		at   time.Time
		want Way
	}{
		"person":            {News{Kind: NewsPerson}, monday, all},
		"team is silent":    {News{Kind: NewsTeam}, monday, none},
		"changed way":       {News{Kind: NewsTeam, Ways: map[NewsKind]Way{NewsTeam: {Banner: true}}}, monday, Way{Banner: true}},
		"quiet hours":       {News{Kind: NewsPerson, Quiet: night}, monday, none},
		"always":            {News{Kind: NewsPerson, Quiet: night, Always: true}, monday, all},
		"muted":             {News{Kind: NewsPerson, Muted: true, Always: true}, monday, none},
		"mention in muted":  {News{Kind: NewsMention, Muted: true, Named: true}, monday, all},
		"thread in muted":   {News{Kind: NewsMention, Muted: true}, monday, none},
		"muted at night":    {News{Kind: NewsMention, Muted: true, Named: true, Quiet: night}, monday, none},
		"word wins":         {News{Kind: NewsTeam, Muted: true, Quiet: night, Body: "URGENT: call", Words: []WordRule{{Words: []string{"asap", "urgent"}}}}, monday, all},
		"word of a network": {News{Kind: NewsTeam, Network: "slack", Body: "urgent", Words: []WordRule{{Words: []string{"urgent"}, Networks: []string{"slack"}, Until: monday.Add(time.Hour)}}}, monday, all},
		"other network":     {News{Kind: NewsTeam, Network: "sms", Body: "urgent", Words: []WordRule{{Words: []string{"urgent"}, Networks: []string{"slack"}}}}, monday, none},
		"old word":          {News{Kind: NewsTeam, Body: "urgent", Words: []WordRule{{Words: []string{"urgent"}, Until: monday}}}, monday, none},
		"workflow":          {News{Kind: NewsWorkflow}, monday, Way{Banner: true}},
		"failed":            {News{Kind: NewsFailed, Muted: true}, monday, Way{Banner: true, Sound: true, Phone: true}},
		"assistant":         {News{Kind: NewsAssistant}, monday, Way{Banner: true, Phone: true}},
		"pause wins":        {News{Kind: NewsPerson, PausedUntil: monday.Add(time.Hour), Body: "urgent", Words: []WordRule{{Words: []string{"urgent"}}}}, monday, none},
		"work on a weekend": {News{Kind: NewsPerson, Work: true, WorkWeekend: true}, saturday, none},
		"out of hours":      {News{Kind: NewsPerson, OutOfHours: true}, saturday, none},
		"friend, weekend":   {News{Kind: NewsPerson, WorkWeekend: true}, saturday, all},
		"section, weekend":  {News{Kind: NewsPerson, QuietSection: true}, saturday, none},
		"section, night":    {News{Kind: NewsPerson, QuietSection: true}, monday, none},
		"section, day":      {News{Kind: NewsPerson, QuietSection: true}, monday.Add(-11 * time.Hour), all},
		"section, always":   {News{Kind: NewsPerson, QuietSection: true, Always: true}, saturday, all},
		"VIP in a team":     {News{Kind: NewsTeam, VIP: true}, monday, all},
		"VIP in quiet":      {News{Kind: NewsPerson, VIP: true, Quiet: night, Muted: true}, monday, all},
		"VIP waits":         {News{Kind: NewsPerson, VIP: true, QuietVIP: true, Quiet: night}, monday, none},
		"VIP by day":        {News{Kind: NewsPerson, VIP: true, QuietVIP: true, Quiet: night}, monday.Add(-11 * time.Hour), all},
		"VIP, always":       {News{Kind: NewsPerson, VIP: true, QuietVIP: true, Quiet: night, Always: true}, monday, all},
		"way of a VIP":      {News{Kind: NewsPerson, VIP: true, Ways: map[NewsKind]Way{NewsVIP: {Phone: true}}}, monday, Way{Phone: true}},
		"VIP in a pause":    {News{Kind: NewsPerson, VIP: true, PausedUntil: monday.Add(time.Hour)}, monday, none},
		"failed at night":   {News{Kind: NewsFailed, Quiet: night}, monday, DefaultWay(NewsFailed)},
	} {
		if got := Notify(c.news, c.at); got != c.want {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}

func TestQuiet(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2027, 1, 4, h, 30, 0, 0, time.UTC) }
	if q := (Quiet{22 * 60, 7 * 60}); !q.Contains(at(23)) || !q.Contains(at(3)) || q.Contains(at(12)) {
		t.Error("night")
	}
	if (Quiet{}).Contains(at(0)) {
		t.Error("no quiet hours")
	}
}

func TestMentions(t *testing.T) {
	for _, c := range []struct {
		text, owner string
		want        bool
	}{
		{"Tom, can you come?", "Tom Moulard", true},
		{"ask @tom", "Tom", true},
		{"the tomato", "Tom", false},
		{"tell me", "Me", false},
		{"hey @me!", "Me", true},
		{"été tom", "Tom", true},
	} {
		if got := Mentions(c.text, c.owner); got != c.want {
			t.Errorf("Mentions(%q, %q) = %v", c.text, c.owner, got)
		}
	}
}

func TestAssistantLevel(t *testing.T) {
	for _, c := range []struct{ settings, network, chat, want Level }{
		{Inherit, Inherit, Inherit, LevelOff},
		{LevelDraft, Inherit, Inherit, LevelDraft},
		{LevelDraft, LevelAsk, Inherit, LevelAsk},
		{LevelDraft, LevelAsk, LevelOff, LevelOff},
		{Inherit, Inherit, LevelAlone, LevelAlone},
		{LevelOff, LevelAsk, LevelAlone, LevelOff},
	} {
		if got := AssistantLevel(c.settings, c.network, c.chat); got != c.want {
			t.Errorf("%+v = %v", c, got)
		}
	}
}

func TestSensitive(t *testing.T) {
	for text, want := range map[string]bool{
		"The door code is ready": true, "It is 4821": true, "I will pay you": true, "20 € please": true,
		"See you at 18:00": false, "On 2027-01-05": false, "Can you decode it?": false, "Yes, I come": false,
	} {
		if got := Sensitive(text); got != want {
			t.Errorf("Sensitive(%q) = %v", text, got)
		}
	}
}

func TestBodies(t *testing.T) {
	if got := QuoteBody("Can you come?\nPlease", "yes"); got != "> Can you come?...\nyes" {
		t.Errorf("quote = %q", got)
	}
	if got := QuoteBody("", "yes"); got != "yes" {
		t.Errorf("quote of a file = %q", got)
	}
	if got := ForwardBody("Ines", "hello"); got != "Forwarded from Ines:\nhello" {
		t.Errorf("forward = %q", got)
	}
	if got := FilesNote("", []string{"a.pdf"}); got != "[File: a.pdf]" {
		t.Errorf("files = %q", got)
	}
	if !IsYes(" **Yes**, it is") || IsYes("No") {
		t.Error("yes and no")
	}
}

func TestWindowWait(t *testing.T) {
	w := Window{StartMinute: 8 * 60, EndMinute: 20 * 60, Location: time.UTC}
	at := func(h int) time.Time { return time.Date(2027, 1, 4, h, 0, 0, 0, time.UTC) }
	for h, want := range map[int]time.Duration{6: 2 * time.Hour, 12: 0, 21: 11 * time.Hour} {
		if got := w.Wait(at(h)); got != want {
			t.Errorf("at %d: %v", h, got)
		}
	}
}

func TestTranslateInto(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		automatic                   bool
		setting, chat, device, want string
	}{
		{false, "German", "", "French", ""},
		{true, "", "", "French", "English"},
		{true, "German", "", "French", "German"},
		{true, DeviceLanguage, "", "French", "French"},
		{true, DeviceLanguage, "", "", "English"},
		{true, "German", NoTranslation, "", ""},
		{true, "German", "Dutch", "", "Dutch"},
		{false, "", "Dutch", "", "Dutch"},
	} {
		if got := TranslateInto(c.automatic, c.setting, c.chat, c.device, []string{"English", "Italian"}); got != c.want {
			t.Errorf("TranslateInto(%+v) = %q", c, got)
		}
	}
}

func TestCanTranslate(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"bonjour": true, "好": true, "see https://example.com": true,
		"": false, "👍 !": false, "https://example.com/a": false, "@alice 12:30": false, "k": false,
		strings.Repeat("mot ", 1001): false,
	} {
		if got := CanTranslate(text); got != want {
			t.Errorf("CanTranslate(%.30q) = %v", text, got)
		}
	}
}

func TestNextAt(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	at := func(day, hour int) time.Time { return time.Date(2027, 3, day, hour, 0, 0, 0, paris) }
	times := []int32{18 * 60, 8 * 60}
	for name, c := range map[string]struct {
		times     []int32
		now, want time.Time
	}{
		"none":     {nil, at(1, 7), time.Time{}},
		"morning":  {times, at(1, 7), at(1, 8)},
		"now":      {times, at(1, 8), at(1, 18)},
		"tomorrow": {times, at(1, 19), at(2, 8)},
		// The clock changes in this night, and 08:00 stays 08:00.
		"summer": {times, at(27, 19), at(28, 8)},
	} {
		if got := NextAt(c.times, c.now); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if got := CountNames([]string{"Bob", "Alice", "Bob"}); got != "Bob (2), Alice" {
		t.Errorf("names = %q", got)
	}
}
