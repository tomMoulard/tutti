package hub

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// A scheduled message that is later than this does not leave. "I am in front
// of your door" is harmful two days later.
const maxLateness = time.Hour

const maxBody = 64 << 10

// draft is a message that is ready to go in the queue.
type draft struct {
	msg        db.CreateMessageParams
	deliveries []draftDelivery
}

type draftDelivery struct {
	conversationID string
	network        string
	body           string
}

func checkBody(body string) error {
	if strings.TrimSpace(body) == "" {
		return invalid("the message is empty")
	}
	if len(body) > maxBody {
		return invalid("the message is too long")
	}
	return nil
}

func (h *Hub) draftToPerson(ctx context.Context, personID, network, body, topicID string) (draft, error) {
	var none draft
	if err := checkBody(body); err != nil {
		return none, err
	}
	c, err := h.connector(network)
	if err != nil {
		return none, err
	}
	person, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: ownerID, ID: personID})
	if err != nil {
		return none, found(err, "person")
	}
	identity, err := h.q.PickIdentity(ctx, db.PickIdentityParams{OwnerID: ownerID, PersonID: personID, Network: network})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, precondition("%s has no %s address", person.Name, core.Label(network))
	}
	if err != nil {
		return none, err
	}
	conv, err := h.openDirect(ctx, h.q, c, identity)
	if err != nil {
		return none, err
	}
	d := draft{
		msg:        db.CreateMessageParams{ID: newID(), OwnerID: ownerID, ConversationID: &conv.ID, Body: body},
		deliveries: []draftDelivery{{conv.ID, network, body}},
	}
	if topicID == "" {
		return d, nil
	}
	if _, err := h.q.GetTopic(ctx, db.GetTopicParams{OwnerID: ownerID, ID: topicID}); err != nil {
		return none, found(err, "topic")
	}
	rules, err := h.q.ListTopicRules(ctx, db.ListTopicRulesParams{OwnerID: ownerID, PersonID: personID})
	if err != nil {
		return none, err
	}
	for _, r := range rules {
		if r.Network == network && r.TopicID == topicID {
			return d, nil // The rule gives the same topic.
		}
	}
	d.msg.TopicIsManual, d.msg.TopicID = true, &topicID
	return d, nil
}

func (h *Hub) openDirect(ctx context.Context, q *db.Queries, c connector.Connector, identity db.Identity) (db.Conversation, error) {
	externalID, err := c.OpenDirect(ctx, identity.Address)
	if err != nil {
		return db.Conversation{}, connect.NewError(connect.CodeUnavailable, err)
	}
	return q.UpsertConversation(ctx, db.UpsertConversationParams{
		ID: newID(), OwnerID: ownerID, AccountID: h.links.account(c.Network()), Network: c.Network(),
		ExternalID: externalID, IdentityID: &identity.ID,
	})
}

func (h *Hub) draftToTeam(ctx context.Context, teamID, body string) (draft, error) {
	if err := checkBody(body); err != nil {
		return draft{}, err
	}
	team, err := h.q.GetTeam(ctx, db.GetTeamParams{OwnerID: ownerID, ID: teamID})
	if err != nil {
		return draft{}, found(err, "team")
	}
	legs, err := h.q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: ownerID, TeamID: teamID})
	if err != nil {
		return draft{}, err
	}
	d := draft{msg: db.CreateMessageParams{ID: newID(), OwnerID: ownerID, TeamID: &teamID, Body: body}}
	for _, leg := range legs {
		if _, err := h.connector(leg.Network); err != nil {
			return draft{}, err
		}
		d.deliveries = append(d.deliveries, draftDelivery{leg.ConversationID, leg.Network, core.RelayBody(team.Tag, leg.IsGroup, "", body)})
	}
	return d, nil
}

