package hub

import (
	"cmp"
	"context"
	"slices"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// list makes a parameter for the database, where nil is not an empty list.
func list[T any](s []T) []T {
	if s == nil {
		return []T{}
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
	native, timed := map[string]string{}, map[string]string{}
	for _, r := range rows {
		m := &tuttiv1.Message{
			Id: r.ID, Network: r.Network, AccountId: r.AccountID, FromMe: r.SenderIdentityID == nil, SenderName: r.SenderName, Body: r.Body,
			TopicId: r.Topic, TopicIsManual: r.TopicIsManual, SentAt: timestamppb.New(r.SentAt), Notice: r.Notice,
			TeamId: value(r.TeamID), Edited: r.EditedAt != nil, Deleted: r.DeletedAt != nil, ScheduledAt: timestamp(r.ScheduledAt),
			Automated: r.Automated, Unread: r.Unread, ThreadId: value(r.ThreadID), ForwardedFrom: r.ForwardedFrom, Held: r.Held, ReceivedAt: timestamp(r.ReceivedAt), ReadAt: timestamp(r.ReadAt), RemindAt: timestamp(r.RemindAt),
			Pinned: r.PinnedAt != nil, EditedAt: timestamp(r.EditedAt), Mentions: showMentions(r.Mentions), Subject: r.Subject, OnlyPersonId: r.OnlyPersonID, SenderAddress: r.SenderAddress,
			Starred: r.StarredAt != nil, WorkflowName: r.WorkflowName, TimerSeconds: r.TimerSeconds, ExpiresAt: timestamp(r.ExpiresAt), KeepsCopy: r.Kept,
			Place: protoPlace(storedPlace(r.Place)),
		}
		if r.TimerSeconds > 0 {
			timed[r.ID] = cmp.Or(value(r.TeamID), r.PersonID)
		}
		if !m.FromMe && !m.Notice {
			m.LoginCode = loginCode(r.Body, r.SentAt)
		}
		if r.ExternalID != nil {
			native[r.ID] = r.Network
		}
		switch {
		case r.ReplyToID != nil:
			m.ReplyTo = &tuttiv1.Quote{
				MessageId: *r.ReplyToID, SenderName: r.QuoteName, FromMe: r.QuoteFromMe, Body: r.QuoteBody, Deleted: r.QuoteDeleted, Place: r.QuotePlace,
			}
		case r.QuotedText != "":
			m.ReplyTo = &tuttiv1.Quote{SenderName: r.QuotedName, FromMe: r.QuotedMine, Body: r.QuotedText}
		}
		byID[r.ID] = m
	}
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return byID[id] == nil })
	for _, id := range ids {
		out = append(out, byID[id])
	}
	if err := h.addDeliveries(ctx, ids, byID, native); err != nil {
		return nil, err
	}
	if err := h.addTimers(ctx, timed, byID); err != nil {
		return nil, err
	}
	for _, fill := range []func(context.Context, []string, map[string]*tuttiv1.Message) error{
		h.addAttachments, h.addReactions, h.addThreads, h.addTranslations, h.addReceivers, h.addLives,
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

func loginCode(body string, at time.Time) *tuttiv1.LoginCode {
	code, valid := core.LoginCode(body)
	if code == "" {
		return nil
	}
	out := &tuttiv1.LoginCode{Text: code}
	if valid > 0 {
		out.ValidUntil = timestamppb.New(at.Add(valid))
	}
	return out
}

// addDeliveries adds the places of the messages, and what each place permits.
// native has the network of each message that a different app sent.
func (h *Hub) addDeliveries(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message, native map[string]string) error {
	edits, deletions := map[string][]time.Duration{}, map[string][]time.Duration{}
	place := func(id string, caps connector.Capabilities) {
		edits[id], deletions[id] = append(edits[id], caps.EditFor), append(deletions[id], caps.DeleteFor)
	}
	for id, network := range native {
		place(id, h.capabilities(network))
	}
	rows, err := h.q.ListDeliveries(ctx, db.ListDeliveriesParams{OwnerID: h.ownerID, MessageIds: ids})
	for _, r := range rows {
		switch {
		case r.Status == "sent" && r.IsKnown:
			place(r.MessageID, h.capabilities(r.Network))
		case r.Status != "failed": // It leaves now, or nobody knows where it is.
			place(r.MessageID, connector.Capabilities{})
		}
		m := byID[r.MessageID]
		m.Deliveries = append(m.Deliveries, &tuttiv1.Delivery{
			Id: r.ID, Network: r.Network, Recipient: r.Recipient, Status: deliveryStatus[r.Status], Error: r.Error,
			SentAt: timestamp(r.SentAt), ReceivedAt: timestamp(r.ReceivedAt), ReadAt: timestamp(r.ReadAt),
			WaitsSince: timestamp(r.WaitsSince), NextTryAt: timestamp(r.NextTryAt),
		})
	}
	for id, m := range byID {
		if m.FromMe && !m.Deleted && !m.Notice && m.ScheduledAt == nil {
			at, now := m.SentAt.AsTime(), time.Now()
			m.CanEdit, m.CanDeleteForEveryone = core.InTime(at, now, edits[id]), core.InTime(at, now, deletions[id])
		}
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
		m.CanEdit = false // Only a text can change.
		m.Attachments = append(m.Attachments, &tuttiv1.Attachment{
			Id: r.ID, Name: r.Name, MediaType: r.MediaType, Size: r.Size, Voice: r.Voice, DurationMs: r.DurationMs, Transcript: r.Transcript,
			Once: r.Once, Opened: onceOpened(r.OpenedAt, r.Remote), OnlyThere: r.Once && r.OpenedAt == nil && r.Remote == "",
		})
	}
	return err
}

func (h *Hub) addReactions(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message) error {
	rows, err := h.q.ListReactions(ctx, db.ListReactionsParams{OwnerID: h.ownerID, MessageIds: ids})
	if err != nil {
		return err
	}
	for _, r := range rows {
		x := reactionWith(byID[r.MessageID], r.Emoji)
		// A person with two addresses is still one person.
		known := slices.ContainsFunc(x.People, func(p *tuttiv1.Reactor) bool { return p.PersonId == r.PersonID })
		switch {
		case r.IdentityID == nil:
			x.Mine = true
		case !known:
			x.People = append(x.People, &tuttiv1.Reactor{PersonId: r.PersonID, Name: r.Name})
		}
	}
	unnamed, err := h.q.ListUnnamedReactions(ctx, db.ListUnnamedReactionsParams{OwnerID: h.ownerID, MessageIds: ids})
	for _, r := range unnamed {
		reactionWith(byID[r.MessageID], r.Emoji).Unnamed = r.People
	}
	return err
}

// reactionWith returns the reaction of a message with this emoji, and adds it
// when it is the first one.
func reactionWith(m *tuttiv1.Message, emoji string) *tuttiv1.Reaction {
	i := slices.IndexFunc(m.Reactions, func(x *tuttiv1.Reaction) bool { return x.Emoji == emoji })
	if i >= 0 {
		return m.Reactions[i]
	}
	out := &tuttiv1.Reaction{Emoji: emoji}
	m.Reactions = append(m.Reactions, out)
	return out
}

func (h *Hub) addThreads(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message) error {
	rows, err := h.q.ListThreadSummaries(ctx, db.ListThreadSummariesParams{OwnerID: h.ownerID, Ids: ids})
	for _, r := range rows {
		m := byID[value(r.ThreadID)]
		m.Thread = &tuttiv1.ThreadSummary{
			Replies: r.Replies, Unread: r.Unread, LastAt: timestamppb.New(r.LastAt), Names: r.Names, PersonIds: r.PersonIds, Failed: r.Failed,
			FromQuotes: r.FromQuotes, Mine: r.Mine || m.FromMe || m.TeamId == "",
		}
	}
	return err
}
