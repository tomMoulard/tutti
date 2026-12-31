package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"google.golang.org/protobuf/encoding/protojson"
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
		Network: r.Network, WorkflowId: value(r.WorkflowID), Steps: protoSteps(r.Steps),
	}
}

// runStep is one line in the log of a run. The database keeps it as JSON.
type runStep struct {
	Title  string             `json:"title"`
	Detail string             `json:"detail,omitempty"`
	Status tuttiv1.StepStatus `json:"status"`
}

func readSteps(text []byte) []runStep {
	var steps []runStep
	_ = json.Unmarshal(text, &steps) // The hub wrote it. An error gives no steps.
	return steps
}

func protoSteps(text []byte) []*tuttiv1.RunStep {
	var out []*tuttiv1.RunStep
	for _, s := range readSteps(text) {
		out = append(out, &tuttiv1.RunStep{Title: s.Title, Detail: s.Detail, Status: s.Status})
	}
	return out
}

// readPlan ignores a field that a newer version wrote.
func readPlan(w db.Workflow) (*tuttiv1.WorkflowPlan, error) {
	out := &tuttiv1.WorkflowPlan{}
	if len(w.Plan) == 0 {
		return out, nil
	}
	err := protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(w.Plan, out)
	return out, err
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
	return h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: *w.PersonID})
}

func (h *Hub) protoWorkflow(ctx context.Context, w db.Workflow, runs []db.WorkflowRun) (*tuttiv1.Workflow, error) {
	plan, err := readPlan(w)
	if err != nil {
		return nil, err
	}
	out := &tuttiv1.Workflow{
		Plan: plan, Id: w.ID, Name: w.Name, Network: w.Network, Instructions: w.Instructions,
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
		if value(r.WorkflowID) == w.ID {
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
	shows, err := h.showsWork(ctx)
	if err != nil {
		return nil, err
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListWorkflows(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	runs, err := h.q.ListRecentRuns(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	runs = slices.DeleteFunc(runs, func(r db.WorkflowRun) bool { return closed.hasRun(r.Accounts, value(r.TeamID)) })
	res := &tuttiv1.ListWorkflowsResponse{}
	for _, w := range rows {
		if !shows(w.SpaceID) {
			continue
		}
		p, err := h.protoWorkflow(ctx, w, runs)
		if err != nil {
			return nil, err
		}
		if !hidden[p.GetPersonId()] && !hidden[p.GetTeamId()] {
			res.Workflows = append(res.Workflows, p)
		}
	}
	waiting, err := h.runs(ctx, true)
	for _, r := range waiting {
		if r.WorkflowId == "" {
			res.Waiting = append(res.Waiting, r)
		}
	}
	return res, err
}

// runs returns the log that this request can see.
func (h *Hub) runs(ctx context.Context, onlyWaiting bool) ([]*tuttiv1.WorkflowRun, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	shows, err := h.showsWork(ctx)
	if err != nil {
		return nil, err
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListRuns(ctx, db.ListRunsParams{OwnerID: h.ownerID, OnlyWaiting: onlyWaiting})
	if err != nil {
		return nil, err
	}
	var out []*tuttiv1.WorkflowRun
	for _, r := range rows {
		if closed.hasRun(r.Accounts, value(r.TeamID)) || r.WorkflowID != nil && !shows(r.SpaceID) {
			continue
		}
		run := &tuttiv1.WorkflowRun{
			Id: r.ID, Status: runStatus[r.Status], Body: r.Body, Error: r.Error, CreatedAt: timestamppb.New(r.CreatedAt),
			WorkflowName: r.WorkflowName, WorkflowId: value(r.WorkflowID), Network: r.Network, Steps: protoSteps(r.Steps), Source: r.Source,
		}
		if r.WorkflowID == nil {
			run.WorkflowName = "Assistant"
		}
		if r.TeamID != nil {
			t, err := h.q.GetTeam(ctx, db.GetTeamParams{OwnerID: h.ownerID, ID: *r.TeamID})
			if err != nil {
				return nil, err
			}
			run.Target, run.TargetName = &tuttiv1.WorkflowRun_TeamId{TeamId: t.ID}, t.Name
		} else if r.PersonID != nil {
			id, err := h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: *r.PersonID})
			if err != nil {
				return nil, err
			}
			p, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: id})
			if err != nil {
				return nil, err
			}
			run.Target, run.TargetName = &tuttiv1.WorkflowRun_PersonId{PersonId: id}, p.Name
		}
		if !hidden[run.GetPersonId()] && !hidden[run.GetTeamId()] {
			out = append(out, run)
		}
	}
	return out, nil
}

// ListRuns implements the API.
func (h *Hub) ListRuns(ctx context.Context, _ *tuttiv1.ListRunsRequest) (*tuttiv1.ListRunsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListRunsResponse, error) {
		runs, err := h.runs(ctx, false)
		return &tuttiv1.ListRunsResponse{Runs: runs}, err
	})
}

