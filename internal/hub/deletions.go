package hub

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// deletionCheck is the longest time between two searches for deletions.
	deletionCheck = time.Minute
	// deletionAnswer is how long a network has to answer.
	deletionAnswer = 30 * time.Second
)

// undoDelete is how long the user can undo a deletion.
var undoDelete = 6 * time.Second

// errTakenBack protects a message that Tutti keeps after its author deleted it.
var errTakenBack = precondition("the author deleted this message, so no program reads it")

// DeleteMessage implements the API. A message that is only deleted in Tutti
// stays on the network, for the user and for the other people.
func (h *Hub) DeleteMessage(ctx context.Context, r *tuttiv1.DeleteMessageRequest) (*tuttiv1.DeleteMessageResponse, error) {
	m, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	if m.ScheduledAt != nil {
		return nil, precondition("this message did not leave: cancel it")
	}
	if slices.ContainsFunc(m.Deliveries, func(d *tuttiv1.Delivery) bool {
		return d.Status == tuttiv1.DeliveryStatus_DELIVERY_STATUS_QUEUED || d.Status == tuttiv1.DeliveryStatus_DELIVERY_STATUS_SENDING
	}) {
		return nil, precondition("this message leaves now: try again in a moment")
	}
	if r.ForEveryone && !m.CanDeleteForEveryone {
		return nil, precondition("this message can only be deleted in Tutti now")
	}
	if m.Deleted {
		return h.deleteLine(ctx, r.MessageId)
	}
	if m.FromMe && m.Live != nil && m.Live.EndedAt == nil {
		// Without the message, the user would not see that the share continues.
		if err := h.stopLive(context.WithoutCancel(ctx), r.MessageId); err != nil {
			return nil, err
		}
	}
	now := time.Now()
	due := now.Add(undoDelete)
	start := db.StartDeletionParams{
		OwnerID: h.ownerID, ID: r.MessageId, At: now, Due: due, Deliveries: deletable(m.Copies),
		// Without its copy, the message is one that its author deleted, and its line stays.
		OnlyHere: !r.ForEveryone && !m.AuthorDeleted,
	}
	if err := h.q.StartDeletion(ctx, start); err != nil {
		return nil, err
	}
	wake(h.deletionWake)
	h.deletionChanged(ctx, r.MessageId)
	return &tuttiv1.DeleteMessageResponse{UndoUntil: timestamppb.New(due)}, nil
}

// deletable returns the deliveries that a network can delete now.
func deletable(copies []*tuttiv1.MessageCopy) []string {
	out := []string{}
	for _, c := range copies {
		if c.CanDelete {
			out = append(out, c.DeliveryId)
		}
	}
	return out
}

// deleteLine removes the line that tells about a deleted message.
func (h *Hub) deleteLine(ctx context.Context, id string) (*tuttiv1.DeleteMessageResponse, error) {
	waits, err := h.q.DeletionWaits(ctx, db.DeletionWaitsParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return nil, err
	}
	if waits {
		return nil, precondition("this message goes away now: try again in a moment")
	}
	if err := h.erase(ctx, id, time.Now(), true); err != nil {
		return nil, err
	}
	h.deletionChanged(ctx, id)
	return &tuttiv1.DeleteMessageResponse{}, nil
}

// UndoDelete implements the API. A message that waits for its deletion is not
// visible, so this looks at its chat.
func (h *Hub) UndoDelete(ctx context.Context, r *tuttiv1.UndoDeleteRequest) (*tuttiv1.UndoDeleteResponse, error) {
	target, err := h.q.GetMessageTarget(ctx, db.GetMessageTargetParams{OwnerID: h.ownerID, ID: r.MessageId})
	if err != nil {
		return nil, found(err, "message")
	}
	if target.TeamID != nil {
		target.PersonID = ""
	}
	if err := h.guard(ctx, target.PersonID, value(target.TeamID)); err != nil {
		return nil, err
	}
	if err := h.guardSpace(ctx, target.AccountID); err != nil {
		return nil, err
	}
	n, err := h.q.UndoDeletion(ctx, db.UndoDeletionParams{OwnerID: h.ownerID, ID: r.MessageId, Now: time.Now()})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, precondition("it is too late to undo this deletion")
	}
	h.deletionChanged(ctx, r.MessageId)
	return &tuttiv1.UndoDeleteResponse{}, nil
}

func (h *Hub) deletionChanged(ctx context.Context, id string) {
	h.messageChanged(context.WithoutCancel(ctx), id)
	h.bus.activity()
}

