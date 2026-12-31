package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/tomMoulard/tutti/internal/store/db"
)

// skipAnswer is what the LLM writes when it has nothing to say.
const skipAnswer = "[SKIP]"

var runStatus = map[string]tuttiv1.RunStatus{
	"waiting": tuttiv1.RunStatus_RUN_STATUS_WAITING, "sent": tuttiv1.RunStatus_RUN_STATUS_SENT,
	"dismissed": tuttiv1.RunStatus_RUN_STATUS_DISMISSED, "skipped": tuttiv1.RunStatus_RUN_STATUS_SKIPPED,
	"failed": tuttiv1.RunStatus_RUN_STATUS_FAILED, "told": tuttiv1.RunStatus_RUN_STATUS_TOLD, "drafted": tuttiv1.RunStatus_RUN_STATUS_DRAFTED,
	"paused": tuttiv1.RunStatus_RUN_STATUS_PAUSED, "running": tuttiv1.RunStatus_RUN_STATUS_RUNNING, "stopped": tuttiv1.RunStatus_RUN_STATUS_STOPPED,
}

func protoRun(r db.WorkflowRun) *tuttiv1.WorkflowRun {
	return &tuttiv1.WorkflowRun{
		Id: r.ID, Status: runStatus[r.Status], Body: r.Body, Error: r.Error, CreatedAt: timestamppb.New(r.CreatedAt),
		Network: r.Network, WorkflowId: value(r.WorkflowID), Steps: protoSteps(r.Steps), Sent: r.Sent,
	}
}

// runStep is one line in the log of a run. The database keeps it as JSON.
type runStep struct {
	Title  string             `json:"title"`
	Detail string             `json:"detail,omitempty"`
	Status tuttiv1.StepStatus `json:"status"`
	Since  *time.Time         `json:"since,omitempty"` // When it started to wait.
	// HasTimes tells that the hub wrote the times of the detail.
	HasTimes bool `json:"has_times,omitempty"`
}

func readSteps(text []byte) []runStep {
	var steps []runStep
	_ = json.Unmarshal(text, &steps) // The hub wrote it. An error gives no steps.
	return steps
}

func protoSteps(text []byte) []*tuttiv1.RunStep { return listSteps(readSteps(text)) }

func listSteps(steps []runStep) []*tuttiv1.RunStep {
	var out []*tuttiv1.RunStep
	for _, s := range steps {
		out = append(out, &tuttiv1.RunStep{Title: s.Title, Detail: s.Detail, Status: s.Status, Since: timestamp(s.Since), HasTimes: s.HasTimes})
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
	plan, err := readPlan(w)
	if err != nil {
		return time.Time{}, err
	}
	if plan.Trigger == tuttiv1.TriggerKind_TRIGGER_KIND_SET_TIME {
		return setTime(plan.At).Next(now, loc), nil
	}
	window := core.Window{StartMinute: int(w.WindowStartMinute), EndMinute: int(w.WindowEndMinute), Location: loc}
	return core.NextRun(now, seconds(w.MinIntervalSec), seconds(w.MaxIntervalSec), window, rand.Float64).Truncate(time.Second), nil
}

func setTime(at *tuttiv1.SetTime) core.SetTime {
	return core.SetTime{Minute: int(at.GetMinute()), Weekdays: weekdays(at.GetWeekdays()), Month: time.Month(at.GetMonth()), Day: int(at.GetDay())}
}

// weekdays reads the days of a week. 0 is Sunday.
func weekdays(days []int32) (out []time.Weekday) {
	for _, d := range days {
		out = append(out, time.Weekday(d))
	}
	return out
}

func (h *Hub) workflowChanged() {
	h.bus.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_WORKFLOW})
}

// workflowPerson returns the current person of a workflow. The table keeps the
// original person, so that an undone merge never sends to the wrong person.
func (h *Hub) workflowPerson(ctx context.Context, w db.Workflow) (string, error) {
	return h.currentPerson(ctx, value(w.PersonID))
}