// queue stores a message and its jobs in one transaction. With the same client
// ID, it returns the first message and does nothing else.
func (h *Hub) queue(ctx context.Context, tx pgx.Tx, q *db.Queries, d draft, clientID string, sendAt *timestamppb.Timestamp) (string, error) {
	d.msg.ClientID, d.msg.SentAt = optional(clientID), time.Now()
	if sendAt != nil {
		at, err := checkSendAt(sendAt)
		if err != nil {
			return "", err
		}
		d.msg.SentAt, d.msg.ScheduledAt = at, &at
	}
	id, err := q.CreateMessage(ctx, d.msg)
	if errors.Is(err, pgx.ErrNoRows) {
		return q.FindMessageByClientID(ctx, db.FindMessageByClientIDParams{OwnerID: ownerID, ClientID: &clientID})
	}
	if err != nil {
		return "", err
	}
	for _, delivery := range d.deliveries {
		if err := h.queueDelivery(ctx, tx, q, id, delivery, sendAt == nil); err != nil {
			return "", err
		}
	}
	if sendAt == nil {
		return id, nil
	}
	return id, h.scheduleRelease(ctx, tx, id, d.msg.SentAt)
}

func checkSendAt(ts *timestamppb.Timestamp) (time.Time, error) {
	if err := ts.CheckValid(); err != nil {
		return time.Time{}, invalid("the time is not valid")
	}
	at := ts.AsTime().Truncate(time.Second)
	if at.Before(time.Now().Add(-time.Second)) {
		return at, invalid("the time is in the past")
	}
	return at, nil
}

func (h *Hub) queueDelivery(ctx context.Context, tx pgx.Tx, q *db.Queries, messageID string, d draftDelivery, now bool) error {
	id := newID()
	err := q.CreateDelivery(ctx, db.CreateDeliveryParams{
		ID: id, OwnerID: ownerID, MessageID: messageID, ConversationID: d.conversationID, Body: d.body,
	})
	if err != nil || !now {
		return err
	}
	return h.enqueueSend(ctx, tx, id, d.network)
}

func (h *Hub) enqueueSend(ctx context.Context, tx pgx.Tx, deliveryID, network string) error {
	_, err := h.jobs.InsertTx(ctx, tx, sendArgs{DeliveryID: deliveryID}, &river.InsertOpts{Queue: sendQueue(network)})
	return err
}

// send queues a draft in its own transaction and tells the clients.
func (h *Hub) send(ctx context.Context, d draft, clientID string, sendAt *timestamppb.Timestamp) (id string, err error) {
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		id, err = h.queue(ctx, tx, q, d, clientID, sendAt)
		return err
	})
	if err == nil {
		h.messageChanged(ctx, id)
	}
	return id, err
}

// messageChanged tells the clients which chat to load again.
func (h *Hub) messageChanged(ctx context.Context, messageID string) {
	target, err := h.q.GetMessageTarget(ctx, db.GetMessageTargetParams{OwnerID: ownerID, ID: messageID})
	if err != nil {
		slog.Error("find the chat of a message", "error", err)
		return
	}
	if target.TeamID != nil {
		target.PersonID = ""
	}
	h.bus.chat(target.PersonID, value(target.TeamID))
}

// SendMessage implements the API.
func (h *Hub) SendMessage(ctx context.Context, r *tuttiv1.SendMessageRequest) (*tuttiv1.SendMessageResponse, error) {
	if err := h.guard(ctx, r.PersonId); err != nil {
		return nil, err
	}
	d, err := h.draftToPerson(ctx, r.PersonId, r.Network, r.Body, r.TopicId)
	if err != nil {
		return nil, err
	}
	id, err := h.send(ctx, d, r.ClientId, r.SendAt)
	return &tuttiv1.SendMessageResponse{MessageId: id}, err
}

// SendTeamMessage implements the API.
func (h *Hub) SendTeamMessage(ctx context.Context, r *tuttiv1.SendTeamMessageRequest) (*tuttiv1.SendTeamMessageResponse, error) {
	if err := h.guard(ctx, r.TeamId); err != nil {
		return nil, err
	}
	d, err := h.draftToTeam(ctx, r.TeamId, r.Body)
	if err != nil {
		return nil, err
	}
	id, err := h.send(ctx, d, r.ClientId, r.SendAt)
	return &tuttiv1.SendTeamMessageResponse{MessageId: id}, err
}

