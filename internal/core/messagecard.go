package core

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MessageCard is what a message shows in place of a text: one of a poll, an event, and
// the contacts that a person shared.
type MessageCard struct {
	Poll     *Poll           `json:"poll,omitempty"`
	Event    *PlannedEvent   `json:"event,omitempty"`
	Contacts []SharedContact `json:"contacts,omitempty"`
	Counted  *Counted        `json:"counted,omitempty"`
}

// Counted is what a network counts without the names of all the people.
type Counted struct {
	Choices []int `json:"choices"`
	People  int   `json:"people"`
}

// Poll is a question with its possible answers.
type Poll struct {
	Question string   `json:"question"`
	Answers  []string `json:"answers"`
	// Several permits more than one answer of a person.
	Several bool `json:"several,omitempty"`
}

// PlannedEvent is an event that a person invites to.
type PlannedEvent struct {
	Name  string    `json:"name"`
	Start time.Time `json:"start"`
	// AllDay tells that the event has no time. Start is then midnight in UTC.
	AllDay bool   `json:"all_day,omitempty"`
	Place  string `json:"place,omitempty"` // An address or a link.
}

// SharedContact is a person in the address book of the sender.
type SharedContact struct {
	Name   string   `json:"name"`
	Phones []string `json:"phones,omitempty"`
	Emails []string `json:"emails,omitempty"`
}

// The choices of an event.
const (
	Going = iota
	MaybeGoing
	NotGoing
	eventChoices
)

const (
	minAnswers = 2
	// MaxAnswers is the most answers of a poll in Tutti.
	MaxAnswers  = 12
	maxQuestion = 200
	maxAnswer   = 100
	maxDetail   = 300
)

// Name is the question, the name of the event, or the name of the first contact.
func (c *MessageCard) Name() string {
	switch {
	case c == nil:
		return ""
	case c.Poll != nil:
		return c.Poll.Question
	case c.Event != nil:
		return c.Event.Name
	case len(c.Contacts) > 0:
		return c.Contacts[0].Name
	}
	return ""
}

// Title is one line for a list of chats and for a notification.
func (c *MessageCard) Title() string {
	switch {
	case c == nil:
		return ""
	case c.Poll != nil:
		return "Poll: " + c.Name()
	case c.Event != nil:
		return "Event: " + c.Name()
	case len(c.Contacts) > 1:
		return fmt.Sprintf("%d contacts", len(c.Contacts))
	}
	return "Contact: " + c.Name()
}

// Brief is the card for a model. It has no place, no number, and no address.
func (c *MessageCard) Brief(loc *time.Location) string {
	switch {
	case c.Poll != nil:
		return c.Title() + " (" + strings.Join(c.Poll.Answers, " / ") + ")"
	case c.Event != nil:
		e := *c.In(loc).Event
		e.Place = ""
		return "Event: " + strings.ReplaceAll(e.note(), "\n", ", ")
	}
	return c.Title()
}

// Choices is the number of the answers that a person can select from.
func (c *MessageCard) Choices() int {
	switch {
	case c.Poll != nil:
		return len(c.Poll.Answers)
	case c.Event != nil:
		return eventChoices
	}
	return 0
}

// Accepts tells if a person can answer with these choices. No choice takes an
// answer back.
func (c *MessageCard) Accepts(choices []int) bool {
	several := c.Poll != nil && c.Poll.Several
	if len(choices) > 1 && !several {
		return false
	}
	for i, choice := range choices {
		if choice < 0 || choice >= c.Choices() || slices.Contains(choices[:i], choice) {
			return false
		}
	}
	return c.Choices() > 0
}

// Problem tells why the user cannot send a poll or an event. It is empty for a
// good one.
func (c *MessageCard) Problem() string {
	isText := func(s string, limit int) bool { return strings.TrimSpace(s) != "" && len([]rune(s)) <= limit }
	switch {
	case c.Poll != nil:
		p := c.Poll
		if !isText(p.Question, maxQuestion) {
			return fmt.Sprintf("a poll needs a question of %d letters at most", maxQuestion)
		}
		if len(p.Answers) < minAnswers || len(p.Answers) > MaxAnswers {
			return fmt.Sprintf("a poll has %d to %d answers", minAnswers, MaxAnswers)
		}
		for i, a := range p.Answers {
			if !isText(a, maxAnswer) || slices.Contains(p.Answers[:i], a) {
				return fmt.Sprintf("each answer of a poll is different, and has %d letters at most", maxAnswer)
			}
		}
		return ""
	case c.Event != nil:
		if !isText(c.Event.Name, maxDetail) || c.Event.Start.IsZero() {
			return "an event needs a name and a date"
		}
		if len(c.Event.Place) > maxDetail {
			return "the place of the event is too long"
		}
		return ""
	}
	return "send a poll or an event"
}