func (h *Hub) protoWorkflow(ctx context.Context, w db.Workflow, runs []db.ListRecentRunsRow) (*tuttiv1.Workflow, error) {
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
	} else if w.PersonID != nil {
		id, err := h.workflowPerson(ctx, w)
		if err != nil {
			return nil, err
		}
		out.Target = &tuttiv1.Workflow_PersonId{PersonId: id}
	}
	for _, r := range runs {
		if value(r.WorkflowRun.WorkflowID) == w.ID && r.WorkflowRun.Status != "waiting" { // See listWorkflows.
			run := protoRun(r.WorkflowRun)
			run.Source = r.Source
			out.RecentRuns = append(out.RecentRuns, run)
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
	runs = slices.DeleteFunc(runs, func(r db.ListRecentRunsRow) bool {
		return closed.hasAny(r.WorkflowRun.Accounts, value(r.WorkflowRun.TeamID))
	})
	// Each person can start a workflow without a target, so a run can be about a
	// hidden chat.
	if len(hidden) > 0 {
		visible := runs[:0]
		for _, r := range runs {
			personID, err := h.currentPerson(ctx, value(r.WorkflowRun.PersonID))
			if err != nil {
				return nil, err
			}
			if !hidden[personID] {
				visible = append(visible, r)
			}
		}
		runs = visible
	}
	res := &tuttiv1.ListWorkflowsResponse{}
	flows := map[string]*tuttiv1.Workflow{}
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
			flows[p.Id] = p
		}
	}
	// These have the name of the chat, and none of them is missing: a workflow
	// for each person can have more than five.
	open, err := h.runs(ctx, true)
	for _, r := range slices.Backward(open) {
		w := flows[r.WorkflowId]
		switch {
		case r.Status == tuttiv1.RunStatus_RUN_STATUS_DRAFTED:
			res.Drafts = slices.Insert(res.Drafts, 0, r)
		case r.WorkflowId == "":
			res.Waiting = slices.Insert(res.Waiting, 0, r)
		case w != nil:
			w.RecentRuns = slices.Insert(w.RecentRuns, 0, r)
		}
	}
	return res, err
}

// runs returns the log that this request can see. With onlyWaiting, it has the
// runs that need the user, and the drafts that no message field took.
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
		if closed.hasAny(r.Accounts, value(r.TeamID)) || r.WorkflowID != nil && !shows(r.SpaceID) {
			continue
		}
		run := &tuttiv1.WorkflowRun{
			Id: r.ID, Status: runStatus[r.Status], Body: r.Body, Error: r.Error, CreatedAt: timestamppb.New(r.CreatedAt),
			WorkflowName: r.WorkflowName, WorkflowId: value(r.WorkflowID), Network: r.Network, Steps: protoSteps(r.Steps), Source: r.Source, Sent: r.Sent,
			CanRetry: r.CanRetry, SourceAt: timestamp(r.SourceAt),
		}
		if r.SourceAddress != "" {
			run.SourceFrom = &tuttiv1.Identity{Network: r.Network, Address: r.SourceAddress, DisplayName: r.SourceName, Phone: r.SourcePhone}
		}
		if r.WorkflowID == nil {
			run.WorkflowName = cmp.Or(r.Agent, "Assistant")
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
			if r.Status == "waiting" {
				if run.To, err = h.runAddress(ctx, id, r); err != nil {
					return nil, err
				}
			}
		}
		if r.Calls {
			run.Call = h.callOf(run.To, r.Network)
		}
		if !hidden[run.GetPersonId()] && !hidden[run.GetTeamId()] {
			if run.File, err = h.keptFile(ctx, r.FileID); err != nil {
				return nil, err
			}
			out = append(out, run)
		}
	}
	return out, nil
}

// runAddress returns where the message of a run goes. It is nil when the person
// has no address there now, and then the message cannot leave.
func (h *Hub) runAddress(ctx context.Context, personID string, r db.ListRunsRow) (*tuttiv1.Identity, error) {
	to, err := h.answerIdentity(ctx, personID, r.Network, value(r.MessageID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return protoIdentity(to), err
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
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := q.StopWorkflows(ctx, h.ownerID); err != nil {
			return err
		}
		return q.StopOpenRuns(ctx, db.StopOpenRunsParams{OwnerID: h.ownerID, Error: "You stopped it"})
	})
	h.workflowChanged()
	return &tuttiv1.StopWorkflowsResponse{}, err
}

const (
	maxSteps    = 20 // With the steps inside other steps.
	maxDepth    = 3
	maxTimes    = 20
	maxNoAnswer = 30 * 24 * time.Hour
)