// StopWorkflows implements the API.
func (h *Hub) StopWorkflows(ctx context.Context, _ *tuttiv1.StopWorkflowsRequest) (*tuttiv1.StopWorkflowsResponse, error) {
	err := h.q.StopWorkflows(ctx, h.ownerID)
	h.workflowChanged()
	return &tuttiv1.StopWorkflowsResponse{}, err
}

const (
	maxSteps    = 10
	maxNoAnswer = 30 * 24 * time.Hour
)

func checkPlan(p *tuttiv1.WorkflowPlan) ([]byte, error) {
	if p == nil {
		p = &tuttiv1.WorkflowPlan{}
	}
	if tuttiv1.TriggerKind_name[int32(p.Trigger)] == "" {
		return nil, invalid("unknown trigger")
	}
	if d := p.NoAnswerAfter.AsDuration(); p.Trigger == tuttiv1.TriggerKind_TRIGGER_KIND_NO_ANSWER && (d < time.Minute || d > maxNoAnswer) {
		return nil, invalid("the time without an answer must be one minute to 30 days")
	}
	if len(p.Steps) > maxSteps {
		return nil, invalid("a workflow can have %d steps", maxSteps)
	}
	for _, s := range p.Steps {
		if s.Kind == tuttiv1.StepKind_STEP_KIND_UNSPECIFIED || tuttiv1.StepKind_name[int32(s.Kind)] == "" {
			return nil, invalid("a step has an unknown kind")
		}
		if strings.TrimSpace(s.Text) == "" && s.Kind != tuttiv1.StepKind_STEP_KIND_CALENDAR {
			return nil, invalid("a step has no text")
		}
		if s.Kind == tuttiv1.StepKind_STEP_KIND_WEB {
			if u, err := url.Parse(s.Text); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				return nil, invalid("%q is not a web address", s.Text)
			}
		}
	}
	return protojson.Marshal(p)
}

func (h *Hub) checkWorkflow(ctx context.Context, w *tuttiv1.Workflow) (db.SaveWorkflowParams, error) {
	p := db.SaveWorkflowParams{
		ID: w.GetId(), OwnerID: h.ownerID, Name: strings.TrimSpace(w.GetName()), PersonID: optional(w.GetPersonId()),
		TeamID: optional(w.GetTeamId()), Network: w.GetNetwork(), Instructions: strings.TrimSpace(w.GetInstructions()),
		MinIntervalSec: int64(w.GetMinInterval().AsDuration() / time.Second), MaxIntervalSec: int64(w.GetMaxInterval().AsDuration() / time.Second),
		WindowStartMinute: w.GetWindowStartMinute(), WindowEndMinute: w.GetWindowEndMinute(), TimeZone: w.GetTimeZone(),
		AutoSend: w.GetAutoSend(), Enabled: w.GetEnabled(),
	}
	var err error
	if p.Plan, err = checkPlan(w.GetPlan()); err != nil {
		return p, err
	}
	if id := w.GetPlan().GetModelId(); id != "" {
		if _, err := h.llmSettings(ctx, id); err != nil {
			return p, err
		}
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
		_, err := h.q.GetTeam(ctx, db.GetTeamParams{OwnerID: h.ownerID, ID: *p.TeamID})
		return p, found(err, "team")
	}
	if p.PersonID == nil {
		return p, invalid("select a person or a team")
	}
	if _, err := h.pickIdentity(ctx, *p.PersonID, p.Network, ""); err != nil {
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
		space, err := h.openSpace(ctx)
		if err != nil {
			return nil, err
		}
		p.SpaceID = optional(space)
	} else {
		old, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: h.ownerID, ID: p.ID})
		if err != nil {
			return nil, found(err, "workflow")
		}
		if err := h.guardWork(ctx, old.SpaceID); err != nil {
			return nil, err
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
		if _, err := h.llmSettings(ctx, r.Workflow.GetPlan().GetModelId()); err != nil {
			return nil, err
		}
	}
	var saved db.Workflow
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		byTime := r.Workflow.GetPlan().GetTrigger() == tuttiv1.TriggerKind_TRIGGER_KIND_UNSPECIFIED
		if p.Enabled && byTime {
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
		if p.NextRunAt != nil {
			if err := h.scheduleWorkflow(ctx, tx, p.ID, *p.NextRunAt); err != nil {
				return err
			}
		}
		saved, err = q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: h.ownerID, ID: p.ID})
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
	n, err := h.q.DeleteWorkflow(ctx, db.DeleteWorkflowParams{OwnerID: h.ownerID, ID: r.WorkflowId})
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
	return h.insert(ctx, tx, workflowArgs{WorkflowID: id, At: at}, river.InsertOpts{ScheduledAt: at})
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
		if _, err := h.runWorkflow(ctx, wf, nil); err != nil {
			slog.Error("workflow run", "workflow", wf.ID, "error", err)
		}
	}
	h.workflowChanged()
	return nil
}

