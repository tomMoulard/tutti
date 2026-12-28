package hub

import (
	"context"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/tomMoulard/tutti/internal/connector"
)

// Ingest gives an event to the hub, as a network does.
func (h *Hub) Ingest(ctx context.Context, network string, e connector.Event) error {
	return h.ingest(ctx, network, e)
}

func job[A river.JobArgs](attempt int, args A) *river.Job[A] {
	return &river.Job[A]{JobRow: &rivertype.JobRow{Attempt: attempt}, Args: args}
}

// The jobs of the queue, for a test that calls them with a fault.

func (h *Hub) WorkSend(ctx context.Context, delivery string, attempt int) error {
	return (&sendWorker{hub: h}).Work(ctx, job(attempt, sendArgs{delivery}))
}

func (h *Hub) WorkRelease(ctx context.Context, message string, at time.Time) error {
	return (&releaseWorker{hub: h}).Work(ctx, job(1, releaseArgs{message, at}))
}

func (h *Hub) WorkRemind(ctx context.Context, message string, at time.Time) error {
	return (&remindWorker{hub: h}).Work(ctx, job(1, remindArgs{message, at}))
}

func (h *Hub) WorkWorkflow(ctx context.Context, workflow string, at time.Time) error {
	return (&workflowWorker{hub: h}).Work(ctx, job(1, workflowArgs{workflow, at}))
}

func (h *Hub) WorkTrigger(ctx context.Context, workflow, message string) error {
	return (&triggerWorker{hub: h}).Work(ctx, job(1, triggerArgs{workflow, message}))
}

func (h *Hub) Answer(ctx context.Context, message string) error { return h.answer(ctx, message) }
