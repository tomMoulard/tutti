package connector

import (
	"context"
	"errors"
	"time"
)

// TimerSetter is a connector that changes the timer of a conversation.
type TimerSetter interface {
	// SetTimer changes the time after which the new messages of a conversation
	// delete themselves. Zero means never. The other people see the change.
	SetTimer(ctx context.Context, conversationID string, timer time.Duration) error
}

// ErrStranger is the error of SetBlocked for a person that the account never
// met. The network cannot block this person there.
var ErrStranger = errors.New("this account does not know this person")

// Blocker is a connector that blocks persons.
type Blocker interface {
	// SetBlocked blocks an address, or ends this. The person gets no message
	// about it. It is not an error if nothing changes.
	SetBlocked(ctx context.Context, address string, blocked bool) error
	// Blocked returns all the blocked people. The error is ErrUnsupported when
	// the network does not tell them.
	Blocked(ctx context.Context) ([]Contact, error)
}

// Watcher is a connector that knows who is online.
type Watcher interface {
	// Presence sends nothing to the person, and does not show the owner as
	// online.
	Presence(ctx context.Context, address string) (Presence, error)
}

// Presence tells if a person is online.
type Presence struct {
	// Known is false when the person or the network hides it.
	Known  bool
	Online bool
	// LastSeen is zero when the network does not tell it.
	LastSeen time.Time
}

// Profiler is a connector that changes what other people see of the owner.
type Profiler interface {
	Profile(ctx context.Context) (Profile, error)
	SetProfile(ctx context.Context, c ProfileChange) error
}

// Profile is what the people on the network see of the owner.
type Profile struct {
	Name, Status string
	Photo        []byte
	// CanName, CanStatus, and CanPhoto tell what SetProfile changes.
	CanName, CanStatus, CanPhoto bool
	// MaxStatus is the largest number of characters of the status.
	MaxStatus int
}

// ProfileChange has the new values. Nil keeps the old one. Photo is a JPEG, and
// an empty one removes the photo.
type ProfileChange struct {
	Name, Status *string
	Photo        *[]byte
}

// TimerChanged tells the timer of a conversation, for the new messages.
type TimerChanged struct {
	ConversationID string
	Timer          time.Duration
	At             time.Time
}

// BlocksChanged tells that the owner blocked or unblocked somebody in the
// native app. The hub then asks for the list again.
type BlocksChanged struct{}

// PresenceChanged tells that a person came online or left.
type PresenceChanged struct {
	Address string
	Presence
}

func (TimerChanged) event()    {}
func (BlocksChanged) event()   {}
func (PresenceChanged) event() {}
