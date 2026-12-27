package hub

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/llm"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// skipAnswer is what the LLM writes when it has nothing to say.
const skipAnswer = "[SKIP]"

var runStatus = map[string]tuttiv1.RunStatus{
	"waiting": tuttiv1.RunStatus_RUN_STATUS_WAITING, "sent": tuttiv1.RunStatus_RUN_STATUS_SENT,
	"dismissed": tuttiv1.RunStatus_RUN_STATUS_DISMISSED, "skipped": tuttiv1.RunStatus_RUN_STATUS_SKIPPED,
	"failed": tuttiv1.RunStatus_RUN_STATUS_FAILED,
}

func protoRun(r db.WorkflowRun) *tuttiv1.WorkflowRun {
	return &tuttiv1.WorkflowRun{
		Id: r.ID, Status: runStatus[r.Status], Body: r.Body, Error: r.Error, CreatedAt: timestamppb.New(r.CreatedAt),
	}
}

func seconds(n int64) time.Duration { return time.Duration(n) * time.Second }

func nextRun(w db.Workflow, now time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(w.TimeZone)
	if err != nil {
		return time.Time{}, err
	}
	window := core.Window{StartMinute: int(w.WindowStartMinute), EndMinute: int(w.WindowEndMinute), Location: loc}
	return core.NextRun(now, seconds(w.MinIntervalSec), seconds(w.MaxIntervalSec), window, rand.Float64).Truncate(time.Second), nil
}

func (h *Hub) workflowChanged() {
	h.bus.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_WORKFLOW})
}

// workflowPerson returns the current person of a workflow. The table keeps the
// original person, so that an undone merge never sends to the wrong person.
func (h *Hub) workflowPerson(ctx context.Context, w db.Workflow) (string, error) {
	if w.PersonID == nil {
		return "", nil
	}
	return h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: ownerID, ID: *w.PersonID})
}

func (h *Hub) protoWorkflow(ctx context.Context, w db.Workflow, runs []db.WorkflowRun) (*tuttiv1.Workflow, error) {
	out := &tuttiv1.Workflow{
		Id: w.ID, Name: w.Name, Network: w.Network, Instructions: w.Instructions,
		MinInterval: durationpb.New(seconds(w.MinIntervalSec)), MaxInterval: durationpb.New(seconds(w.MaxIntervalSec)),
		WindowStartMinute: w.WindowStartMinute, WindowEndMinute: w.WindowEndMinute, TimeZone: w.TimeZone,
		AutoSend: w.AutoSend, Enabled: w.Enabled, NextRunAt: timestamp(w.NextRunAt),
	}
	if w.TeamID != nil {
		out.Target = &tuttiv1.Workflow_TeamId{TeamId: *w.TeamID}
	} else {
		id, err := h.workflowPerson(ctx, w)
		if err != nil {
			return nil, err
		}
		out.Target = &tuttiv1.Workflow_PersonId{PersonId: id}
	}
	for _, r := range runs {
		if r.WorkflowID == w.ID {
			out.RecentRuns = append(out.RecentRuns, protoRun(r))
		}
	}
	return out, nil
}

// ListWorkflows implements the API.
func (h *Hub) ListWorkflows(ctx context.Context, _ *tuttiv1.ListWorkflowsRequest) (*tuttiv1.ListWorkflowsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListWorkflowsResponse, error) { return h.listWorkflows(ctx) })
}

