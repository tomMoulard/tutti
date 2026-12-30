package main

import (
	"context"

	"go.mau.fi/mautrix-linkedin/pkg/linkedingo"

	"github.com/tomMoulard/tutti/internal/connector"
)

var _ connector.Blocker = (*linkedIn)(nil)

// known returns the person of an address, from the chats.
func (l *linkedIn) known(address string) connector.Contact {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.chats {
		for _, p := range c.ConversationParticipants {
			if p.EntityURN.ID() == address {
				return l.contact(p)
			}
		}
	}
	return connector.Contact{Address: address, Name: "LinkedIn member"}
}

// SetBlocked implements connector.Blocker. The library cannot end a block: the
// user does it in the settings of LinkedIn.
func (l *linkedIn) SetBlocked(ctx context.Context, address string, blocked bool) error {
	if !blocked {
		return connector.ErrUnsupported
	}
	return l.site.BlockUser(ctx, linkedingo.NewURN(address).AsFsdProfile(), l.known(address).Name)
}

// Blocked implements connector.Blocker.
func (l *linkedIn) Blocked(ctx context.Context) ([]connector.Contact, error) {
	found, err := l.site.GetBlockedUsers(ctx)
	if err != nil {
		return nil, err
	}
	var out []connector.Contact
	for _, p := range found {
		out = append(out, l.known(p.ID()))
	}
	return out, nil
}
