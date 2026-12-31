package hub

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// tooLate tells if a message asks before it leaves.
func tooLate(since time.Time) bool { return time.Since(since) > maxLateness }

// stateOf returns what the user sees of an account, also after it is gone.
func (l *links) stateOf(accountID string) status {
	if x := l.get(accountID); x != nil {
		return l.status(x)
	}
	return status{}
}

func (s status) connected() bool { return s.state == tuttiv1.AccountState_ACCOUNT_STATE_CONNECTED }

// broken tells if the connection failed, and Tutti tries it again by itself.
func (s status) broken() bool {
	return s.state == tuttiv1.AccountState_ACCOUNT_STATE_FAILED && s.refused == nil
}

// noAnswer tells if the user must know that the network does not answer. One
// failure is not sufficient: many connections end and start again in a second.
func (s status) noAnswer() bool { return s.broken() && s.failures > 1 }

// mustWait tells if a delivery cannot leave now. A position is old after a
// wait, so a live location fails.
func (h *Hub) mustWait(d db.GetDeliveryRow) bool {
	return d.LiveEndsAt == nil && h.links.stateOf(d.AccountID).broken()
}

// staysQueued keeps a delivery in Tutti after an error, when it is certain that
// nothing left.
func (h *Hub) staysQueued(ctx context.Context, d db.GetDeliveryRow, problem error) (bool, error) {
	if d.LiveEndsAt != nil || !connector.DidNotLeave(problem) {
		return false, nil
	}
	if h.mustWait(d) {
		return true, h.hold(ctx, d)
	}
	return h.tryLater(ctx, d)
}

// hold keeps a delivery until its network answers again.
func (h *Hub) hold(ctx context.Context, d db.GetDeliveryRow) error {
	if err := h.q.HoldDelivery(ctx, db.HoldDeliveryParams{ID: d.ID, Now: time.Now()}); err != nil {
		return err
	}
	h.messageChanged(ctx, d.MessageID)
	if h.links.stateOf(d.AccountID).connected() { // It connected before this delivery was in the list.
		return h.releaseHeld(ctx, d.AccountID, d.Network)
	}
	return nil
}

// releaseHeld sends what waited for a network, in the order of the messages.
func (h *Hub) releaseHeld(ctx context.Context, accountID, network string) error {
	return h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		held, err := q.ReleaseHeldDeliveries(ctx, db.ReleaseHeldDeliveriesParams{OwnerID: h.ownerID, AccountID: accountID})
		if err != nil {
			return err
		}
		for _, id := range held {
			if err := h.enqueueSend(ctx, tx, id, network); err != nil {
				return err
			}
		}
		return nil
	})
}

// ask leaves the decision to the user, because the message is possibly too old.
func (h *Hub) ask(ctx context.Context, d db.GetDeliveryRow) error {
	if err := h.q.AskAboutDelivery(ctx, db.AskAboutDeliveryParams{ID: d.ID, Error: "Not sent: it waited more than one hour."}); err != nil {
		return err
	}
	h.messageChanged(ctx, d.MessageID)
	h.noteFailed(ctx, d.MessageID)
	return nil
}

// tryLater plans the next try, if the options of the user permit one more.
func (h *Hub) tryLater(ctx context.Context, d db.GetDeliveryRow) (bool, error) {
	s, err := h.options(ctx)
	if err != nil {
		return false, err
	}
	limit := s.SendTries
	if rule := s.NetworkRules[d.Network]; rule != nil && rule.SendTries != nil {
		limit = *rule.SendTries
	}
	if d.Tries >= limit {
		return false, nil
	}
	at := time.Now().Add(core.WaitBeforeTry(int(d.Tries)))
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := q.TryDeliveryLater(ctx, db.TryDeliveryLaterParams{ID: d.ID, At: at}); err != nil {
			return err
		}
		return h.insert(ctx, tx, sendArgs{DeliveryID: d.ID}, river.InsertOpts{Queue: sendQueue(d.Network), ScheduledAt: at})
	})
	if err == nil {
		h.messageChanged(ctx, d.MessageID)
	}
	return err == nil, err
}

// DropWaiting implements the API.
func (h *Hub) DropWaiting(ctx context.Context, r *tuttiv1.DropWaitingRequest) (*tuttiv1.DropWaitingResponse, error) {
	target, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		n, err := q.DropWaitingDeliveries(ctx, db.DropWaitingDeliveriesParams{OwnerID: h.ownerID, MessageID: r.MessageId})
		if err != nil {
			return err
		}
		if n == 0 {
			return precondition("this message does not wait now")
		}
		sent, err := q.HasDeliveries(ctx, db.HasDeliveriesParams{OwnerID: h.ownerID, MessageID: r.MessageId})
		if err != nil {
			return err
		}
		if sent {
			return q.DeleteSolvedActivity(ctx, db.DeleteSolvedActivityParams{OwnerID: h.ownerID, MessageID: r.MessageId})
		}
		return dropUnsent(ctx, q, h.ownerID, r.MessageId)
	})
	if err != nil {
		return nil, err
	}
	h.bus.chat(target.personID, target.TeamId)
	h.bus.activity()
	return &tuttiv1.DropWaitingResponse{}, nil
}
