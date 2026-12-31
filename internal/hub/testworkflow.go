package hub

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// A test offers this number of messages, of the last month.
const testMessages = 20

// ListTestMessages implements the API.
func (h *Hub) ListTestMessages(ctx context.Context, r *tuttiv1.ListTestMessagesRequest) (*tuttiv1.ListTestMessagesResponse, error) {
	p, err := h.openWorkflow(ctx, r.Workflow)
	if err != nil {
		return nil, err
	}
	messages, err := h.messagesForTest(ctx, db.Workflow(p))
	return &tuttiv1.ListTestMessagesResponse{Messages: messages}, err
}

// messagesForTest returns the last messages that can start a workflow, the
// newest first.
func (h *Hub) messagesForTest(ctx context.Context, wf db.Workflow) ([]*tuttiv1.Message, error) {
	plan, err := readPlan(wf)
	if err != nil {
		return nil, err
	}
	networks := plan.Networks
	if len(networks) == 0 {
		networks = []string{wf.Network}
	}
	personID, err := h.workflowPerson(ctx, wf)
	if err != nil {
		return nil, err
	}
	const rows = 2 * testMessages // Some of them are of the user.
	var messages []*tuttiv1.Message
	switch {
	case wf.TeamID != nil:
		messages, err = h.teamMessages(ctx, db.ListTeamMessagesParams{TeamIds: []string{*wf.TeamID}, MaxRows: rows, Replies: true})
	case personID != "":
		messages, err = h.personMessages(ctx, db.ListPersonMessagesParams{PersonID: personID, Networks: networks, MaxRows: rows, Replies: true})
	case byMessage(plan):
		messages, err = h.messagesOfPersons(ctx, networks, rows)
	default:
		return nil, precondition("this workflow reads many chats, so a test with one message does not exist")
	}
	messages = slices.DeleteFunc(messages, func(m *tuttiv1.Message) bool { return m.FromMe || m.Deleted || m.AuthorDeleted || m.Notice })
	return messages[:min(len(messages), testMessages)], err
}

// messagesOfPersons returns the last messages of the persons that the assistant
// can read, on some networks.
func (h *Hub) messagesOfPersons(ctx context.Context, networks []string, limit int) ([]*tuttiv1.Message, error) {
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return nil, err
	}
	chats, err := h.chatsSince(ctx, s, hidden, networks, time.Now().AddDate(0, -1, 0), messagesOfOne)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, c := range chats {
		if c.GetPersonId() != "" {
			ids = append(ids, c.ids...)
		}
	}
	slices.SortFunc(ids, func(a, b string) int { return strings.Compare(b, a) }) // An ID holds its time.
	return h.loadMessages(ctx, ids[:min(len(ids), limit)])
}

// TestWorkflow implements the API.
func (h *Hub) TestWorkflow(ctx context.Context, r *tuttiv1.TestWorkflowRequest) (*tuttiv1.TestWorkflowResponse, error) {
	p, err := h.openWorkflow(ctx, r.Workflow)
	if err != nil {
		return nil, err
	}
	wf := db.Workflow(p)
	messages, err := h.messagesForTest(ctx, wf)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(messages, func(m *tuttiv1.Message) bool { return m.Id == r.MessageId }) {
		return nil, found(pgx.ErrNoRows, "message for this test")
	}
	old, err := h.message(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	source := &old
	if !byMessage(r.Workflow.GetPlan()) {
		source = nil
	}
	t, err := h.workflowTask(ctx, wf, source)
	if err != nil {
		return nil, err
	}
	t.until, t.place = old.Message, view{space: value(wf.SpaceID)} // The user reads the result, so it has no more than the page.
	run := h.testTask(withView(ctx, t.place), t)
	run.Source, run.SourceAt = old.Body, old.SentAt
	if t.teamID == "" {
		to, err := h.answerIdentity(ctx, old.personID, t.network, old.Id)
		if err != nil {
			return nil, err
		}
		run.To, run.SourceFrom = protoIdentity(to), protoIdentity(to)
	}
	return &tuttiv1.TestWorkflowResponse{Run: run}, nil
}

// testTask does the steps of a task until its end, or until it needs an answer.
// It sends nothing and stores nothing.
func (h *Hub) testTask(ctx context.Context, t task) *tuttiv1.WorkflowRun {
	run := &tuttiv1.WorkflowRun{WorkflowName: t.name, Network: t.network, CreatedAt: timestamppb.Now()}
	st := runState{Instructions: t.instructions}
	var steps []runStep
	end := func(status, problem string, last runStep) *tuttiv1.WorkflowRun {
		run.Status, run.Error, run.Steps = runStatus[status], problem, listSteps(append(steps, last))
		return run
	}
	for {
		now, err := h.nextTurn(ctx, t, &st, &steps, func() error { return nil })
		switch {
		case err != nil:
			return end("failed", plain(err), failedStep(t.destination(), err))
		case now.ignored:
			return end("skipped", "", runStep{Title: "This message does not start the workflow", Status: stepStopped})
		case now.gaveUp != "":
			return end("stopped", now.gaveUp, runStep{Title: t.destination(), Status: stepStopped})
		case now.wait > 0:
			return end("paused", "", runStep{Title: waitForAnswer, Detail: core.InWords(now.wait) + " at most. The test ends here", Status: stepWaits})
		case now.last && now.isEmpty():
			return end("skipped", "", runStep{Title: t.destination(), Status: stepStopped})
		case now.last:
			run.Body = now.body
			return end("waiting", "", runStep{Title: t.destination(), Status: stepNotStarted})
		}
		steps = append(steps, runStep{Title: t.action(now), Detail: cmp.Or(now.body, now.step.GetFileName()), Status: stepNotStarted})
	}
}
