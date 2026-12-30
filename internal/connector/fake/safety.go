package fake

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg" // Reads the photo.
	"slices"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

func (n *Network) timer(conversationID string) time.Duration {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.timers[conversationID]
}

// PeerTimer simulates another person who changes the timer of a conversation.
func (n *Network) PeerTimer(conversationID string, timer time.Duration) {
	n.mu.Lock()
	n.timers[conversationID] = timer
	n.mu.Unlock()
	n.Emit(connector.TimerChanged{ConversationID: conversationID, Timer: timer, At: time.Now()})
}

// SetTimer implements connector.TimerSetter.
func (n *Network) SetTimer(_ context.Context, conversationID string, timer time.Duration) error {
	if len(n.caps.Timers) == 0 {
		return connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return err
	}
	n.log.signal(n.name, "timer", conversationID+" "+timer.String())
	n.PeerTimer(conversationID, timer)
	return nil
}

func (n *Network) block(c connector.Contact, blocked bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.blocked = slices.DeleteFunc(n.blocked, func(o connector.Contact) bool { return o.Address == c.Address })
	if blocked {
		n.blocked = append(n.blocked, c)
	}
}

// BlockElsewhere simulates a block that the owner makes in the native app.
func (n *Network) BlockElsewhere(c connector.Contact, blocked bool) {
	n.block(c, blocked)
	n.Emit(connector.BlocksChanged{})
}

// SetBlocked implements connector.Blocker.
func (n *Network) SetBlocked(_ context.Context, address string, blocked bool) error {
	if !n.caps.Block || (!blocked && !n.caps.Unblock) {
		return connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		if err.Error() == connector.ErrStranger.Error() {
			return connector.ErrStranger
		}
		return err
	}
	n.log.signal(n.name, map[bool]string{true: "block", false: "unblock"}[blocked], address)
	n.block(n.contact(address), blocked)
	return nil
}

// Blocked implements connector.Blocker. Instagram gives no list.
func (n *Network) Blocked(context.Context) ([]connector.Contact, error) {
	if !n.caps.Block || n.id == "instagram" {
		return nil, connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.blocked), nil
}

// SetPresence simulates a person who comes online or leaves. The network tells
// it to the owner.
func (n *Network) SetPresence(address string, p connector.Presence) {
	n.mu.Lock()
	n.online[address] = p
	n.mu.Unlock()
	n.Emit(connector.PresenceChanged{Address: address, Presence: p})
}

// Presence implements connector.Watcher.
func (n *Network) Presence(_ context.Context, address string) (connector.Presence, error) {
	if !n.caps.Presence {
		return connector.Presence{}, connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return connector.Presence{}, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.online[address], nil
}

// Profile implements connector.Profiler.
func (n *Network) Profile(context.Context) (connector.Profile, error) {
	if !n.caps.Profile {
		return connector.Profile{}, connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return connector.Profile{}, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.profile, nil
}

// SetProfile implements connector.Profiler.
func (n *Network) SetProfile(_ context.Context, c connector.ProfileChange) error {
	if !n.caps.Profile {
		return connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if c.Name != nil {
		n.profile.Name = *c.Name
		n.log.signal(n.name, "name", *c.Name)
	}
	if c.Status != nil {
		n.profile.Status = *c.Status
		n.log.signal(n.name, "status", *c.Status)
	}
	if c.Photo != nil {
		n.profile.Photo = *c.Photo
		size, _, _ := image.DecodeConfig(bytes.NewReader(*c.Photo)) // No photo has no size.
		n.log.signal(n.name, "photo", fmt.Sprintf("%dx%d", size.Width, size.Height))
	}
	return nil
}