// RetryDelivery implements the API.
func (h *Hub) RetryDelivery(ctx context.Context, r *tuttiv1.RetryDeliveryRequest) (*tuttiv1.RetryDeliveryResponse, error) {
	var messageID string
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		row, err := q.RequeueDelivery(ctx, db.RequeueDeliveryParams{OwnerID: ownerID, ID: r.DeliveryId})
		if err != nil {
			return found(err, "failed delivery")
		}
		messageID = row.MessageID
		return h.enqueueSend(ctx, tx, r.DeliveryId, row.Network)
	})
	if err != nil {
		return nil, err
	}
	h.messageChanged(ctx, messageID)
	return &tuttiv1.RetryDeliveryResponse{}, nil
}

func sendQueue(network string) string { return "send_" + network }

type sendArgs struct {
	DeliveryID string `json:"delivery_id"`
}

func (sendArgs) Kind() string { return "send_delivery" }

type sendWorker struct {
	river.WorkerDefaults[sendArgs]
	hub *Hub
}

// Work sends one delivery at most one time. Only the user can send it again.
func (w *sendWorker) Work(ctx context.Context, job *river.Job[sendArgs]) error {
	h, id := w.hub, job.Args.DeliveryID
	claimed, err := h.q.ClaimDelivery(ctx, id)
	if err != nil || claimed == 0 {
		return err
	}
	d, err := h.q.GetDelivery(ctx, id)
	if err != nil {
		return err
	}
	result := db.FinishDeliveryParams{ID: id, Status: "sent"}
	c, err := h.connector(d.Network)
	if err == nil {
		var externalID string
		externalID, err = c.Send(ctx, connector.Outgoing{Ref: id, ConversationID: d.ConversationExternalID, Body: d.Body})
		result.ExternalID = optional(externalID)
	}
	if err != nil {
		result.Status, result.Error, result.ExternalID = "failed", err.Error(), nil
	}
	ctx = context.WithoutCancel(ctx) // Record the result during a shutdown too.
	if err := h.q.FinishDelivery(ctx, result); err != nil {
		return err
	}
	h.messageChanged(ctx, d.MessageID)
	return nil
}

// releaseArgs holds the planned time. If the time in the database is different,
// the user changed it and this job is stale.
type releaseArgs struct {
	MessageID string    `json:"message_id"`
	At        time.Time `json:"at"`
}

func (releaseArgs) Kind() string { return "release_scheduled" }

func (h *Hub) scheduleRelease(ctx context.Context, tx pgx.Tx, messageID string, at time.Time) error {
	_, err := h.jobs.InsertTx(ctx, tx, releaseArgs{MessageID: messageID, At: at}, &river.InsertOpts{ScheduledAt: at})
	return err
}

type releaseWorker struct {
	river.WorkerDefaults[releaseArgs]
	hub *Hub
}

// Work moves a scheduled message to the send queues.
func (w *releaseWorker) Work(ctx context.Context, job *river.Job[releaseArgs]) error {
	if wait := time.Until(job.Args.At); wait > 0 {
		return river.JobSnooze(wait)
	}
	released := false
	err := w.hub.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		m, err := q.LockScheduled(ctx, job.Args.MessageID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !m.ScheduledAt.Equal(job.Args.At)) {
			return nil
		}
		if err != nil {
			return err
		}
		released = true
		return w.hub.release(ctx, tx, q, m, time.Since(job.Args.At) > maxLateness)
	})
	if err == nil && released {
		w.hub.messageChanged(ctx, job.Args.MessageID)
	}
	return err
}

