package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func poll(several bool, answers ...string) *MessageCard {
	return &MessageCard{Poll: &Poll{Question: "Which train?", Answers: answers, Several: several}}
}

func dinner(place string, allDay bool) *MessageCard {
	return &MessageCard{Event: &PlannedEvent{Name: "Dinner", Start: time.Date(2027, 1, 9, 19, 0, 0, 0, time.UTC), Place: place, AllDay: allDay}}
}

func TestMessageCardAsText(t *testing.T) {
	t.Parallel()
	contacts := &MessageCard{Contacts: []SharedContact{{Name: "Theo", Phones: []string{"+33600000001"}, Emails: []string{"theo@example.com"}}, {Name: "Noor"}}}
	for name, x := range map[string]struct {
		card              *MessageCard
		title, note, what string
	}{
		"a poll":         {poll(false, "08:46", "10:12"), "Poll: Which train?", "Which train?\n1. 08:46\n2. 10:12\nAnswer with a number.", "Which train?"},
		"several":        {poll(true, "a", "b"), "Poll: Which train?", "Which train?\n1. a\n2. b\nAnswer with one or more numbers.", "Which train?"},
		"an event":       {dinner("Lille", false), "Event: Dinner", "Dinner\nSaturday 9 January 2027, 19:00 UTC\nLille", "Dinner"},
		"without a time": {dinner("", true), "Event: Dinner", "Dinner\nSaturday 9 January 2027", "Dinner"},
		"contacts":       {contacts, "2 contacts", "Theo\n+33600000001\ntheo@example.com\nNoor", "Theo"},
		"a contact":      {&MessageCard{Contacts: contacts.Contacts[1:]}, "Contact: Noor", "Noor", "Noor"},
		"empty":          {&MessageCard{}, "Contact: ", "", ""},
	} {
		if x.card.Title() != x.title || x.card.Note() != x.note || x.card.Name() != x.what {
			t.Errorf("%s: %q, %q, %q", name, x.card.Title(), x.card.Note(), x.card.Name())
		}
	}
	var none *MessageCard
	if none.Title() != "" || none.Name() != "" || none.In(time.UTC) != nil {
		t.Error("no card has a title")
	}
}

func TestEventInTimeZone(t *testing.T) {
	t.Parallel()
	zone := time.FixedZone("CET", 3600)
	if got := dinner("", false).In(zone).Note(); !strings.Contains(got, "20:00 CET") {
		t.Error(got)
	}
	if got := dinner("", true).In(zone); got.Event.Start.Hour() != 19 {
		t.Error("a day without a time moved")
	}
}

func TestMessageCardProblem(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 301)
	for name, c := range map[string]*MessageCard{
		"nothing": {}, "contacts": {Contacts: []SharedContact{{Name: "Theo"}}}, "one answer": poll(false, "a"), "the same answers": poll(false, "a", "a"),
		"an empty answer": poll(false, "a", " "), "a long answer": poll(false, "a", long), "many answers": poll(false, strings.Split("abcdefghijklm", "")...),
		"no question": {Poll: &Poll{Answers: []string{"a", "b"}}}, "no name": {Event: &PlannedEvent{Start: time.Now()}}, "no date": {Event: &PlannedEvent{Name: "x"}},
		"a long place": dinner(long, false),
	} {
		if c.Problem() == "" {
			t.Errorf("%s is good", name)
		}
	}
	for _, c := range []*MessageCard{poll(false, "a", "b"), dinner("Lille", false)} {
		if p := c.Problem(); p != "" {
			t.Error(p)
		}
	}
}

func TestMessageCardAccepts(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		card    *MessageCard
		choices []int
		want    bool
	}{
		{poll(false, "a", "b"), nil, true},
		{poll(false, "a", "b"), []int{1}, true},
		{poll(false, "a", "b"), []int{0, 1}, false},
		{poll(true, "a", "b"), []int{1, 0}, true},
		{poll(true, "a", "b"), []int{1, 1}, false},
		{poll(false, "a", "b"), []int{2}, false},
		{poll(false, "a", "b"), []int{-1}, false},
		{dinner("", false), []int{NotGoing}, true},
		{dinner("", false), []int{Going, MaybeGoing}, false},
		{&MessageCard{Contacts: []SharedContact{{}}}, nil, false},
	} {
		if got := x.card.Accepts(x.choices); got != x.want {
			t.Errorf("%s %v = %v", x.card.Title(), x.choices, got)
		}
	}
}

func TestReadAnswer(t *testing.T) {
	t.Parallel()
	one, several := *poll(false, "a", "b", "c").Poll, *poll(true, "a", "b", "c").Poll
	for _, x := range []struct {
		poll Poll
		text string
		want []int
	}{
		{one, "2", []int{1}},
		{one, " 3. ", []int{2}},
		{one, "1 2", nil},
		{one, "4", nil},
		{one, "0", nil},
		{one, "2 people", nil},
		{one, "", nil},
		{one, "10:12", nil},
		{several, "1, 3", []int{0, 2}},
		{several, "1 & 2", []int{0, 1}},
		{several, "1 1", nil},
	} {
		got, ok := x.poll.ReadAnswer(x.text)
		if ok != (x.want != nil) || ok && !slices.Equal(got, x.want) {
			t.Errorf("%q = %v, %v", x.text, got, ok)
		}
	}
}

func TestLinksNote(t *testing.T) {
	t.Parallel()
	if got := LinksNote("Look", []string{"a.pdf", "b.png"}, []string{"L1", "L2"}, 7); got != "Look\na.pdf: L1\nb.png: L2\nThe links work for 7 days." {
		t.Error(got)
	}
	if got := LinksNote("", []string{"a.pdf"}, []string{"L1"}, 7); got != "a.pdf: L1\nThe link works for 7 days." {
		t.Error(got)
	}
}

func TestReadContact(t *testing.T) {
	t.Parallel()
	got := ReadContact("BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Bob\\, the\r\n  builder\r\nitem1.TEL;waid=33600000001:+33 6 00 00 00 01\r\nTEL:tel:+33600000002\r\nEMAIL;TYPE=home:bob@example.com\r\nNOTE:\r\nEND:VCARD\r\n", "B")
	if got.Name != "Bob, the builder" || !slices.Equal(got.Phones, []string{"+33 6 00 00 00 01", "+33600000002"}) || !slices.Equal(got.Emails, []string{"bob@example.com"}) {
		t.Errorf("%+v", got)
	}
	if got := ReadContact("", "B"); got.Name != "B" || got.Phones != nil {
		t.Errorf("%+v", got)
	}
}
