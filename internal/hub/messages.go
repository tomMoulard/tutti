package hub

import (
	"context"
	"slices"

	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// list makes a parameter for the database, where nil is not an empty list.
func list(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// loadMessages returns messages with all that a screen shows, in the order of
// ids. A message that does not exist is not in the result.
func (h *Hub) loadMessages(ctx context.Context, ids []string) ([]*tuttiv1.Message, error) {
	out := make([]*tuttiv1.Message, 0, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := h.q.GetMessages(ctx, db.GetMessagesParams{OwnerID: h.ownerID, Ids: ids})
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*tuttiv1.Message, len(rows))
	for _, r := range rows {
		m := &tuttiv1.Message{
			Id: r.ID, Network: r.Network, AccountId: r.AccountID, FromMe: r.SenderIdentityID == nil, SenderName: r.SenderName, Body: r.Body,
			TopicId: r.Topic, TopicIsManual: r.TopicIsManual, SentAt: timestamppb.New(r.SentAt), Notice: r.Notice,
			TeamId: value(r.TeamID), Edited: r.EditedAt != nil, Deleted: r.DeletedAt != nil, ScheduledAt: timestamp(r.ScheduledAt),
			Automated: r.Automated, Unread: r.Unread, ThreadId: value(r.ThreadID), ForwardedFrom: r.ForwardedFrom, Held: r.Held, ReadAt: timestamp(r.ReadAt), RemindAt: timestamp(r.RemindAt),
			Pinned: r.PinnedAt != nil, EditedAt: timestamp(r.EditedAt), Mentions: showMentions(r.Mentions), Subject: r.Subject, OnlyPersonId: r.OnlyPersonID, SenderAddress: r.SenderAddress,
		}
		if r.ReplyToID != nil {
			m.ReplyTo = &tuttiv1.Quote{
				MessageId: *r.ReplyToID, SenderName: r.QuoteName, FromMe: r.QuoteFromMe, Body: r.QuoteBody,
			}
		}
		byID[r.ID] = m
	}
	for _, id := range ids {
		if m := byID[id]; m != nil {
			out = append(out, m)
		}
	}
	for _, fill := range []func(context.Context, []string, map[string]*tuttiv1.Message) error{
		h.addDeliveries, h.addAttachments, h.addReactions, h.addThreads, h.addTranslations, h.addReceivers,
	} {
		if err := fill(ctx, ids, byID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

var deliveryStatus = map[string]tuttiv1.DeliveryStatus{
	"queued": tuttiv1.DeliveryStatus_DELIVERY_STATUS_QUEUED, "sending": tuttiv1.DeliveryStatus_DELIVERY_STATUS_SENDING,
	"sent": tuttiv1.DeliveryStatus_DELIVERY_STATUS_SENT, "failed": tuttiv1.DeliveryStatus_DELIVERY_STATUS_FAILED,
}

func (h *Hub) addDeliveries(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message) error {
	rows, err := h.q.ListDeliveries(ctx, db.ListDeliveriesParams{OwnerID: h.ownerID, MessageIds: ids})
	for _, r := range rows {
		m := byID[r.MessageID]
		m.Deliveries = append(m.Deliveries, &tuttiv1.Delivery{
			Id: r.ID, Network: r.Network, Recipient: r.Recipient, Status: deliveryStatus[r.Status], Error: r.Error, ReadAt: timestamp(r.ReadAt),
		})
	}
	for _, m := range byID {
		// The message is read when the last person read it.
		for i, d := range m.Deliveries {
			if d.ReadAt == nil {
				m.ReadAt = nil
				break
			}
			if i == 0 || d.ReadAt.AsTime().After(m.ReadAt.AsTime()) {
				m.ReadAt = d.ReadAt
			}
		}
	}
	return err
}

func (h *Hub) addAttachments(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message) error {
	rows, err := h.q.ListAttachments(ctx, db.ListAttachmentsParams{OwnerID: h.ownerID, MessageIds: ids})
	for _, r := range rows {
		m := byID[*r.MessageID]
		m.Attachments = append(m.Attachments, &tuttiv1.Attachment{
			Id: r.ID, Name: r.Name, MediaType: r.MediaType, Size: r.Size, Voice: r.Voice, DurationMs: r.DurationMs, Transcript: r.Transcript,
		})
	}
	return err
}

func (h *Hub) addReactions(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message) error {
	rows, err := h.q.ListReactions(ctx, db.ListReactionsParams{OwnerID: h.ownerID, MessageIds: ids})
	for _, r := range rows {
		m := byID[r.MessageID]
		i := slices.IndexFunc(m.Reactions, func(x *tuttiv1.Reaction) bool { return x.Emoji == r.Emoji })
		if i < 0 {
			m.Reactions = append(m.Reactions, &tuttiv1.Reaction{Emoji: r.Emoji})
			i = len(m.Reactions) - 1
		}
		if r.IdentityID == nil {
			m.Reactions[i].Mine = true
		} else {
			m.Reactions[i].Names = append(m.Reactions[i].Names, r.Name)
		}
	}
	return err
}

func (h *Hub) addThreads(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message) error {
	rows, err := h.q.ListThreadSummaries(ctx, db.ListThreadSummariesParams{OwnerID: h.ownerID, Ids: ids})
	for _, r := range rows {
		byID[value(r.ThreadID)].Thread = &tuttiv1.ThreadSummary{
			Replies: r.Replies, Unread: r.Unread, LastAt: timestamppb.New(r.LastAt), Names: r.Names, PersonIds: r.PersonIds,
		}
	}
	return err
}
