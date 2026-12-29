package connector

import (
	"context"
	"sync/atomic"
	"time"
)

// firstAge is how far back a connector reads at the start.
const firstAge = 30 * 24 * time.Hour

// Place is a message in a conversation. ID is empty when Tutti knows only the
// time.
type Place struct {
	ID string
	At time.Time
}

// Page is a part of the history of a conversation.
type Page struct {
	// Events are the messages, the oldest first, with their reactions.
	Events []Event
	// Next is the place to continue from. It is nil when the network has no
	// older message.
	Next *Place
}

// Historian is a connector that reads the messages from before the first ones.
// Capabilities tells if a connector is one.
type Historian interface {
	// ReadBack sets the age of the oldest message that the next Run reads.
	ReadBack(age time.Duration)
	// Older returns the messages of a conversation from before a place.
	Older(ctx context.Context, conversationID string, before Place) (Page, error)
}

// Period is the age of the oldest message that Run reads. It gives a connector
// the method ReadBack.
type Period struct{ age atomic.Int64 }

// ReadBack is a method of Historian.
func (p *Period) ReadBack(age time.Duration) { p.age.Store(int64(age)) }

// Age returns the period.
func (p *Period) Age() time.Duration {
	if age := time.Duration(p.age.Load()); age > 0 {
		return age
	}
	return firstAge
}

// Limit returns how much a connector reads at the start. The first number is
// for the usual period, and the second one is for a longer period.
func (p *Period) Limit(usual, long int) int {
	if p.Age() > firstAge {
		return long
	}
	return usual
}

// Collect runs a function that gives events to a sink, and returns the events.
func Collect(fn func(Sink) error) ([]Event, error) {
	var out []Event
	err := fn(func(_ context.Context, e Event) error {
		out = append(out, e)
		return nil
	})
	return out, err
}

// Before tells if a time is before the period.
func (p *Period) Before(at time.Time) bool { return time.Since(at) > p.Age() }