// watchDeletions does each deletion at the end of its wait, until ctx ends. The
// database has the waits, so a new start of Tutti continues them.
func (h *Hub) watchDeletions(ctx context.Context) {
	for {
		wait, err := h.deleteDue(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("delete the messages that the user deleted", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-h.deletionWake:
		case <-time.After(wait):
		}
	}
}

// deleteDue does the deletions whose wait is over, and returns the time until
// the next one.
func (h *Hub) deleteDue(ctx context.Context) (time.Duration, error) {
	rows, err := h.q.ListDueDeletions(ctx, db.ListDueDeletionsParams{OwnerID: h.ownerID, Now: time.Now()})
	if err != nil {
		return deletionCheck, err
	}
	for _, r := range rows {
		if err := h.finishDeletion(ctx, r); err != nil {
			return deletionCheck, err
		}
		h.deletionChanged(ctx, r.ID)
	}
	next, err := h.q.NextDeletion(ctx, h.ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return deletionCheck, nil
	}
	if err != nil {
		return deletionCheck, err
	}
	return min(max(time.Until(next), 0), deletionCheck), nil
}

// finishDeletion erases a message when each network that can delete it did so.
// If not, the message stays with the reason, and the user can try again.
func (h *Hub) finishDeletion(ctx context.Context, r db.ListDueDeletionsRow) error {
	if !r.OnlyHere {
		refused, reason, err := h.deleteOnNetworks(ctx, r)
		if err != nil {
			return err
		}
		if refused {
			return h.q.RefuseDeletion(ctx, db.RefuseDeletionParams{OwnerID: h.ownerID, ID: r.ID, Error: reason})
		}
	}
	return h.erase(ctx, r.ID, r.DeletedAt, r.OnlyHere)
}

// deleteOnNetworks asks each network that permitted it to delete a message. refused
// tells that one still has it, and reason is the one of a message without
// deliveries. A second request for the same message has no other effect.
func (h *Hub) deleteOnNetworks(ctx context.Context, r db.ListDueDeletionsRow) (refused bool, reason string, err error) {
	places, err := h.q.ListPlaces(ctx, db.ListPlacesParams{OwnerID: h.ownerID, ID: r.ID})
	if err != nil {
		return false, "", err
	}
	for _, p := range places {
		if !p.MustDelete {
			continue
		}
		problem := h.deleteAt(ctx, p)
		if ctx.Err() != nil {
			return false, "", ctx.Err() // Tutti stops, so the next start does it again.
		}
		refused = refused || problem != ""
		if p.DeliveryID == "" {
			reason = problem
			continue
		}
		if err := h.q.SetDeliveryDeletion(ctx, db.SetDeliveryDeletionParams{OwnerID: h.ownerID, ID: p.DeliveryID, Error: problem, At: time.Now()}); err != nil {
			return false, "", err
		}
	}
	return refused, reason, nil
}

// deleteAt deletes a message in one place, or returns the reason why not.
func (h *Hub) deleteAt(ctx context.Context, p db.ListPlacesRow) string {
	editor, err := h.editorOf(p)
	if err != nil {
		return reason(err)
	}
	ctx, cancel := context.WithTimeout(ctx, deletionAnswer)
	defer cancel()
	switch err := editor.Delete(ctx, p.ConversationExternalID, *p.ExternalID); {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return core.Label(p.Network) + " did not answer"
	default:
		return core.Label(p.Network) + " refused: " + err.Error()
	}
}

// ingestDeletion follows a deletion on the network, by the author of the message
// or by the user in a different app.
func (h *Hub) ingestDeletion(ctx context.Context, x *link, e connector.MessageDeleted) error {
	conv, err := h.q.FindConversation(ctx, db.FindConversationParams{OwnerID: h.ownerID, AccountID: x.accountID, ExternalID: e.ConversationID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	m, err := h.q.FindDeletion(ctx, db.FindDeletionParams{OwnerID: h.ownerID, ConversationID: conv.ID, ExternalID: e.ExternalID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // Tutti does not have this message.
	}
	// A message that Tutti keeps after its time is not on the network for this
	// reason already.
	if err != nil || m.IsGone || m.IsOver {
		return err
	}
	if m.DeliveryID != "" {
		if err := h.q.SetDeliveryDeletion(ctx, db.SetDeliveryDeletionParams{OwnerID: h.ownerID, ID: m.DeliveryID, At: orNow(e.At)}); err != nil {
			return err
		}
	}
	if !m.IsElsewhere {
		if err := h.followDeletion(ctx, m, orNow(e.At)); err != nil {
			return err
		}
	}
	h.deletionChanged(ctx, m.ID)
	return nil
}

// followDeletion keeps the copy of Tutti when the user wants it, or erases it.
// A message with a timer and a file that opens one time have their own rules.
func (h *Hub) followDeletion(ctx context.Context, m db.FindDeletionRow, at time.Time) error {
	if m.FromMe || m.IsTimed || m.IsShort || !m.HasCopy {
		return h.erase(ctx, m.ID, at, false)
	}
	rules, err := h.keepRules(ctx, nil)
	if err != nil {
		return err
	}
	if !rules.deleted.keeps(m.ChatID, "") {
		return h.erase(ctx, m.ID, at, false)
	}
	return h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := h.dropQuotes(ctx, q, m.ID); err != nil {
			return err
		}
		return q.KeepDeletedMessage(ctx, db.KeepDeletedMessageParams{OwnerID: h.ownerID, ID: m.ID, At: at})
	})
}

// erase removes the content of a message, its files, and its text in the
// answers. onlyHere also removes the line that tells about it.
func (h *Hub) erase(ctx context.Context, id string, at time.Time, onlyHere bool) error {
	ctx = context.WithoutCancel(ctx)
	return h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := h.dropQuotes(ctx, q, id); err != nil {
			return err
		}
		blobs, err := q.ListBlobsOfMessages(ctx, db.ListBlobsOfMessagesParams{OwnerID: h.ownerID, Messages: []string{id}})
		if err != nil {
			return err
		}
		if err := q.EraseMessage(ctx, db.EraseMessageParams{OwnerID: h.ownerID, ID: id, At: at, Removed: onlyHere}); err != nil {
			return err
		}
		return q.DeleteBlobs(ctx, blobs)
	})
}

func (h *Hub) dropQuotes(ctx context.Context, q *db.Queries, id string) error {
	m, err := q.GetText(ctx, db.GetTextParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return err
	}
	return q.DropQuotes(ctx, db.DropQuotesParams{OwnerID: h.ownerID, MessageID: id, Quote: core.QuoteOf(m.Body)})
}