// triggerArgs is a message that can start a workflow.
type triggerArgs struct {
	WorkflowID string `json:"workflow_id"`
	MessageID  string `json:"message_id"`
}

func (triggerArgs) Kind() string { return "trigger_workflow" }

type triggerWorker struct {
	river.WorkerDefaults[triggerArgs]
	hub *Hub
}

func (w *triggerWorker) Timeout(*river.Job[triggerArgs]) time.Duration { return 3 * time.Minute }

// Work runs a workflow because of a message. A crash loses one run, and never
// sends two messages.
func (w *triggerWorker) Work(ctx context.Context, job *river.Job[triggerArgs]) error {
	h := w.hub
	wf, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: h.ownerID, ID: job.Args.WorkflowID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !wf.Enabled) {
		return nil
	}
	if err != nil {
		return err
	}
	plan, err := readPlan(wf)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(wf.TimeZone)
	if err != nil {
		return err
	}
	ctx = withView(ctx, workView(wf))
	window := core.Window{StartMinute: int(wf.WindowStartMinute), EndMinute: int(wf.WindowEndMinute), Location: loc}
	if wait := window.Wait(time.Now()); wait > 0 {
		return river.JobSnooze(wait)
	}
	m, err := h.message(ctx, job.Args.MessageID)
	if err != nil {
		return err
	}
	if closed, err := h.closed(ctx); err != nil || closed.has(m.AccountId, m.TeamId) {
		return err // The message is in a different space.
	}
	if forTheLast(plan) {
		// An answer, or a newer message, has its own job.
		if newer, err := h.q.HasNewerMessage(ctx, m.Id); err != nil || newer {
			return err
		}
	}
	if _, err := h.runWorkflow(ctx, wf, m.Message); err != nil {
		slog.Error("workflow run", "workflow", wf.ID, "error", err)
	}
	h.workflowChanged()
	return nil
}

// forTheLast tells that a run for a message is only for the last message of
// the chat.
func forTheLast(plan *tuttiv1.WorkflowPlan) bool {
	return plan.Trigger == tuttiv1.TriggerKind_TRIGGER_KIND_NO_ANSWER || readsTheChat(plan)
}

// readsTheChat tells that each run for a message reads the same last messages.
// Then one run is sufficient for the messages that a person writes in a row,
// and a second run gives the same answer a second time.
func readsTheChat(plan *tuttiv1.WorkflowPlan) bool {
	return plan.Trigger == tuttiv1.TriggerKind_TRIGGER_KIND_MESSAGE && plan.About == "" && !plan.OnlyNewMessage
}

