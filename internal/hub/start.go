package hub

import (
	"cmp"
	"context"
	"errors"
	"slices"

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
	c, err := h.lookUp(ctx, x, r)
	if err != nil {
		return nil, err
	}
	personID, err := h.personOf(ctx, r.Network, c)
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.StartChatResponse{PersonId: personID, AccountId: x.accountID}, nil
}

// lookUp finds the address that the user entered. Each email address works,
// but a network must know a phone number.
func (h *Hub) lookUp(ctx context.Context, x *link, r *tuttiv1.StartChatRequest) (connector.Contact, error) {
	var none connector.Contact
	if r.Email != "" {
		address := core.FullEmail(r.Email)
		switch {
		case r.Network != "email":
			return none, precondition("%s cannot find a person by the email address", core.Label(r.Network))
		case address == "":
			return none, invalid("this is not a complete email address")
		}
		return connector.Contact{Address: address, Email: address}, nil
	}
	finder, ok := x.connector.(connector.Finder)
	if !ok || !x.connector.Capabilities().Numbers {
		return none, precondition("%s cannot find a person by the phone number", core.Label(r.Network))
	}
	phone := h.fullPhone(r.Phone, r.Region)
	if phone == "" {
		return none, invalid("this is not a complete phone number: write it with the country code, for example +33 6 12 34 56 78")
	}
	c, err := finder.FindNumber(ctx, phone)
	if err != nil {
		return none, precondition("%v", err)
	}
	c.Phone = cmp.Or(c.Phone, phone)
	return c, nil
}

// fullPhone completes a number of the user. The countries of the own numbers
// come before the country of the device.
func (h *Hub) fullPhone(phone, region string) string {
	var regions []string
	for _, own := range h.links.list() {
		if r := core.RegionOf(own.address); r != "" {
			regions = append(regions, r)
		}
	}
	return core.FullPhone(phone, append(regions, region)...)
}

// contactName returns the name of an address in the contacts, or an empty string.
func contactName(ctx context.Context, q *db.Queries, ownerID string, points ...string) (string, error) {
	points = slices.DeleteFunc(points, func(p string) bool { return p == "" })
	if len(points) == 0 {
		return "", nil
	}
	name, err := q.FindContactName(ctx, db.FindContactNameParams{OwnerID: ownerID, Points: points})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// knownPerson returns the person who has the address on a different network, or
// in a contact that the user made. It returns an empty string for a new person.
func (h *Hub) knownPerson(ctx context.Context, c connector.Contact, points []string) (string, error) {
	id, err := h.q.FindPersonByAddress(ctx, db.FindPersonByAddressParams{OwnerID: h.ownerID, Phone: c.Phone, Email: core.NormalizeEmail(c.Email)})
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	id, err = h.q.FindContactPerson(ctx, db.FindContactPersonParams{OwnerID: h.ownerID, Points: points})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: id})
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
	email := core.NormalizeEmail(c.Email)
	points := slices.DeleteFunc([]string{c.Phone, email}, func(p string) bool { return p == "" })
	known, err := h.knownPerson(ctx, c, points)
	if err != nil {
		return "", err
	}
	if err := h.guard(ctx, known); err != nil {
		return "", err
	}
	// The user selected the names of the address book, so they come first.
	name, err := contactName(ctx, h.q, h.ownerID, points...)
	if err != nil {
		return "", err
	}
	personID := cmp.Or(known, newID())
	return personID, h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if known == "" {
			if err := q.CreatePerson(ctx, db.CreatePersonParams{ID: personID, OwnerID: h.ownerID, Name: cmp.Or(name, c.Name, c.Phone, c.Address)}); err != nil {
				return err
			}
		}
		if err := q.LinkContacts(ctx, db.LinkContactsParams{PersonID: &personID, OwnerID: h.ownerID, Points: points}); err != nil {
			return err
		}
		_, err := q.CreateIdentity(ctx, db.CreateIdentityParams{
			ID: newID(), OwnerID: h.ownerID, PersonID: personID, Network: network,
			Address: c.Address, DisplayName: cmp.Or(c.Name, c.Phone, c.Address), Phone: c.Phone, Email: email, Blocked: h.blocks.has(network, c.Address),
		})
		return err
	})
}
