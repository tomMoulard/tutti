package hub

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/store/db"
)

func sendsReceipts(s *tuttiv1.Settings, network string) bool {
	if r := s.NetworkRules[network]; r != nil && r.ReadReceipts != nil {
		return *r.ReadReceipts
	}
	return s.ReadReceipts
}

func sendsTyping(s *tuttiv1.Settings, network string) bool {
	if r := s.NetworkRules[network]; r != nil && r.TypingSignal != nil {
		return *r.TypingSignal
	}
	return s.TypingSignal
}

// sendReceipts tells the networks that the owner read these messages, when the
// options permit it. It does not wait, and an error changes nothing.
func (h *Hub) sendReceipts(ctx context.Context, ids []string) {
	s, err := h.options(ctx)
	if err != nil {
		slog.Error("receipts", "error", err)
		return
	}
	places, err := h.q.ListReadPlaces(ctx, ids)
	if err != nil {
		slog.Error("receipts", "error", err)
		return
	}
	for _, p := range places {
		if !sendsReceipts(s, p.Network) || !h.capabilities(p.Network).Receipts {
			continue
		}
		x, err := h.linkOf(p.AccountID, p.Network)
		if err != nil {
			continue
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			if err := x.connector.MarkRead(ctx, p.ConversationExternalID, p.ExternalID); err != nil {
				slog.Warn("receipt", "network", p.Network, "error", err)
			}
		}()
	}
}

// ingestRead stores a receipt of another person, or marks messages as read when
// the owner read them in the native app.
func (h *Hub) ingestRead(ctx context.Context, x *link, e connector.MessagesRead) error {
	var personID, teamID string
	var read []string
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		conv, err := q.FindConversation(ctx, db.FindConversationParams{OwnerID: h.ownerID, AccountID: x.accountID, ExternalID: e.ConversationID})
		if err != nil {
			return err
		}
		m, err := h.lastRead(ctx, q, conv.ID, e)
		if err != nil {
			return err
		}
		teamID = value(m.TeamID)
		if teamID == "" && conv.IdentityID != nil {
			target, err := q.GetMessageTarget(ctx, db.GetMessageTargetParams{OwnerID: h.ownerID, ID: m.ID})
			if err != nil {
				return err
			}
			personID = target.PersonID
		}
		at := orNow(e.At)
		if e.ByOwner {
			read, err = q.MarkConversationRead(ctx, db.MarkConversationReadParams{OwnerID: h.ownerID, ConversationID: &conv.ID, SentAt: m.SentAt})
			if err != nil {
				return err
			}
			return q.MarkMessageActivityRead(ctx, db.MarkMessageActivityReadParams{OwnerID: h.ownerID, MessageIds: list(read)})
		}
		if err := q.MarkDeliveriesRead(ctx, db.MarkDeliveriesReadParams{At: at, ConversationID: conv.ID, LastMessageID: m.ID}); err != nil {
			return err
		}
		return q.MarkNativeRead(ctx, db.MarkNativeReadParams{At: at, ConversationID: &conv.ID, LastMessageID: m.ID})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // Tutti does not have this message.
	}
	if err != nil {
		return err
	}
	h.bus.chat(personID, teamID)
	if e.ByOwner {
		h.timersChanged()
		h.bus.activity()
		h.lines.read(read)
	}
	return nil
}

// lastRead returns the message of a receipt, or the last one before it when
// Tutti does not have this message.
func (h *Hub) lastRead(ctx context.Context, q *db.Queries, conversationID string, e connector.MessagesRead) (db.FindMessageByExternalIDRow, error) {
	m, err := q.FindMessageByExternalID(ctx, db.FindMessageByExternalIDParams{OwnerID: h.ownerID, ConversationID: &conversationID, ExternalID: e.ExternalID})
	if !errors.Is(err, pgx.ErrNoRows) {
		return m, err
	}
	// A fast receipt can arrive before the end of the send.
	busy, err := q.HasSendingDelivery(ctx, db.HasSendingDeliveryParams{OwnerID: h.ownerID, ConversationID: conversationID})
	if err != nil {
		return m, err
	}
	if busy {
		return m, errors.New("a send is in progress in this conversation")
	}
	last, err := q.FindLastMessageAt(ctx, db.FindLastMessageAtParams{OwnerID: h.ownerID, ConversationID: &conversationID, At: e.SentAt})
	return db.FindMessageByExternalIDRow(last), err
}

// ingestTyping shows a person who writes. A signal is not important, so an
// error never makes the network repeat it.
func (h *Hub) ingestTyping(ctx context.Context, x *link, e connector.Typing) error {
	network := x.network
	err := func() error {
		conv, err := h.q.FindConversation(ctx, db.FindConversationParams{OwnerID: h.ownerID, AccountID: x.accountID, ExternalID: e.ConversationID})
		if err != nil {
			return err
		}
		out := &tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_TYPING, Typing: &tuttiv1.Typing{Name: e.From.Name, Network: network}}
		if conv.IdentityID != nil {
			// In a direct conversation, the text is private until it has the
			// tag of a team. Thus the signal is only in the chat of the person.
			identity, err := h.q.FindIdentity(ctx, db.FindIdentityParams{OwnerID: h.ownerID, Network: network, Address: e.From.Address})
			if err != nil {
				return err
			}
			out.PersonId = identity.PersonID
		} else {
			teams, err := h.q.ListTeamsOfConversation(ctx, db.ListTeamsOfConversationParams{OwnerID: h.ownerID, ConversationID: conv.ID})
			if err != nil || len(teams) == 0 {
				return err
			}
			out.TeamId = teams[0].ID
		}
		// All the clients get this event, also a client that is locked.
		space, err := h.userSpace(ctx)
		if err != nil {
			return err
		}
		closed, err := h.closedIn(ctx, space, false)
		if err != nil || closed.has(x.accountID, out.TeamId) {
			return err
		}
		hidden, err := h.allHidden(ctx)
		if err != nil || hidden[out.PersonId] || hidden[out.TeamId] {
			return err
		}
		h.bus.publish(out)
		return nil
	}()
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.Warn("typing", "error", err)
	}
	return nil
}

// SetTyping implements the API. A relay team gets no signal in the direct
// conversations of its members, because it looks like a private message.
func (h *Hub) SetTyping(ctx context.Context, r *tuttiv1.SetTypingRequest) (*tuttiv1.SetTypingResponse, error) {
	if err := h.guard(ctx, r.PersonId, r.TeamId); err != nil {
		return nil, err
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.SetTypingResponse{}
	permitted := func(network string) bool { return sendsTyping(s, network) && h.capabilities(network).Typing }
	signal := func(x *link, conversationID string) {
		if err := x.connector.Typing(ctx, conversationID); err != nil {
			slog.Warn("typing", "network", x.network, "error", err)
		}
	}
	if r.TeamId != "" {
		legs, err := h.q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: r.TeamId})
		for _, leg := range legs {
			if x := h.links.get(leg.AccountID); x != nil && leg.IsGroup && permitted(leg.Network) {
				signal(x, leg.ExternalID)
			}
		}
		return res, err
	}
	identity, err := h.pickIdentity(ctx, r.PersonId, r.Network, "")
	if err != nil {
		return nil, found(err, "address of the person on this network")
	}
	if !permitted(r.Network) {
		return res, nil
	}
	x, err := h.pickLink(ctx, r.PersonId, r.Network, r.AccountId)
	if err != nil {
		return nil, err
	}
	conversationID, err := x.connector.OpenDirect(ctx, identity.Address)
	if err == nil {
		signal(x, conversationID)
	}
	return res, nil
}
