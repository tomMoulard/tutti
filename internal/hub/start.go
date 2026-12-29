package hub

import (
	"cmp"
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// StartChat implements the API. It sends nothing: the first message leaves from
// the composer, where the user sees the network.
func (h *Hub) StartChat(ctx context.Context, r *tuttiv1.StartChatRequest) (*tuttiv1.StartChatResponse, error) {
	if _, err := h.connector(r.Network); err != nil {
		return nil, err
	}
	account := r.AccountId
	if account == "" {
		account = h.links.first(r.Network).accountID
	}
	x, err := h.linkOf(account, r.Network)
	if err != nil {
		return nil, err
	}
	if x.network != r.Network {
		return nil, invalid("this account is not on %s", core.Label(r.Network))
	}
	finder, ok := x.connector.(connector.Finder)
	if !ok || !x.connector.Capabilities().Numbers {
		return nil, precondition("%s cannot find a person by the phone number", core.Label(r.Network))
	}
	var regions []string
	for _, own := range h.links.list() {
		if region := core.RegionOf(own.address); region != "" {
			regions = append(regions, region)
		}
	}
	phone := core.FullPhone(r.Phone, append(regions, r.Region)...)
	if phone == "" {
		return nil, invalid("this is not a complete phone number: write it with the country code, for example +33 6 12 34 56 78")
	}
	c, err := finder.FindNumber(ctx, phone)
	if err != nil {
		return nil, precondition("%v", err)
	}
	c.Phone = cmp.Or(c.Phone, phone)
	personID, err := h.personOf(ctx, r.Network, c)
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.StartChatResponse{PersonId: personID, AccountId: x.accountID}, nil
}

// personOf returns the person of a contact that the user asked for. The same
// number on a different network is the same person, so this makes no second chat.
func (h *Hub) personOf(ctx context.Context, network string, c connector.Contact) (string, error) {
	identity, err := h.q.FindIdentity(ctx, db.FindIdentityParams{OwnerID: h.ownerID, Network: network, Address: c.Address})
	if err == nil {
		return identity.PersonID, h.guard(ctx, identity.PersonID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	known, err := h.q.FindPersonByPhone(ctx, db.FindPersonByPhoneParams{OwnerID: h.ownerID, Phone: c.Phone})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if err := h.guard(ctx, known); err != nil {
		return "", err
	}
	// The user selected the names of the address book, so they come first.
	name, err := h.q.FindContactName(ctx, db.FindContactNameParams{OwnerID: h.ownerID, Value: c.Phone})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	personID := cmp.Or(known, newID())
	return personID, h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if known == "" {
			if err := q.CreatePerson(ctx, db.CreatePersonParams{ID: personID, OwnerID: h.ownerID, Name: cmp.Or(name, c.Name, c.Phone)}); err != nil {
				return err
			}
		}
		_, err := q.CreateIdentity(ctx, db.CreateIdentityParams{
			ID: newID(), OwnerID: h.ownerID, PersonID: personID, Network: network,
			Address: c.Address, DisplayName: cmp.Or(c.Name, c.Phone), Phone: c.Phone, Email: core.NormalizeEmail(c.Email),
		})
		return err
	})
}