// hasChat tells that a workflow belongs to one chat.
func hasChat(w *tuttiv1.Workflow) bool { return w.GetPersonId() != "" || w.GetTeamId() != "" }

func byMessage(p *tuttiv1.WorkflowPlan) bool {
	return p.GetTrigger() == tuttiv1.TriggerKind_TRIGGER_KIND_MESSAGE || p.GetTrigger() == tuttiv1.TriggerKind_TRIGGER_KIND_NO_ANSWER
}

func checkPlan(w *tuttiv1.Workflow) ([]byte, error) {
	p := w.GetPlan()
	if p == nil {
		p = &tuttiv1.WorkflowPlan{}
	}
	if tuttiv1.TriggerKind_name[int32(p.Trigger)] == "" {
		return nil, invalid("unknown trigger")
	}
	if tuttiv1.WorkflowResult_name[int32(p.Result)] == "" {
		return nil, invalid("unknown result")
	}
	if d := p.NoAnswerAfter.AsDuration(); p.Trigger == tuttiv1.TriggerKind_TRIGGER_KIND_NO_ANSWER && (d < time.Minute || d > maxNoAnswer) {
		return nil, invalid("the time without an answer must be one minute to 30 days")
	}
	if p.Trigger == tuttiv1.TriggerKind_TRIGGER_KIND_SET_TIME && (p.At == nil || !setTime(p.At).Valid()) {
		return nil, invalid("the time of the workflow does not exist")
	}
	if tuttiv1.OnFailure_name[int32(p.OnFailure)] == "" {
		return nil, invalid("unknown choice after a failure")
	}
	if p.ReadOtherChats && w.GetTeamId() != "" {
		return nil, invalid("a workflow of a team cannot read the other chats, because all the members see its messages")
	}
	if p.HideNewMessage && strings.TrimSpace(p.About) != "" {
		return nil, invalid("the model must read the message to know what it is about")
	}
	for i, n := range p.Networks {
		if _, ok := core.FindNetwork(n); !ok || slices.Contains(p.Networks[:i], n) {
			return nil, invalid("unknown network %q", n)
		}
	}
	if !hasChat(w) {
		switch {
		case !byMessage(p) && p.Result != tuttiv1.WorkflowResult_WORKFLOW_RESULT_ME:
			return nil, invalid("select a person or a team, or let the workflow write only to you")
		case byMessage(p) && len(p.Networks) == 0:
			return nil, invalid("select the networks where a message starts the workflow")
		case byMessage(p) && strings.TrimSpace(p.Sender) == "" && strings.TrimSpace(p.About) == "":
			return nil, invalid("tell what kind of person starts the workflow, or what the message is about")
		}
	}
	count := 0
	if err := checkSteps(p.Steps, 1, &count, stepRules{
		// "Writes only to you" and "Drafts only" must be true for each step.
		messages: p.Result == tuttiv1.WorkflowResult_WORKFLOW_RESULT_UNSPECIFIED, waits: hasChat(w) || byMessage(p),
		calls: w.GetTeamId() == "",
	}); err != nil {
		return nil, err
	}
	return protojson.Marshal(p)
}

type stepRules struct{ messages, waits, calls bool }