// RunWorkflow implements the API.
func (h *Hub) RunWorkflow(ctx context.Context, r *tuttiv1.RunWorkflowRequest) (*tuttiv1.RunWorkflowResponse, error) {
	wf, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: h.ownerID, ID: r.WorkflowId})
	if err != nil {
		return nil, found(err, "workflow")
	}
	if err := h.guardWork(ctx, wf.SpaceID); err != nil {
		return nil, err
	}
	personID, err := h.workflowPerson(ctx, wf)
	if err != nil {
		return nil, err
	}
	if err := h.guard(ctx, personID, value(wf.TeamID)); err != nil {
		return nil, err
	}
	accounts, err := h.taskAccounts(withView(ctx, workView(wf)), task{personID: personID, network: wf.Network})
	if err != nil {
		return nil, err
	}
	if err := h.guardRun(ctx, accounts, value(wf.TeamID)); err != nil {
		return nil, err
	}
	run, err := h.runWorkflow(ctx, wf, nil)
	if err != nil {
		return nil, err
	}
	h.workflowChanged()
	return &tuttiv1.RunWorkflowResponse{Run: protoRun(run)}, nil
}

// task is one message for the LLM to write.
type task struct {
	workflowID *string
	name       string
	// personID is the original person of a workflow, see workflowPerson.
	personID, teamID, network string
	instructions              string
	plan                      *tuttiv1.WorkflowPlan
	source                    *tuttiv1.Message // The message that started the task, or nil.
	loc                       *time.Location
	place                     view // Where the task reads and writes.
	autoSend                  bool
	// onlyLast tells that a newer message in the chat of the source stops the
	// send, because this message has its own run.
	onlyLast bool
	// mustAsk returns a reason to wait for the user in spite of autoSend.
	mustAsk func(ctx context.Context, body string) (string, error)
}

func (h *Hub) runWorkflow(ctx context.Context, wf db.Workflow, source *tuttiv1.Message) (db.WorkflowRun, error) {
	loc, err := time.LoadLocation(wf.TimeZone)
	if err != nil {
		return db.WorkflowRun{}, err
	}
	plan, err := readPlan(wf)
	if err != nil {
		return db.WorkflowRun{}, err
	}
	return h.runTask(ctx, task{
		workflowID: &wf.ID, name: wf.Name, personID: value(wf.PersonID), teamID: value(wf.TeamID), network: wf.Network,
		instructions: wf.Instructions, plan: plan, source: source, loc: loc, autoSend: wf.AutoSend, place: workView(wf),
		onlyLast: source != nil && forTheLast(plan),
	})
}

func (t task) destination() string {
	if t.teamID != "" {
		return "Send to the team"
	}
	return "Send by " + core.Label(t.network)
}

// runTask asks the LLM for a message, then sends it or stores it for approval.
// A problem becomes a failed run that the user can see.
func (h *Hub) runTask(ctx context.Context, t task) (db.WorkflowRun, error) {
	ctx = withView(ctx, t.place)
	params := db.CreateRunParams{
		ID: newID(), OwnerID: h.ownerID, WorkflowID: t.workflowID, PersonID: optional(t.personID), TeamID: optional(t.teamID),
		Network: t.network, Status: "waiting",
	}
	if t.source != nil {
		params.MessageID = &t.source.Id
	}
	accounts, err := h.taskAccounts(ctx, t)
	params.Accounts = list(accounts)
	var body string
	var steps []runStep
	if err == nil {
		body, steps, err = h.writeTask(ctx, t)
	}
	last := runStep{Title: t.destination(), Status: tuttiv1.StepStatus_STEP_STATUS_WAITING}
	var d draft
	fail := func(err error) {
		params.Status, params.Error = "failed", connectMessage(err)
		last.Status, last.Detail = tuttiv1.StepStatus_STEP_STATUS_FAILED, params.Error
	}
	switch {
	case err != nil:
		fail(err)
	case body == "":
		params.Status, last.Status = "skipped", tuttiv1.StepStatus_STEP_STATUS_STOPPED
	default:
		params.Body = body
		if !t.autoSend {
			break
		}
		if t.onlyLast {
			// The model needs time to write. The run of the newer message answers.
			var newer bool
			if newer, err = h.q.HasNewerMessage(ctx, t.source.Id); err != nil {
				fail(err)
				break
			}
			if newer {
				params.Body, params.Status = "", "skipped"
				last.Status, last.Detail = tuttiv1.StepStatus_STEP_STATUS_STOPPED, "The chat got a newer message while the workflow wrote."
				break
			}
		}
		reason := ""
		if t.mustAsk != nil {
			if reason, err = t.mustAsk(ctx, body); err != nil {
				fail(err)
				break
			}
		}
		if reason != "" {
			last.Detail = reason
			break
		}
		params.Status, last.Status = "sent", tuttiv1.StepStatus_STEP_STATUS_DONE
		if d, err = h.draftTask(ctx, t, body); err != nil {
			fail(err)
		}
	}
	if params.Steps, err = json.Marshal(append(steps, last)); err != nil {
		return db.WorkflowRun{}, err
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
	if err != nil {
		return run, err
	}
	switch params.Status {
	case "sent":
		h.messageChanged(ctx, d.msg.ID)
	case "waiting", "failed":
		personID := ""
		if t.personID != "" {
			if personID, err = h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: t.personID}); err != nil {
				if params.Status == "failed" {
					return run, nil // The user sees the run. A second one is wrong.
				}
				return run, err
			}
		}
		n := newNews(core.NewsAssistant, t.network, personID, t.teamID, t.name+" waits for you", body)
		if params.Status == "failed" {
			n.kind, n.title, n.body = core.NewsWorkflow, t.name+" failed", params.Error
		}
		if t.teamID == "" {
			if x, err := h.pickLink(ctx, personID, t.network, ""); err == nil {
				n.accountID = x.accountID
			}
		}
		h.notify(ctx, *n)
	}
	return run, nil
}