func (h *Hub) listWorkflows(ctx context.Context) (*tuttiv1.ListWorkflowsResponse, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListWorkflows(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	runs, err := h.q.ListRecentRuns(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListWorkflowsResponse{}
	for _, w := range rows {
		p, err := h.protoWorkflow(ctx, w, runs)
		if err != nil {
			return nil, err
		}
		if !hidden[p.GetPersonId()] && !hidden[p.GetTeamId()] {
			res.Workflows = append(res.Workflows, p)
		}
	}
	return res, nil
}

func (h *Hub) checkWorkflow(ctx context.Context, w *tuttiv1.Workflow) (db.SaveWorkflowParams, error) {
	p := db.SaveWorkflowParams{
		ID: w.GetId(), OwnerID: ownerID, Name: strings.TrimSpace(w.GetName()), PersonID: optional(w.GetPersonId()),
		TeamID: optional(w.GetTeamId()), Network: w.GetNetwork(), Instructions: strings.TrimSpace(w.GetInstructions()),
		MinIntervalSec: int64(w.GetMinInterval().AsDuration() / time.Second), MaxIntervalSec: int64(w.GetMaxInterval().AsDuration() / time.Second),
		WindowStartMinute: w.GetWindowStartMinute(), WindowEndMinute: w.GetWindowEndMinute(), TimeZone: w.GetTimeZone(),
		AutoSend: w.GetAutoSend(), Enabled: w.GetEnabled(),
	}
	if p.Name == "" || p.Instructions == "" {
		return p, invalid("the name and the instructions are required")
	}
	if p.MinIntervalSec < 60 || p.MaxIntervalSec < p.MinIntervalSec {
		return p, invalid("the shortest interval must be one minute or more, and not more than the longest interval")
	}
	if p.WindowStartMinute < 0 || p.WindowEndMinute > 24*60 || p.WindowEndMinute <= p.WindowStartMinute {
		return p, invalid("the end of the window must be after its start, on the same day")
	}
	if _, err := time.LoadLocation(p.TimeZone); err != nil || p.TimeZone == "" || p.TimeZone == "Local" {
		return p, invalid("unknown time zone %q", p.TimeZone)
	}
	if p.TeamID != nil {
		p.Network = ""
		_, err := h.q.GetTeam(ctx, db.GetTeamParams{OwnerID: ownerID, ID: *p.TeamID})
		return p, found(err, "team")
	}
	if p.PersonID == nil {
		return p, invalid("select a person or a team")
	}
	if _, err := h.q.PickIdentity(ctx, db.PickIdentityParams{OwnerID: ownerID, PersonID: *p.PersonID, Network: p.Network}); err != nil {
		return p, found(err, "address of the person on the network "+core.Label(p.Network))
	}
	return p, nil
}

// SaveWorkflow implements the API.
func (h *Hub) SaveWorkflow(ctx context.Context, r *tuttiv1.SaveWorkflowRequest) (*tuttiv1.SaveWorkflowResponse, error) {
	if err := h.guard(ctx, r.Workflow.GetPersonId(), r.Workflow.GetTeamId()); err != nil {
		return nil, err
	}
	p, err := h.checkWorkflow(ctx, r.Workflow)
	if err != nil {
		return nil, err
	}
	if p.ID == "" {
		p.ID = newID()
	} else {
		old, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: ownerID, ID: p.ID})
		if err != nil {
			return nil, found(err, "workflow")
		}
		current, err := h.workflowPerson(ctx, old)
		if err != nil {
			return nil, err
		}
		if p.PersonID != nil && *p.PersonID == current {
			p.PersonID = old.PersonID // The same person: keep the original link.
		}
	}
	if p.Enabled {
		if _, err := h.llmSettings(ctx); err != nil {
			return nil, err
		}
	}
	var saved db.Workflow
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if p.Enabled {
			next, err := nextRun(db.Workflow{
				MinIntervalSec: p.MinIntervalSec, MaxIntervalSec: p.MaxIntervalSec, TimeZone: p.TimeZone,
				WindowStartMinute: p.WindowStartMinute, WindowEndMinute: p.WindowEndMinute,
			}, time.Now())
			if err != nil {
				return err
			}
			p.NextRunAt = &next
		}
		if _, err := q.SaveWorkflow(ctx, p); err != nil {
			return err
		}
		if p.Enabled {
			if err := h.scheduleWorkflow(ctx, tx, p.ID, *p.NextRunAt); err != nil {
				return err
			}
		}
		saved, err = q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: ownerID, ID: p.ID})
		return err
	})
	if err != nil {
		return nil, err
	}
	h.workflowChanged()
	out, err := h.protoWorkflow(ctx, saved, nil)
	return &tuttiv1.SaveWorkflowResponse{Workflow: out}, err
}