func (h *Hub) release(ctx context.Context, tx pgx.Tx, q *db.Queries, m db.Message, tooLate bool) error {
	if err := q.ReleaseScheduled(ctx, db.ReleaseScheduledParams{ID: m.ID, SentAt: time.Now()}); err != nil {
		return err
	}
	if tooLate {
		return q.FailMessageDeliveries(ctx, db.FailMessageDeliveriesParams{
			MessageID: m.ID, Error: "Not sent: Tutti was off at the scheduled time.",
		})
	}
	deliveries, err := q.ListQueuedDeliveries(ctx, m.ID)
	if err != nil {
		return err
	}
	for _, d := range deliveries {
		if err := h.enqueueSend(ctx, tx, d.ID, d.Network); err != nil {
			return err
		}
	}
	return nil
}

// changeScheduled runs fn on a message that still waits.
func (h *Hub) changeScheduled(ctx context.Context, id string, fn func(tx pgx.Tx, q *db.Queries, m db.Message) error) error {
	target, err := h.q.GetMessageTarget(ctx, db.GetMessageTargetParams{OwnerID: ownerID, ID: id})
	if err != nil {
		return found(err, "message")
	}
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		m, err := q.LockScheduled(ctx, id)
		if err != nil {
			return found(err, "scheduled message")
		}
		return fn(tx, q, m)
	})
	if err == nil {
		h.bus.chat(target.PersonID, value(target.TeamID))
	}
	return err
}

// UpdateScheduled implements the API.
func (h *Hub) UpdateScheduled(ctx context.Context, r *tuttiv1.UpdateScheduledRequest) (*tuttiv1.UpdateScheduledResponse, error) {
	err := h.changeScheduled(ctx, r.MessageId, func(tx pgx.Tx, q *db.Queries, m db.Message) error {
		at := *m.ScheduledAt
		if r.SendAt != nil {
			var err error
			if at, err = checkSendAt(r.SendAt); err != nil {
				return err
			}
		}
		if r.Body != "" {
			if err := checkBody(r.Body); err != nil {
				return err
			}
			m.Body = r.Body
			if err := h.rewriteDeliveries(ctx, q, m); err != nil {
				return err
			}
		}
		if err := q.UpdateScheduled(ctx, db.UpdateScheduledParams{ID: m.ID, Body: m.Body, SendAt: at}); err != nil {
			return err
		}
		if r.SendNow {
			return h.release(ctx, tx, q, m, false)
		}
		if at.Equal(*m.ScheduledAt) {
			return nil
		}
		return h.scheduleRelease(ctx, tx, m.ID, at)
	})
	return &tuttiv1.UpdateScheduledResponse{}, err
}

func (h *Hub) rewriteDeliveries(ctx context.Context, q *db.Queries, m db.Message) error {
	deliveries, err := q.ListQueuedDeliveries(ctx, m.ID)
	if err != nil {
		return err
	}
	var team db.Team
	if m.TeamID != nil {
		if team, err = q.GetTeam(ctx, db.GetTeamParams{OwnerID: ownerID, ID: *m.TeamID}); err != nil {
			return err
		}
	}
	for _, d := range deliveries {
		body := m.Body
		if m.TeamID != nil {
			body = core.RelayBody(team.Tag, d.IsGroup, "", body)
		}
		if err := q.SetDeliveryBody(ctx, db.SetDeliveryBodyParams{ID: d.ID, Body: body}); err != nil {
			return err
		}
	}
	return nil
}

// CancelScheduled implements the API.
func (h *Hub) CancelScheduled(ctx context.Context, r *tuttiv1.CancelScheduledRequest) (*tuttiv1.CancelScheduledResponse, error) {
	err := h.changeScheduled(ctx, r.MessageId, func(_ pgx.Tx, q *db.Queries, m db.Message) error {
		if err := q.DropDeliveries(ctx, m.ID); err != nil {
			return err
		}
		return q.DropMessage(ctx, m.ID)
	})
	return &tuttiv1.CancelScheduledResponse{}, err
}