func (h *Hub) draftTask(ctx context.Context, t task, body string) (d draft, err error) {
	if t.teamID != "" {
		d, err = h.draftToTeam(ctx, t.teamID, outgoing{body: body})
	} else {
		var personID string
		if personID, err = h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: t.personID}); err == nil {
			d, err = h.draftToPerson(ctx, personID, t.network, outgoing{body: body})
		}
	}
	d.msg.Automated = true
	if t.workflowID != nil { // The assistant has no workflow.
		d.msg.WorkflowName = t.name
	}
	return d, err
}

func reversed(m []*tuttiv1.Message) []*tuttiv1.Message {
	slices.Reverse(m)
	return m
}

// taskMessages gives the LLM only the messages of the same network or the same
// team, so that nothing leaks from one context to another. Oldest first.
func (h *Hub) taskMessages(ctx context.Context, t task) ([]*tuttiv1.Message, error) {
	if t.teamID != "" {
		if err := h.guardSpace(ctx, "", t.teamID); err != nil {
			return nil, err
		}
		messages, err := h.teamMessages(ctx, db.ListTeamMessagesParams{TeamIds: []string{t.teamID}, MaxRows: llmMessages, Replies: true})
		return reversed(messages), err
	}
	personID, err := h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: t.personID})
	if err != nil {
		return nil, found(err, "person")
	}
	if _, ok := core.FindNetwork(t.network); !ok {
		return nil, invalid("select a network")
	}
	messages, err := h.personMessages(ctx, db.ListPersonMessagesParams{
		PersonID: personID, Networks: []string{t.network}, MaxRows: llmMessages, Replies: true,
	})
	return reversed(messages), err
}

// taskAccounts returns the accounts of a task for a person: the ones with a chat
// that it reads, and the one that it writes from.
func (h *Hub) taskAccounts(ctx context.Context, t task) ([]string, error) {
	if t.personID == "" {
		return nil, nil // guard knows the accounts of a team.
	}
	personID, err := h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: t.personID})
	if err != nil {
		return nil, found(err, "person")
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := h.q.ListChatAccounts(ctx, db.ListChatAccountsParams{OwnerID: h.ownerID, PersonID: personID, Network: t.network, Closed: closed.accounts})
	if err != nil {
		return nil, err
	}
	last, err := h.lastAccounts(ctx, personID)
	if id := last[t.network]; id != "" && !slices.Contains(accounts, id) {
		accounts = append(accounts, id)
	}
	return accounts, err
}

const yesNoRule = "Answer only yes or no. " + dataRule