// In returns the card with the time of its event in a time zone.
func (c *MessageCard) In(loc *time.Location) *MessageCard {
	if c == nil || c.Event == nil || c.Event.AllDay {
		return c
	}
	e := *c.Event
	e.Start = e.Start.In(loc)
	return &MessageCard{Event: &e}
}

// Note is the card as text, for a network that does not show it.
func (c *MessageCard) Note() string {
	switch {
	case c.Poll != nil:
		return c.Poll.note()
	case c.Event != nil:
		return c.Event.note()
	}
	var lines []string
	for _, x := range c.Contacts {
		lines = append(lines, slices.Concat([]string{x.Name}, x.Phones, x.Emails)...)
	}
	return strings.Join(lines, "\n")
}

func (p Poll) note() string {
	lines := []string{p.Question}
	for i, a := range p.Answers {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, a))
	}
	how := "Answer with a number."
	if p.Several {
		how = "Answer with one or more numbers."
	}
	return strings.Join(append(lines, how), "\n")
}

func (e PlannedEvent) note() string {
	when := "Monday 2 January 2006, 15:04 MST"
	if e.AllDay {
		when = "Monday 2 January 2006"
	}
	lines := []string{e.Name, e.Start.Format(when)}
	if e.Place != "" {
		lines = append(lines, e.Place)
	}
	return strings.Join(lines, "\n")
}

var numbersOnly = regexp.MustCompile(`^\s*\d{1,2}(?:\s*[\s,;+&]\s*\d{1,2})*\s*\.?\s*$`)

// HasOnlyNumbers tells if a text can be the answer to a poll.
func HasOnlyNumbers(text string) bool { return numbersOnly.MatchString(text) }

// ReadAnswer finds the answer to a poll in a text that has only numbers.
func (p Poll) ReadAnswer(text string) ([]int, bool) {
	if !HasOnlyNumbers(text) {
		return nil, false
	}
	var choices []int
	for _, field := range strings.FieldsFunc(text, func(r rune) bool { return r < '0' || r > '9' }) {
		n, _ := strconv.Atoi(field) // The pattern has only digits.
		choices = append(choices, n-1)
	}
	return choices, (&MessageCard{Poll: &p}).Accepts(choices)
}

// LinksNote adds the links of files to a text, for a network that cannot carry
// the files.
func LinksNote(body string, files, links []string, days int) string {
	lines := []string{body}
	for i, name := range files {
		lines = append(lines, name+": "+links[i])
	}
	what := "The link works"
	if len(files) > 1 {
		what = "The links work"
	}
	lines = append(lines, fmt.Sprintf("%s for %d days.", what, days))
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// ReadContact reads the parts of a vCard that Tutti shows. name is for a vCard
// without a name.
func ReadContact(vcard, name string) SharedContact {
	c := SharedContact{Name: name}
	unfolded := strings.NewReplacer("\r\n ", "", "\n ", "", "\r\n\t", "", "\n\t", "", "\r", "").Replace(vcard)
	for line := range strings.Lines(unfolded) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		value = strings.NewReplacer(`\,`, ",", `\;`, ";", `\\`, `\`).Replace(value)
		key, _, _ = strings.Cut(strings.ToUpper(key), ";")
		if _, field, grouped := strings.Cut(key, "."); grouped { // For example "item1.TEL".
			key = field
		}
		switch {
		case value == "":
		case key == "FN":
			c.Name = value
		case key == "TEL":
			c.Phones = append(c.Phones, strings.TrimPrefix(value, "tel:"))
		case key == "EMAIL":
			c.Emails = append(c.Emails, value)
		}
	}
	return c
}
