package hub

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// change is a new text, or a deletion, for one network that has a message.
type change struct {
	network string
	run     func(ctx context.Context) error
}

// editorOf returns the connector that has a message.
func (h *Hub) editorOf(p db.ListPlacesRow) (connector.Editor, error) {
	x, err := h.linkOf(p.AccountID, p.Network)
	if err != nil {
		return nil, err
	}
	if err := h.links.refusal(x); err != nil {
		return nil, precondition("%s: %w", core.Label(p.Network), err)
	}
	editor, ok := x.connector.(connector.Editor)
	if !ok || p.ExternalID == nil {
		return nil, precondition("%s does not permit this", core.Label(p.Network))
	}
	return editor, nil
}

// changeAll stops at the first network that refuses, and tells who has the
// change. The user can try again, because a second change has no other effect.
func changeAll(ctx context.Context, all []change) error {
	var done []string
	for _, c := range all {
		if err := c.run(ctx); err != nil {
			text := ""
			if len(done) > 0 {
				text = fmt.Sprintf(" The change is only on %s: try again.", strings.Join(slices.Compact(done), ", "))
			}
			return connect.NewError(connect.CodeUnavailable, fmt.Errorf("%s refused: %w.%s", core.Label(c.network), err, text))
		}
		done = append(done, core.Label(c.network))
	}
	return nil
}

// EditMessage implements the API. The text changes in Tutti only when each
// network has it.
func (h *Hub) EditMessage(ctx context.Context, r *tuttiv1.EditMessageRequest) (*tuttiv1.EditMessageResponse, error) {
	m, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	if err := checkBody(r.Body); err != nil {
		return nil, err
	}
	if !m.CanEdit {
		return nil, precondition("this message cannot change now")
	}
	if r.Body == m.Body {
		return &tuttiv1.EditMessageResponse{}, nil
	}
	e := envelope{forwardedFrom: m.ForwardedFrom, question: m.ReplyTo.GetBody()}
	if m.TeamId != "" {
		team, err := h.q.GetTeam(ctx, db.GetTeamParams{OwnerID: h.ownerID, ID: m.TeamId})
		if err != nil {
			return nil, err
		}
		e.tag = team.Tag
	}
	places, err := h.q.ListPlaces(ctx, db.ListPlacesParams{OwnerID: h.ownerID, ID: r.MessageId})
	if err != nil {
		return nil, err
	}
	mentions := moveMentions(m.Body, r.Body, storeMentions(readBack(m.Mentions)))
	texts := map[string]string{}
	var all []change
	for _, p := range places {
		own := e
		if p.DeliveryID == "" {
			own.question = "" // The network shows it.
		}
		caps := h.capabilities(p.Network)
		text := own.wire(p.Network, caps, p.IsGroup, r.Body)
		// The message keeps the signature that it left with.
		if rest, ok := strings.CutPrefix(p.Body, own.wire(p.Network, caps, p.IsGroup, m.Body)); ok {
			text += rest
		}
		texts[p.DeliveryID] = text
		if p.Status != "sent" {
			continue // The next try sends the new text.
		}
		editor, err := h.editorOf(p)
		if err != nil {
			return nil, err
		}
		var out connector.Outgoing
		if err := h.addMentions(ctx, &out, db.GetDeliveryRow{
			Network: p.Network, IsGroup: p.IsGroup, TeamID: optional(m.TeamId), FromMe: true, MessageBody: r.Body, Body: text, Mentions: mentions,
		}, caps); err != nil {
			return nil, err
		}
		all = append(all, change{p.Network, func(ctx context.Context) error {
			return editor.Edit(ctx, connector.Edit{ConversationID: p.ConversationExternalID, ExternalID: *p.ExternalID, Body: text, Mentions: out.Mentions})
		}})
	}
	if err := changeAll(ctx, all); err != nil {
		return nil, err
	}
	err = h.inTx(context.WithoutCancel(ctx), func(_ pgx.Tx, q *db.Queries) error {
		for id, text := range texts {
			if err := q.SetDeliveryBody(ctx, db.SetDeliveryBodyParams{ID: id, Body: text}); err != nil {
				return err
			}
		}
		return q.ChangeMessage(ctx, db.ChangeMessageParams{OwnerID: h.ownerID, ID: r.MessageId, Body: r.Body, Mentions: mentions, At: time.Now()})
	})
	if err != nil {
		return nil, err
	}
	h.messageChanged(ctx, r.MessageId)
	return &tuttiv1.EditMessageResponse{}, nil
}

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
	if m.FromMe && m.Live != nil && m.Live.EndedAt == nil {
		// Without the message, the user would not see that the share continues.
		if err := h.stopLive(context.WithoutCancel(ctx), r.MessageId); err != nil {
			return nil, err
		}
	}
	if r.ForEveryone {
		if !m.CanDeleteForEveryone {
			return nil, precondition("this message can only be deleted in Tutti now")
		}
		places, err := h.q.ListPlaces(ctx, db.ListPlacesParams{OwnerID: h.ownerID, ID: r.MessageId})
		if err != nil {
			return nil, err
		}
		var all []change
		for _, p := range places {
			if p.Status != "sent" {
				continue
			}
			editor, err := h.editorOf(p)
			if err != nil {
				return nil, err
			}
			all = append(all, change{p.Network, func(ctx context.Context) error {
				return editor.Delete(ctx, p.ConversationExternalID, *p.ExternalID)
			}})
		}
		if err := changeAll(ctx, all); err != nil {
			return nil, err
		}
	}
	ctx = context.WithoutCancel(ctx)
	if err := h.q.EraseMessage(ctx, db.EraseMessageParams{OwnerID: h.ownerID, ID: r.MessageId, At: time.Now(), Removed: !r.ForEveryone}); err != nil {
		return nil, err
	}
	h.messageChanged(ctx, r.MessageId)
	h.bus.activity()
	return &tuttiv1.DeleteMessageResponse{}, nil
}

// StarMessage implements the API.
func (h *Hub) StarMessage(ctx context.Context, r *tuttiv1.StarMessageRequest) (*tuttiv1.StarMessageResponse, error) {
	m, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	if r.Starred && (m.Deleted || m.Notice || m.ScheduledAt != nil) {
		return nil, precondition("this message cannot have a star")
	}
	if err := h.q.StarMessage(ctx, db.StarMessageParams{OwnerID: h.ownerID, ID: r.MessageId, Starred: r.Starred, At: time.Now()}); err != nil {
		return nil, err
	}
	h.messageChanged(ctx, r.MessageId)
	return &tuttiv1.StarMessageResponse{}, nil
}

// ListStarredMessages implements the API.
func (h *Hub) ListStarredMessages(ctx context.Context, _ *tuttiv1.ListStarredMessagesRequest) (*tuttiv1.ListStarredMessagesResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListStarredMessagesResponse, error) {
		unseen, err := h.unseen(ctx)
		if err != nil {
			return nil, err
		}
		ids, err := h.q.ListStarredMessages(ctx, db.ListStarredMessagesParams{OwnerID: h.ownerID, Hidden: unseen.list(), Closed: unseen.closed})
		if err != nil {
			return nil, err
		}
		messages, err := h.locate(ctx, ids)
		return &tuttiv1.ListStarredMessagesResponse{Messages: messages}, err
	})
}
