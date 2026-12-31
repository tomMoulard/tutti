package core

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

// NewsKind is the reason of a notification.
type NewsKind string

// The kinds of a notification. The names are keys in the settings.
const (
	NewsVIP       NewsKind = "vip"
	NewsPerson    NewsKind = "person"
	NewsTeam      NewsKind = "team"
	NewsMention   NewsKind = "mention"
	NewsReaction  NewsKind = "reaction"
	NewsFailed    NewsKind = "failed"
	NewsAssistant NewsKind = "assistant"
	NewsWorkflow  NewsKind = "workflow"
	NewsCall      NewsKind = "call"
	NewsReminder  NewsKind = "reminder"
)

// NewsKinds lists all the kinds in the order of the settings.
var NewsKinds = []NewsKind{NewsVIP, NewsPerson, NewsTeam, NewsMention, NewsReaction, NewsFailed, NewsAssistant, NewsWorkflow, NewsCall, NewsReminder}

// Way is how a notification appears. A phone uses Phone in place of Banner.
type Way struct{ Banner, Sound, Phone, Watch bool }

var loud = Way{Banner: true, Sound: true, Phone: true, Watch: true}

// DefaultWay is the way of a kind that the user did not change.
func DefaultWay(k NewsKind) Way {
	switch k {
	case NewsVIP, NewsPerson, NewsMention, NewsCall, NewsReminder:
		return loud
	case NewsFailed:
		return Way{Banner: true, Sound: true, Phone: true}
	case NewsAssistant:
		return Way{Banner: true, Phone: true}
	case NewsWorkflow:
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

// WordRule holds words that always tell the user. No network means all of them,
// and a zero time means always.
type WordRule struct {
	Words, Networks []string
	Until           time.Time
}

func (r WordRule) matches(n News, now time.Time) bool {
	return (r.Until.IsZero() || now.Before(r.Until)) &&
		(len(r.Networks) == 0 || slices.Contains(r.Networks, n.Network)) &&
		slices.ContainsFunc(r.Words, func(w string) bool { return HasWord(n.Body, w) })
}

// News is something that happened, with the options that apply to it.
type News struct {
	Kind    NewsKind
	Network string
	Body    string
	// Work is true for a network of a company.
	Work  bool
	Muted bool
	// Named is true when the message names the user, or answers the user. A
	// muted chat still tells it.
	Named  bool
	Always bool // The user always wants the notifications of this chat.
	VIP    bool // A VIP wrote the message.
	// QuietVIP is true when a VIP does not tell the user in the quiet hours.
	QuietVIP bool

	Ways        map[NewsKind]Way
	PausedUntil time.Time
	Quiet       Quiet
	Busy        bool // The calendar says so, and the user wants no notification then.
	WorkWeekend bool // No notification from work on a weekend.
	OutOfHours  bool // The space of the chat is outside its hours.
	// QuietSection is true when the section of the chat is silent at night and
	// on weekends.
	QuietSection bool
	Words        []WordRule
}

// NotifiedAt is the time that a notification covers. The clock of a network can
// be ahead of the hub, and the message of the notification is always a part of it.
func NotifiedAt(now, sentAt time.Time) time.Time {
	if sentAt.After(now) {
		return sentAt
	}
	return now
}

func (n News) way(k NewsKind) Way {
	if way, changed := n.Ways[k]; changed {
		return way
	}
	return DefaultWay(k)
}

// isQuiet tells if a time is in one of the quiet hours of the news.
func (n News) isQuiet(now time.Time) bool {
	weekend := now.Weekday() == time.Saturday || now.Weekday() == time.Sunday
	return n.Busy || n.OutOfHours || n.Quiet.Contains(now) || (n.WorkWeekend && n.Work && weekend) ||
		(n.QuietSection && (weekend || Night.Contains(now)))
}

// Notify tells how a notification appears at a time. The location of now is
// the time zone of the user.
func Notify(n News, now time.Time) Way {
	if now.Before(n.PausedUntil) {
		return Way{}
	}
	if n.Kind == NewsFailed {
		return n.way(n.Kind) // The user wrote the message, so the user is awake.
	}
	for _, w := range n.Words {
		if w.matches(n, now) {
			return loud
		}
	}
	quiet := n.isQuiet(now)
	if n.VIP && (!quiet || !n.QuietVIP) {
		return n.way(NewsVIP)
	}
	if n.Muted && (n.Kind != NewsMention || !n.Named) {
		return Way{}
	}
	if n.Always {
		return loud
	}
	if quiet {
		return Way{}
	}
	return n.way(n.Kind)
}

// NextAt returns the first of some times of a day after now. The times are
// minutes after midnight, in the location of now. No time gives a zero time.
func NextAt(minutes []int32, now time.Time) (next time.Time) {
	y, m, d := now.Date()
	for _, minute := range minutes {
		at := time.Date(y, m, d, 0, int(minute), 0, 0, now.Location())
		if !at.After(now) {
			at = time.Date(y, m, d+1, 0, int(minute), 0, 0, now.Location())
		}
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	return next
}

// CountNames writes names with the number of times that each one is in the list,
// such as "Alice (2), Bob". The order is that of the first time.
func CountNames(names []string) string {
	count, out := map[string]int{}, []string{}
	for _, n := range names {
		if count[n]++; count[n] == 1 {
			out = append(out, n)
		}
	}
	for i, n := range out {
		if count[n] > 1 {
			out[i] = fmt.Sprintf("%s (%d)", n, count[n])
		}
	}
	return strings.Join(out, ", ")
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