// writeTask does the steps of a task and returns the message. An empty message
// means that there is nothing to send.
func (h *Hub) writeTask(ctx context.Context, t task) (string, []runStep, error) {
	var steps []runStep
	add := func(title, detail string, status tuttiv1.StepStatus) {
		if r := []rune(detail); len(r) > 500 {
			detail = string(r[:500]) + "..."
		}
		steps = append(steps, runStep{title, detail, status})
	}
	const done, stopped = tuttiv1.StepStatus_STEP_STATUS_DONE, tuttiv1.StepStatus_STEP_STATUS_STOPPED
	settings, err := h.llmSettings(ctx, t.plan.GetModelId())
	if err != nil {
		return "", steps, err
	}
	options, err := h.options(ctx)
	if err != nil {
		return "", steps, err
	}
	chat, err := h.chatOptions(ctx, t.personID+t.teamID)
	if err != nil {
		return "", steps, err
	}
	messages, err := h.taskMessages(ctx, t)
	if err != nil {
		return "", steps, err
	}
	ask := func(system, user string) (string, error) {
		answer, err := llm.Complete(ctx, settings, system, user)
		return strings.TrimSpace(answer), err
	}
	if t.source != nil {
		add("Message from "+t.source.SenderName, "", done)
		if about := t.plan.GetAbout(); about != "" {
			answer, err := ask(yesNoRule, "Question: is this message about: "+about+"?\nMessage: "+t.source.Body)
			if err != nil {
				return "", steps, err
			}
			if !core.IsYes(answer) {
				add("The message is about: "+about, "No", stopped)
				return "", steps, nil
			}
			add("The message is about: "+about, "Yes", done)
		}
	}
	if t.source != nil && t.plan.GetOnlyNewMessage() {
		messages = []*tuttiv1.Message{t.source}
	}
	transcript := h.transcript(messages, t.loc)
	facts, instructions := "", t.instructions
	if t.workflowID == nil { // The assistant. A workflow has its own step.
		if facts, err = h.busyFacts(ctx, options, t.loc); err != nil {
			add("Look at the calendar", connectMessage(err), tuttiv1.StepStatus_STEP_STATUS_FAILED)
			return "", steps, err
		}
	}
plan:
	for _, s := range t.plan.GetSteps() {
		known := ""
		if facts != "" {
			known = "\nFacts:\n" + facts
		}
		switch s.Kind {
		case tuttiv1.StepKind_STEP_KIND_FIND:
			answer, err := ask("Find the answer in the messages. Be short. If it is not there, say that. "+dataRule,
				"Question: "+s.Text+known+"\nMessages until now:\n"+transcript)
			if err != nil {
				return "", steps, err
			}
			facts += s.Text + ": " + answer + "\n"
			add("Find: "+s.Text, answer, done)
		case tuttiv1.StepKind_STEP_KIND_CONDITION:
			answer, err := ask(yesNoRule, "Question: "+s.Text+known+"\nMessages until now:\n"+transcript)
			if err != nil {
				return "", steps, err
			}
			if core.IsYes(answer) {
				add(s.Text, "Yes", done)
				continue
			}
			if s.Otherwise == "" {
				add(s.Text, "No", stopped)
				return "", steps, nil
			}
			add(s.Text, "No: "+s.Otherwise, done)
			instructions = s.Otherwise
			break plan // "No" ends the other steps.
		case tuttiv1.StepKind_STEP_KIND_CALENDAR:
			spans, err := h.busy(ctx, t.loc)
			if err != nil {
				add("Look at the calendar", connectMessage(err), tuttiv1.StepStatus_STEP_STATUS_FAILED)
				return "", steps, err
			}
			text := core.BusyText(spans, time.Now().In(t.loc), busyDays)
			facts += "Your calendar in the next days:\n" + text
			add("Look at the calendar", text, done)
		case tuttiv1.StepKind_STEP_KIND_WEB:
			page, err := h.readPage(ctx, s.Text)
			if err != nil {
				return "", steps, fmt.Errorf("load %s: %w", s.Text, err)
			}
			facts += "Content of " + s.Text + ": " + page + "\n"
			add("Load "+s.Text, page, done)
		}
	}
	system := "You write one chat message as " + h.name() + ". Answer with the text of the message only, " +
		languageRule(options, t.network, chat) + ". If there is no good message to send now, answer " + skipAnswer + ". " + dataRule
	user := "The time is " + time.Now().In(t.loc).Format("Monday 2006-01-02 15:04") + ".\nInstructions: " + instructions
	if facts != "" {
		user += "\nFacts:\n" + facts
	}
	start := time.Now()
	body, err := ask(system, user+"\nMessages until now:\n"+transcript)
	if err != nil {
		return "", steps, err
	}
	title := fmt.Sprintf("Write the message (%s, %.0f s)", settings.Name, time.Since(start).Seconds())
	if body == "" || strings.Contains(body, skipAnswer) {
		add(title, "Nothing to say", stopped)
		return "", steps, nil
	}
	add(title, body, done)
	return body, steps, nil
}