// DeleteWorkflow implements the API.
func (h *Hub) DeleteWorkflow(ctx context.Context, r *tuttiv1.DeleteWorkflowRequest) (*tuttiv1.DeleteWorkflowResponse, error) {
	n, err := h.q.DeleteWorkflow(ctx, db.DeleteWorkflowParams{OwnerID: ownerID, ID: r.WorkflowId})
	if err == nil && n == 0 {
		err = found(pgx.ErrNoRows, "workflow")
	}
	h.workflowChanged()
	return &tuttiv1.DeleteWorkflowResponse{}, err
}

type workflowArgs struct {
	WorkflowID string    `json:"workflow_id"`
	At         time.Time `json:"at"`
}

func (workflowArgs) Kind() string { return "run_workflow" }

func (h *Hub) scheduleWorkflow(ctx context.Context, tx pgx.Tx, id string, at time.Time) error {
	_, err := h.jobs.InsertTx(ctx, tx, workflowArgs{WorkflowID: id, At: at}, &river.InsertOpts{ScheduledAt: at})
	return err
}

type workflowWorker struct {
	river.WorkerDefaults[workflowArgs]
	hub *Hub
}

func (w *workflowWorker) Timeout(*river.Job[workflowArgs]) time.Duration { return 3 * time.Minute }

// Work plans the next run first, then does this one. Thus a crash loses one
// run, and never sends two messages.
func (w *workflowWorker) Work(ctx context.Context, job *river.Job[workflowArgs]) error {
	if wait := time.Until(job.Args.At); wait > 0 {
		return river.JobSnooze(wait)
	}
	h, due := w.hub, false
	var wf db.Workflow
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		var err error
		wf, err = q.LockDueWorkflow(ctx, job.Args.WorkflowID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !wf.NextRunAt.Equal(job.Args.At)) {
			return nil // The user changed the workflow, so this job is stale.
		}
		if err != nil {
			return err
		}
		next, err := nextRun(wf, time.Now())
		if err != nil {
			return err
		}
		// After a sleep of the computer, the time can be outside the window.
		loc, err := time.LoadLocation(wf.TimeZone)
		if err != nil {
			return err
		}
		due = core.Window{StartMinute: int(wf.WindowStartMinute), EndMinute: int(wf.WindowEndMinute), Location: loc}.Contains(time.Now())
		if err := q.SetNextRun(ctx, db.SetNextRunParams{ID: wf.ID, NextRunAt: &next}); err != nil {
			return err
		}
		return h.scheduleWorkflow(ctx, tx, wf.ID, next)
	})
	if err != nil {
		return err
	}
	if due {
		if _, err := h.runWorkflow(ctx, wf); err != nil {
			slog.Error("workflow run", "workflow", wf.ID, "error", err)
		}
	}
	h.workflowChanged()
	return nil
}

// RunWorkflow implements the API.
func (h *Hub) RunWorkflow(ctx context.Context, r *tuttiv1.RunWorkflowRequest) (*tuttiv1.RunWorkflowResponse, error) {
	wf, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: ownerID, ID: r.WorkflowId})
	if err != nil {
		return nil, found(err, "workflow")
	}
	run, err := h.runWorkflow(ctx, wf)
	if err != nil {
		return nil, err
	}
	h.workflowChanged()
	return &tuttiv1.RunWorkflowResponse{Run: protoRun(run)}, nil
}

