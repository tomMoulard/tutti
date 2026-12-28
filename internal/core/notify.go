package core

import (
	"strings"
	"time"
	"unicode"
)

// NewsKind is the reason of a notification.
type NewsKind string

// The kinds of a notification. The names are keys in the settings.
const (
	NewsPerson    NewsKind = "person"
	NewsTeam      NewsKind = "team"
	NewsMention   NewsKind = "mention"
	NewsReaction  NewsKind = "reaction"
	NewsFailed    NewsKind = "failed"
	NewsAssistant NewsKind = "assistant"
	NewsCall      NewsKind = "call"
	NewsReminder  NewsKind = "reminder"
)

// NewsKinds lists all the kinds in the order of the settings.
var NewsKinds = []NewsKind{NewsPerson, NewsTeam, NewsMention, NewsReaction, NewsFailed, NewsAssistant, NewsCall, NewsReminder}

// Way is how a notification appears.
type Way struct{ Banner, Sound bool }

// DefaultWay is the way of a kind that the user did not change.
func DefaultWay(k NewsKind) Way {
	switch k {
	case NewsPerson, NewsMention, NewsFailed, NewsCall, NewsReminder:
		return Way{Banner: true, Sound: true}
	case NewsAssistant:
		return Way{Banner: true}
	default:
		return Way{}
	}
}

// Quiet is a part of the day without notifications, in minutes after midnight.
// The end can be on the next day.
type Quiet struct{ Start, End int }

// Contains tells if a time is in the quiet hours. Equal values mean never.
func (q Quiet) Contains(t time.Time) bool {
	m := t.Hour()*60 + t.Minute()
	if q.Start <= q.End {
		return m >= q.Start && m < q.End
	}
	return m >= q.Start || m < q.End
}

// Night is the time when a quiet section is silent.
var Night = Quiet{Start: 22 * 60, End: 7 * 60}

// News is something that happened, with the options that apply to it.
type News struct {
	Kind NewsKind
	Body string
	// Work is true for a network of a company.
	Work   bool
	Muted  bool
	Always bool // The user always wants the notifications of this chat.

	Ways        map[NewsKind]Way
	PausedUntil time.Time
	Quiet       Quiet
	Busy        bool // The calendar says so, and the user wants no notification then.
	WorkWeekend bool // No notification from work on a weekend.
	// QuietSection is true when the section of the chat is silent at night and
	// on weekends.
	QuietSection bool
	Words        []string
}

// Notify tells how a notification appears at a time. The location of now is
// the time zone of the user.
func Notify(n News, now time.Time) Way {
	way, changed := n.Ways[n.Kind]
	if !changed {
		way = DefaultWay(n.Kind)
	}
	if now.Before(n.PausedUntil) {
		return Way{}
	}
	if n.Kind == NewsFailed {
		return way // The user wrote the message, so the user is awake.
	}
	for _, w := range n.Words {
		if HasWord(n.Body, w) {
			return Way{Banner: true, Sound: true}
		}
	}
	if n.Muted {
		return Way{}
	}
	if n.Always {
		return Way{Banner: true, Sound: true}
	}
	weekend := now.Weekday() == time.Saturday || now.Weekday() == time.Sunday
	if n.Busy || n.Quiet.Contains(now) || (n.WorkWeekend && n.Work && weekend) ||
		(n.QuietSection && (weekend || Night.Contains(now))) {
		return Way{}
	}
	return way
}

// HasWord tells if a text contains a complete word or a complete phrase.
func HasWord(text, word string) bool {
	text, word = strings.ToLower(text), strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return false
	}
	isPart := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		before := strings.LastIndexFunc(text[:start], func(rune) bool { return true })
		okBefore := before < 0 || !isPart([]rune(text[before:start])[0])
		okAfter := end == len(text) || !isPart([]rune(text[end:])[0])
		if okBefore && okAfter {
			return true
		}
		from = end
	}
}

// Mentions tells if a text names the owner. A name of two letters or fewer,
// such as "Me", needs an "@".
func Mentions(text, owner string) bool {
	first, _, _ := strings.Cut(strings.TrimSpace(owner), " ")
	if first == "" {
		return false
	}
	if HasWord(text, "@"+first) {
		return true
	}
	return len([]rune(first)) > 2 && HasWord(text, first)
}