func checkSteps(steps []*tuttiv1.WorkflowStep, depth int, count *int, rules stepRules) error {
	if *count += len(steps); *count > maxSteps {
		return invalid("a workflow can have %d steps", maxSteps)
	}
	if len(steps) > 0 && depth > maxDepth {
		return invalid("a step can be inside %d other steps at most", maxDepth-1)
	}
	for _, s := range steps {
		if s.Kind == tuttiv1.StepKind_STEP_KIND_UNSPECIFIED || tuttiv1.StepKind_name[int32(s.Kind)] == "" {
			return invalid("a step has an unknown kind")
		}
		if strings.TrimSpace(s.Text) == "" && needsText(s.Kind) {
			return invalid("a step has no text")
		}
		if len(s.Text) > maxBody {
			return invalid("the text of a step is too long")
		}
		if writesToChat(s.Kind) && !rules.messages {
			return invalid("this workflow does not write to the chat, so its steps send nothing and call nobody")
		}
		switch s.Kind {
		case tuttiv1.StepKind_STEP_KIND_WEB:
			if u, err := url.Parse(s.Text); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				return invalid("%q is not a web address", s.Text)
			}
		case tuttiv1.StepKind_STEP_KIND_CALL:
			if !rules.calls {
				return invalid("a call is with one person, and not with a team")
			}
		case tuttiv1.StepKind_STEP_KIND_WAIT:
			if d := s.Wait.AsDuration(); d < time.Minute || d > maxNoAnswer {
				return invalid("the time to wait must be one minute to 30 days")
			}
			if !rules.waits {
				return invalid("a workflow without a chat cannot wait for an answer")
			}
		case tuttiv1.StepKind_STEP_KIND_REPEAT:
			if s.Times < 1 || s.Times > maxTimes {
				return invalid("a workflow can repeat its steps 1 to %d times", maxTimes)
			}
			if len(s.Steps) == 0 {
				return invalid("add a step to the repeat")
			}
			waits := slices.ContainsFunc(s.Steps, func(x *tuttiv1.WorkflowStep) bool { return x.Kind == tuttiv1.StepKind_STEP_KIND_WAIT })
			if !waits && writes(s.Steps) {
				return invalid("a repeat that writes a message must also wait for the answer")
			}
		}
		for _, inside := range [][]*tuttiv1.WorkflowStep{s.YesSteps, s.NoSteps, s.Steps} {
			if err := checkSteps(inside, depth+1, count, rules); err != nil {
				return err
			}
		}
	}
	return nil
}

func needsText(kind tuttiv1.StepKind) bool {
	return fileWords[kind] == "" && kind != tuttiv1.StepKind_STEP_KIND_CALENDAR && kind != tuttiv1.StepKind_STEP_KIND_WAIT
}

// writesToChat tells if a step sends something, or calls.
func writesToChat(kind tuttiv1.StepKind) bool {
	return fileWords[kind] != "" || kind == tuttiv1.StepKind_STEP_KIND_MESSAGE || kind == tuttiv1.StepKind_STEP_KIND_CALL
}

// writes looks for such a step, also inside the other ones.
func writes(steps []*tuttiv1.WorkflowStep) bool {
	return slices.ContainsFunc(steps, func(s *tuttiv1.WorkflowStep) bool {
		return writesToChat(s.Kind) || writes(s.YesSteps) || writes(s.NoSteps) || writes(s.Steps)
	})
}

func (h *Hub) checkWorkflow(ctx context.Context, w *tuttiv1.Workflow) (db.SaveWorkflowParams, error) {
	p := db.SaveWorkflowParams{
		ID: w.GetId(), OwnerID: h.ownerID, Name: strings.TrimSpace(w.GetName()), PersonID: optional(w.GetPersonId()),
		TeamID: optional(w.GetTeamId()), Network: w.GetNetwork(), Instructions: strings.TrimSpace(w.GetInstructions()),
		MinIntervalSec: int64(w.GetMinInterval().AsDuration() / time.Second), MaxIntervalSec: int64(w.GetMaxInterval().AsDuration() / time.Second),
		WindowStartMinute: w.GetWindowStartMinute(), WindowEndMinute: w.GetWindowEndMinute(), TimeZone: w.GetTimeZone(),
		AutoSend: w.GetAutoSend(), Enabled: w.GetEnabled(),
	}
	err := h.checkStepFiles(ctx, w.GetPlan().GetSteps())
	if err != nil {
		return p, err
	}
	if p.Plan, err = checkPlan(w); err != nil {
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
	networks := w.GetPlan().GetNetworks()
	if p.PersonID == nil {
		p.Network = ""
		if p.Enabled {
			err = h.canReadSome(ctx, networks)
		}
		return p, err
	}
	if len(networks) > 0 {
		p.Network = networks[0] // For a run without a message.
	} else {
		networks = []string{p.Network}
	}
	for _, n := range networks {
		if _, err := h.pickIdentity(ctx, *p.PersonID, n, ""); err != nil {
			return p, found(err, "address of the person on the network "+core.Label(n))
		}
	}
	return p, nil
}

// openWorkflow makes sure that this request can see a workflow and its chat, and
// that the workflow is valid. A new one gets its ID and its space.
func (h *Hub) openWorkflow(ctx context.Context, w *tuttiv1.Workflow) (db.SaveWorkflowParams, error) {
	if err := h.guard(ctx, w.GetPersonId(), w.GetTeamId()); err != nil {
		return db.SaveWorkflowParams{}, err
	}
	if w.GetId() == "" {
		p, err := h.checkWorkflow(ctx, w)
		if err != nil {
			return p, err
		}
		space, err := h.openSpace(ctx)
		p.ID, p.SpaceID = newID(), optional(space)
		return p, err
	}
	old, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: h.ownerID, ID: w.Id})
	if err != nil {
		return db.SaveWorkflowParams{}, found(err, "workflow")
	}
	if err := h.guardWork(ctx, old.SpaceID); err != nil {
		return db.SaveWorkflowParams{}, err
	}
	p, err := h.checkWorkflow(ctx, w)
	if err != nil {
		return p, err
	}
	p.SpaceID = old.SpaceID
	current, err := h.workflowPerson(ctx, old)
	if err == nil && p.PersonID != nil && *p.PersonID == current {
		p.PersonID = old.PersonID // The same person: keep the original link.
	}
	return p, err
}

