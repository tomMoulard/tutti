package main

import (
	"context"
	"errors"
	"strconv"

	"github.com/tomMoulard/tutti/internal/connector"
)

var _ connector.Blocker = (*instagram)(nil)

// SetBlocked implements connector.Blocker.
func (g *instagram) SetBlocked(ctx context.Context, address string, blocked bool) error {
	id, err := strconv.ParseInt(address, 10, 64)
	if err != nil {
		return errors.New("this person is not from Instagram")
	}
	user, err := g.profile(ctx, id)
	if err != nil {
		return err
	}
	return explain(g.site.SetUserBlocked(ctx, user, blocked))
}

// Blocked implements connector.Blocker. The library has no list of the blocked
// people.
func (*instagram) Blocked(context.Context) ([]connector.Contact, error) {
	return nil, connector.ErrUnsupported
}
