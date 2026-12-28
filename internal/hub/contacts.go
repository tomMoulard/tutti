package hub

import (
	"context"
	"errors"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/contacts"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// GetContacts implements the API. It returns no names, because a contact can
// belong to a hidden chat.
func (h *Hub) GetContacts(ctx context.Context, _ *tuttiv1.GetContactsRequest) (*tuttiv1.GetContactsResponse, error) {
	info, err := h.q.GetContactInfo(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.GetContactsResponse{Available: h.contacts != nil, Count: int32(info.Count)} //nolint:gosec // An address book is small.
	if info.Count > 0 {
		res.ImportedAt = timestamppb.New(info.ImportedAt)
	}
	return res, nil
}

// ImportContacts implements the API.
func (h *Hub) ImportContacts(ctx context.Context, _ *tuttiv1.ImportContactsRequest) (*tuttiv1.ImportContactsResponse, error) {
	if h.contacts == nil {
		return nil, precondition("Tutti cannot read the contacts of this computer")
	}
	if !h.contactsMu.TryLock() {
		return nil, precondition("Tutti waits for your answer to the question about the contacts")
	}
	defer h.contactsMu.Unlock()
	book, err := h.contacts(ctx)
	if errors.Is(err, contacts.ErrDenied) {
		return nil, precondition("%w", err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	var ids, names, owners, points []string
	for _, c := range book.Contacts {
		var values []string
		for _, p := range c.Phones {
			values = append(values, core.NormalizePhoneIn(p, book.Region))
		}
		for _, e := range c.Emails {
			values = append(values, core.NormalizeEmail(e))
		}
		slices.Sort(values)
		values = slices.DeleteFunc(slices.Compact(values), func(v string) bool { return v == "" || strings.Contains(v, "\x00") })
		if len(values) == 0 {
			continue // It cannot link anything, so Tutti does not keep it.
		}
		id := newID()
		ids, names = append(ids, id), append(names, strings.ReplaceAll(strings.TrimSpace(c.Name), "\x00", ""))
		for _, v := range values {
			owners, points = append(owners, id), append(points, v)
		}
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := q.DeleteContacts(ctx, h.ownerID); err != nil {
			return err
		}
		if err := q.CreateContacts(ctx, db.CreateContactsParams{Ids: ids, OwnerID: h.ownerID, Names: names}); err != nil {
			return err
		}
		return q.CreateContactPoints(ctx, db.CreateContactPointsParams{ContactIds: owners, PointValues: points})
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.ImportContactsResponse{Count: int32(len(ids))}, nil //nolint:gosec // An address book is small.
}

// DeleteContacts implements the API.
func (h *Hub) DeleteContacts(ctx context.Context, _ *tuttiv1.DeleteContactsRequest) (*tuttiv1.DeleteContactsResponse, error) {
	if err := h.q.DeleteContacts(ctx, h.ownerID); err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.DeleteContactsResponse{}, nil
}