// SaveWorkflow implements the API.
func (h *Hub) SaveWorkflow(ctx context.Context, r *tuttiv1.SaveWorkflowRequest) (*tuttiv1.SaveWorkflowResponse, error) {
	p, err := h.openWorkflow(ctx, r.Workflow)
	if err != nil {
		return nil, err
	}
	if p.Enabled {
		if _, err := h.llmSettings(ctx, r.Workflow.GetPlan().GetModelId()); err != nil {
			return nil, err
		}
	}
	var saved db.Workflow
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if p.Enabled && !byMessage(r.Workflow.GetPlan()) {
			next, err := nextRun(db.Workflow(p), time.Now())
			if err != nil {
				return err
			}
			p.NextRunAt = &next
		}
		if _, err := q.SaveWorkflow(ctx, p); err != nil {
			return err
		}
		if err := q.KeepWorkflowFiles(ctx, db.KeepWorkflowFilesParams{OwnerID: h.ownerID, WorkflowID: p.ID, Ids: fileIDs(r.Workflow.GetPlan().GetSteps())}); err != nil {
			return err
		}
		// A run that waits has the steps of the old workflow.
		if err := q.StopOpenRuns(ctx, db.StopOpenRunsParams{OwnerID: h.ownerID, WorkflowID: p.ID, Error: "You changed the workflow."}); err != nil {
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
		plan, err := readPlan(wf)
		if err != nil {
			return err
		}
		if plan.Trigger == tuttiv1.TriggerKind_TRIGGER_KIND_SET_TIME {
			// "Happy birthday" on the next day is wrong.
			due = time.Now().In(loc).YearDay() == job.Args.At.In(loc).YearDay()
		} else {
			due = core.Window{StartMinute: int(wf.WindowStartMinute), EndMinute: int(wf.WindowEndMinute), Location: loc}.Contains(time.Now())
		}
		if err := q.SetNextRun(ctx, db.SetNextRunParams{ID: wf.ID, NextRunAt: &next}); err != nil {
			return err
		}
		return h.scheduleWorkflow(ctx, tx, wf.ID, next)
	})
	if err != nil {
		return err
	}
	if due {
		// An open run in this chat continues, and there is no second one.
		if _, err := h.runWorkflow(ctx, wf, nil); err != nil && !errors.Is(err, errOpenRun) && !errors.Is(err, errChanged) {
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

// openRunPause is the time until a message looks again at the run that works in
// its chat.
const openRunPause = 2 * time.Second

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
	ctx = withView(ctx, workView(wf, plan))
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
	// A message is an answer to the run that waits here. While a run works, it is
	// not known if it will wait.
	open, err := h.runsInChat(ctx, h.q, m.TeamId, m.Network, m.personID, m.Id)
	if err != nil {
		return err
	}
	for _, r := range open {
		if *r.WorkflowID != wf.ID {
			continue
		}
		if r.Status == "running" {
			return river.JobSnooze(openRunPause)
		}
		return nil
	}
	if forTheLast(plan) {
		// An answer, or a newer message, has its own job.
		if newer, err := h.q.HasNewerMessage(ctx, m.Id); err != nil || newer {
			return err
		}
	}
	if wf.PersonID == nil && wf.TeamID == nil {
		// The user can change this at any time.
		if ok, err := h.canRead(ctx, m.personID, m.Network); err != nil || !ok {
			return err
		}
	}
	_, err = h.runWorkflow(ctx, wf, &m)
	if errors.Is(err, errOpenRun) {
		return river.JobSnooze(openRunPause)
	}
	if err != nil && !errors.Is(err, errChanged) {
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
	plan, err := readPlan(wf)
	if err != nil {
		return nil, err
	}
	if wf.PersonID == nil && wf.TeamID == nil && byMessage(plan) {
		return nil, precondition("this workflow starts when somebody writes, so it cannot run now")
	}
	accounts, err := h.taskAccounts(withView(ctx, workView(wf, plan)), task{personID: personID, teamID: value(wf.TeamID), network: wf.Network, plan: plan})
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

// taskAccounts returns the accounts of a task: the ones with a chat that it
// reads, and the one that it writes from.
func (h *Hub) taskAccounts(ctx context.Context, t task) ([]string, error) {
	if t.teamID != "" {
		return nil, nil // shut knows the accounts of a team.
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	if t.personID == "" || t.plan.GetReadOtherChats() {
		return h.q.ListOpenAccounts(ctx, db.ListOpenAccountsParams{OwnerID: h.ownerID, Closed: closed.accounts})
	}
	personID, err := h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: t.personID})
	if err != nil {
		return nil, found(err, "person")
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

// runTarget returns the task of a run that this request can see.
func (h *Hub) runTarget(ctx context.Context, id string) (task, error) {
	run, err := h.q.GetRun(ctx, db.GetRunParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return task{}, found(err, "run")
	}
	t := task{personID: value(run.PersonID), teamID: value(run.TeamID), network: run.Network}
	anyone := true
	if run.WorkflowID != nil {
		wf, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: h.ownerID, ID: *run.WorkflowID})
		if err != nil {
			return t, err
		}
		if err := h.guardWork(ctx, wf.SpaceID); err != nil {
			return t, err
		}
		plan, err := readPlan(wf)
		if err != nil {
			return t, err
		}
		anyone = wf.PersonID == nil
		t.workflowID, t.name, t.place = &wf.ID, wf.Name, workView(wf, plan)
		if t.personID == "" && t.teamID == "" { // A run of an older version.
			t.personID, t.teamID, t.network = value(wf.PersonID), value(wf.TeamID), wf.Network
		}
	} else if t.place.space, err = h.spaceOf(ctx, run.Accounts...); err != nil {
		return t, err
	}
	if err := h.guardRun(ctx, run.Accounts, t.teamID); err != nil {
		return t, err
	}
	if run.MessageID != nil {
		m, err := h.message(ctx, *run.MessageID)
		if err != nil {
			return t, err
		}
		if t.source = m.Message; anyone && m.personID != "" {
			t.personID = m.personID // The writer, also after an undone merge.
		}
	}
	personID, err := h.currentPerson(ctx, t.personID)
	if err != nil {
		return t, err
	}
	return t, h.guard(ctx, personID, t.teamID)
}

// closeRun writes the answer of the user, or what came in its place, in the log
// of a run.
func closeRun(ctx context.Context, q *db.Queries, run db.WorkflowRun, status tuttiv1.StepStatus, detail string) error {
	steps := readSteps(run.Steps)
	i := slices.IndexFunc(steps, func(s runStep) bool { return s.Status == stepWaits })
	if i < 0 {
		return nil
	}
	steps[i].Status, steps[i].Detail = status, detail
	if steps[i].Title == waitsForYou {
		steps[i].Title = "Asked you"
	}
	next := steps[i+1:]
	if status != stepDone {
		steps = steps[:i+1] // They never happen.
	}
	for j := range next {
		next[j].Status = status
	}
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
		if !run.Calls { // The client started the call.
			d, err := h.draftTask(withView(ctx, t.place), t, run.Body, value(run.FileID))
			if err != nil {
				return err
			}
			if messageID, err = h.queue(ctx, tx, q, d, "", nil); err != nil {
				return err
			}
		}
		if len(run.State) == 0 {
			return nil
		}
		// The run has more steps.
		now := time.Now().Truncate(time.Millisecond)
		if err := q.PauseRun(ctx, db.PauseRunParams{OwnerID: h.ownerID, ID: run.ID, ResumeAt: &now, Read: newID()}); err != nil {
			return err
		}
		return h.insert(ctx, tx, resumeArgs{RunID: run.ID, At: now, Early: true}, onceAt(now))
	})
	if err != nil {
		return nil, err
	}
	if messageID != "" {
		h.messageChanged(ctx, messageID)
	}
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

// StopRun implements the API.
func (h *Hub) StopRun(ctx context.Context, r *tuttiv1.StopRunRequest) (*tuttiv1.StopRunResponse, error) {
	if _, err := h.runTarget(ctx, r.RunId); err != nil {
		return nil, err
	}
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		run, err := q.StopRun(ctx, db.StopRunParams{OwnerID: h.ownerID, ID: r.RunId, Error: "You stopped it"})
		if err != nil {
			return found(err, "open run")
		}
		return closeRun(ctx, q, run, stepStopped, "You stopped it")
	})
	h.workflowChanged()
	return &tuttiv1.StopRunResponse{}, err
}