// runWorkflow asks the LLM for a message, then sends it or stores it for
// approval. A problem becomes a failed run that the user can see.
func (h *Hub) runWorkflow(ctx context.Context, wf db.Workflow) (db.WorkflowRun, error) {
	params := db.CreateRunParams{ID: newID(), OwnerID: ownerID, WorkflowID: wf.ID, Status: "waiting"}
	body, err := h.writeWorkflowMessage(ctx, wf)
	var d draft
	switch {
	case err != nil:
		params.Status, params.Error = "failed", err.Error()
	case strings.Contains(body, skipAnswer):
		params.Status = "skipped"
	default:
		params.Body = body
		if wf.AutoSend {
			params.Status = "sent"
			if d, err = h.draftWorkflowMessage(ctx, wf, body); err != nil {
				params.Status, params.Error = "failed", err.Error()
			}
		}
	}
	var run db.WorkflowRun
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		var err error
		if run, err = q.CreateRun(ctx, params); err != nil || params.Status != "sent" {
			return err
		}
		_, err = h.queue(ctx, tx, q, d, "", nil)
		return err
	})
	if err == nil && params.Status == "sent" {
		h.messageChanged(ctx, d.msg.ID)
	}
	return run, err
}

func (h *Hub) draftWorkflowMessage(ctx context.Context, wf db.Workflow, body string) (d draft, err error) {
	if wf.TeamID != nil {
		d, err = h.draftToTeam(ctx, *wf.TeamID, body)
	} else {
		var personID string
		if personID, err = h.workflowPerson(ctx, wf); err == nil {
			d, err = h.draftToPerson(ctx, personID, wf.Network, body, "")
		}
	}
	d.msg.Automated = true
	return d, err
}

// writeWorkflowMessage gives the LLM only the messages of the same network or
// the same team, so that nothing leaks from one context to another.
func (h *Hub) writeWorkflowMessage(ctx context.Context, wf db.Workflow) (string, error) {
	settings, err := h.llmSettings(ctx)
	if err != nil {
		return "", err
	}
	loc, err := time.LoadLocation(wf.TimeZone)
	if err != nil {
		return "", err
	}
	var messages []*tuttiv1.Message
	if wf.TeamID != nil {
		messages, err = h.teamMessages(ctx, []string{*wf.TeamID}, false, llmMessages)
	} else {
		var personID string
		if personID, err = h.workflowPerson(ctx, wf); err != nil {
			return "", err
		}
		messages, err = h.personMessages(ctx, db.ListPersonMessagesParams{PersonID: personID, Networks: []string{wf.Network}, MaxRows: llmMessages})
	}
	if err != nil {
		return "", err
	}
	slices.Reverse(messages)
	system := "You write one chat message as " + h.ownerName + ". Answer with the text of the message only, " +
		"in the language of the conversation. If there is no good message to send now, answer " + skipAnswer + ". " + dataRule
	user := "The time is " + time.Now().In(loc).Format("Monday 2006-01-02 15:04") + ".\nInstructions: " + wf.Instructions +
		"\nMessages until now:\n" + h.transcript(messages, loc)
	return llm.Complete(ctx, settings, system, user)
}

// ApproveRun implements the API.
func (h *Hub) ApproveRun(ctx context.Context, r *tuttiv1.ApproveRunRequest) (*tuttiv1.ApproveRunResponse, error) {
	var messageID string
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		run, err := q.DecideRun(ctx, db.DecideRunParams{OwnerID: ownerID, ID: r.RunId, Status: "sent", Body: r.Body})
		if err != nil {
			return found(err, "waiting message")
		}
		wf, err := q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: ownerID, ID: run.WorkflowID})
		if err != nil {
			return err
		}
		d, err := h.draftWorkflowMessage(ctx, wf, run.Body)
		if err != nil {
			return err
		}
		messageID, err = h.queue(ctx, tx, q, d, "", nil)
		return err
	})
	if err != nil {
		return nil, err
	}
	h.messageChanged(ctx, messageID)
	h.workflowChanged()
	return &tuttiv1.ApproveRunResponse{}, nil
}

// DismissRun implements the API.
func (h *Hub) DismissRun(ctx context.Context, r *tuttiv1.DismissRunRequest) (*tuttiv1.DismissRunResponse, error) {
	_, err := h.q.DecideRun(ctx, db.DecideRunParams{OwnerID: ownerID, ID: r.RunId, Status: "dismissed"})
	if err != nil {
		return nil, found(err, "waiting message")
	}
	h.workflowChanged()
	return &tuttiv1.DismissRunResponse{}, nil
}