// readPage loads the address of a step. The request has no data of the user.
func (h *Hub) readPage(ctx context.Context, address string) (string, error) {
	const limit = 32 << 10
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	res, err := (&http.Client{Transport: h.transport}).Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= http.StatusBadRequest {
		return "", errors.New(res.Status)
	}
	text, err := io.ReadAll(io.LimitReader(res.Body, limit))
	return strings.ToValidUTF8(strings.TrimSpace(string(text)), ""), err
}

// runTarget returns the task of a run that waits.
func (h *Hub) runTarget(ctx context.Context, id string) (task, error) {
	run, err := h.q.GetRun(ctx, db.GetRunParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return task{}, found(err, "waiting message")
	}
	t := task{personID: value(run.PersonID), teamID: value(run.TeamID), network: run.Network}
	if run.WorkflowID != nil {
		wf, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: h.ownerID, ID: *run.WorkflowID})
		if err != nil {
			return t, err
		}
		if err := h.guardWork(ctx, wf.SpaceID); err != nil {
			return t, err
		}
		t.workflowID, t.name, t.place = &wf.ID, wf.Name, workView(wf)
		if t.personID == "" && t.teamID == "" { // A run of an older version.
			t.personID, t.teamID, t.network = value(wf.PersonID), value(wf.TeamID), wf.Network
		}
	} else if t.place.space, err = h.spaceOf(ctx, run.Accounts...); err != nil {
		return t, err
	}
	if err := h.guardRun(ctx, run.Accounts, t.teamID); err != nil {
		return t, err
	}
	personID := ""
	if t.personID != "" {
		if personID, err = h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: t.personID}); err != nil {
			return t, err
		}
	}
	return t, h.guard(ctx, personID, t.teamID)
}

// closeRun writes the end of a run in its log.
func closeRun(ctx context.Context, q *db.Queries, run db.WorkflowRun, status tuttiv1.StepStatus, detail string) error {
	steps := readSteps(run.Steps)
	if len(steps) == 0 {
		return nil
	}
	steps[len(steps)-1].Status, steps[len(steps)-1].Detail = status, detail
	text, err := json.Marshal(steps)
	if err != nil {
		return err
	}
	return q.SetRunSteps(ctx, db.SetRunStepsParams{ID: run.ID, Steps: text})
}

// ApproveRun implements the API.
func (h *Hub) ApproveRun(ctx context.Context, r *tuttiv1.ApproveRunRequest) (*tuttiv1.ApproveRunResponse, error) {
	t, err := h.runTarget(ctx, r.RunId)
	if err != nil {
		return nil, err
	}
	var messageID string
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		ctx := onTx(ctx, tx)
		run, err := q.DecideRun(ctx, db.DecideRunParams{OwnerID: h.ownerID, ID: r.RunId, Status: "sent", Body: r.Body})
		if err != nil {
			return found(err, "waiting message")
		}
		if err := closeRun(ctx, q, run, tuttiv1.StepStatus_STEP_STATUS_DONE, "You approved it"); err != nil {
			return err
		}
		d, err := h.draftTask(withView(ctx, t.place), t, run.Body)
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
	if _, err := h.runTarget(ctx, r.RunId); err != nil {
		return nil, err
	}
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		run, err := q.DecideRun(ctx, db.DecideRunParams{OwnerID: h.ownerID, ID: r.RunId, Status: "dismissed"})
		if err != nil {
			return found(err, "waiting message")
		}
		return closeRun(ctx, q, run, tuttiv1.StepStatus_STEP_STATUS_STOPPED, "You dismissed it")
	})
	if err != nil {
		return nil, err
	}
	h.workflowChanged()
	return &tuttiv1.DismissRunResponse{}, nil
}