// RetryRun implements the API.
func (h *Hub) RetryRun(ctx context.Context, r *tuttiv1.RetryRunRequest) (*tuttiv1.RetryRunResponse, error) {
	t, err := h.runTarget(ctx, r.RunId)
	if err != nil {
		return nil, err
	}
	if t.workflowID == nil {
		return nil, precondition("this run cannot continue")
	}
	wf, run, err := h.claimFailedRun(ctx, *t.workflowID, r.RunId)
	if err != nil {
		return nil, err
	}
	wf.Enabled = true // The user asks for it now, as with "Run now".
	if err := h.resume(withView(ctx, t.place), wf, run); err != nil {
		h.failRun(ctx, run, err)
	}
	h.workflowChanged()
	return &tuttiv1.RetryRunResponse{}, nil
}

// claimFailedRun starts a failed run again, when its chat has no other run of
// the workflow.
func (h *Hub) claimFailedRun(ctx context.Context, workflowID, runID string) (wf db.Workflow, run db.WorkflowRun, err error) {
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		ctx := onTx(ctx, tx)
		if wf, err = q.LockWorkflow(ctx, db.LockWorkflowParams{OwnerID: h.ownerID, ID: workflowID}); err != nil {
			return found(err, "workflow")
		}
		if run, err = q.RetryRun(ctx, db.RetryRunParams{OwnerID: h.ownerID, ID: runID}); err != nil {
			return found(err, "failed run that can continue")
		}
		personID, err := h.currentPerson(ctx, value(run.PersonID))
		if err != nil {
			return err
		}
		open, err := h.runsInChat(ctx, q, value(run.TeamID), run.Network, personID, "")
		if slices.ContainsFunc(open, func(o db.ListOpenRunsRow) bool { return *o.WorkflowID == workflowID && o.ID != runID }) {
			return errOpenRun
		}
		return err
	})
	return wf, run, err
}

// TakeDraft implements the API.
func (h *Hub) TakeDraft(ctx context.Context, r *tuttiv1.TakeDraftRequest) (*tuttiv1.TakeDraftResponse, error) {
	if err := h.guard(ctx, r.GetPersonId(), r.GetTeamId()); err != nil {
		return nil, err
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListOpenDrafts(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	var ids []string
	res := &tuttiv1.TakeDraftResponse{}
	for _, d := range rows {
		if closed.hasAny(d.Accounts, value(d.TeamID)) {
			continue
		}
		personID, err := h.currentPerson(ctx, value(d.PersonID))
		if err != nil {
			return nil, err
		}
		if personID != r.GetPersonId() || value(d.TeamID) != r.GetTeamId() {
			continue
		}
		if len(ids) == 0 {
			res.Body, res.Network = d.Body, d.Network
		}
		ids = append(ids, d.ID) // The newest draft takes the place of the others.
	}
	if len(ids) == 0 {
		return res, nil
	}
	taken, err := h.q.TakeDrafts(ctx, db.TakeDraftsParams{OwnerID: h.ownerID, Ids: ids})
	if err != nil {
		return nil, err
	}
	h.workflowChanged()
	if !slices.Contains(taken, ids[0]) { // A different device was faster.
		return &tuttiv1.TakeDraftResponse{}, nil
	}
	return res, nil
}
