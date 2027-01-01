package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"google.golang.org/protobuf/encoding/protojson"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/llm"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// maxInstructions stops a run whose repeats give too much work to the model.
const maxInstructions = 300

const newerMessage = "The chat got a newer message while the model wrote."

// task is one message for the LLM to write.
type task struct {
	workflowID *string
	workflow   db.Workflow // As it was when the job read it. Empty for the assistant.
	name       string
	// personID is the original person of a workflow, see workflowPerson.
	personID, teamID, network string
	instructions              string
	plan                      *tuttiv1.WorkflowPlan
	source                    *tuttiv1.Message // The message that started the task, or nil.
	anyone                    bool             // The workflow has no chat of its own.
	loc                       *time.Location
	place                     view // Where the task reads and writes.
	autoSend                  bool
	// onlyLast tells that a newer message in the chat of the source stops the
	// task, because this message has its own run.
	onlyLast bool
	// until is the old message of a test. The task reads nothing newer.
	until *tuttiv1.Message
	// mustAsk returns a reason to wait for the user in spite of autoSend. read
	// has what the person wrote since the start of the run.
	mustAsk func(ctx context.Context, body string, read []string) (string, error)
}

// runState is what a run needs to continue later. The database keeps it as JSON.
type runState struct {
	core.Flow
	// Plan and Instructions are those of the start of the run.
	Plan         json.RawMessage `json:"plan"`
	Instructions string          `json:"instructions"`
	Facts        string          `json:"facts,omitempty"`
	// Read is an ID that is newer than each message that the LLM read, and than
	// the last approval. A newer message is an answer.
	Read string `json:"read"`
	// Busy has the busy times of the calendar.
	Busy string `json:"busy,omitempty"`
	// Source is the message that started the run. It stays after a deletion.
	Source  string `json:"source,omitempty"`
	Started bool   `json:"started"`
	Done    int    `json:"done"`
}

// turn is why the steps of a run end, or stop for now.
type turn struct {
	body    string                // The text for the chat. With last and no text, there is nothing to say.
	step    *tuttiv1.WorkflowStep // The file to send, or the call. Nil for a text alone.
	last    bool                  // The text is the result of the workflow.
	wait    time.Duration         // The time to wait for an answer.
	gaveUp  string                // Why the run cannot continue.
	ignored bool                  // The message does not start this workflow, so there is no run.
}

// isEmpty tells that nothing goes to the chat.
func (t turn) isEmpty() bool { return t.body == "" && t.step == nil }

func (t turn) calls() bool { return t.step.GetKind() == tuttiv1.StepKind_STEP_KIND_CALL }

var (
	errOpenRun = precondition("a run of this workflow works or waits in this chat")
	errChanged = precondition("the workflow changed before the run started")
)

func (h *Hub) runWorkflow(ctx context.Context, wf db.Workflow, source *located) (db.WorkflowRun, error) {
	t, err := h.workflowTask(ctx, wf, source)
	if err != nil {
		return db.WorkflowRun{}, err
	}
	return h.runTask(ctx, t)
}

func (h *Hub) workflowTask(ctx context.Context, wf db.Workflow, source *located) (task, error) {
	loc, err := time.LoadLocation(wf.TimeZone)
	if err != nil {
		return task{}, err
	}
	plan, err := readPlan(wf)
	if err != nil {
		return task{}, err
	}
	t := task{
		workflowID: &wf.ID, workflow: wf, name: wf.Name, personID: value(wf.PersonID), teamID: value(wf.TeamID), network: wf.Network,
		instructions: wf.Instructions, plan: plan, loc: loc, autoSend: wf.AutoSend, place: workView(wf, plan),
	}
	t.anyone = t.personID == "" && t.teamID == ""
	if source != nil {
		t.source, t.onlyLast = source.Message, t.autoSend && forTheLast(plan)
		if t.teamID == "" {
			// The answer goes to the network that the person used, and never to another one.
			t.network = source.Network
		}
		if t.anyone {
			t.personID = source.personID
		}
	}
	s, err := h.options(ctx)
	if err != nil {
		return t, err
	}
	t.mustAsk = func(ctx context.Context, body string, read []string) (string, error) {
		if plan.ReadOtherChats {
			return "It can read your other chats.", nil
		}
		if t.anyone {
			if reason, err := h.risk(ctx, s, t.personID, t.network, append(read, body)...); err != nil || reason != "" {
				return reason, err
			}
		}
		return tooMany(s, func(midnight time.Time) (int64, error) {
			return h.q.CountSentToday(ctx, db.CountSentTodayParams{OwnerID: h.ownerID, WorkflowID: t.workflowID, LastSentAt: &midnight})
		})
	}
	return t, nil
}

func (t task) result() tuttiv1.WorkflowResult { return t.plan.GetResult() }

func (t task) destination() string {
	switch {
	case t.result() == tuttiv1.WorkflowResult_WORKFLOW_RESULT_ME:
		return "Write to you"
	case t.result() == tuttiv1.WorkflowResult_WORKFLOW_RESULT_DRAFT:
		return "Save a draft"
	case t.teamID != "":
		return "Send to the team"
	}
	return "Send by " + core.Label(t.network)
}

// action names what a turn does in the chat.
func (t task) action(now turn) string {
	what := fileWords[now.step.GetKind()]
	switch {
	case now.calls():
		return "Start a call"
	case what == "":
		return t.destination()
	case t.teamID != "":
		return "Send " + what + " to the team"
	}
	return "Send " + what + " by " + core.Label(t.network)
}

// runTask asks the LLM for a message, then sends it or stores it for approval.
// A problem becomes a failed run that the user can see.
func (h *Hub) runTask(ctx context.Context, t task) (db.WorkflowRun, error) {
	run := db.WorkflowRun{
		ID: newID(), OwnerID: h.ownerID, WorkflowID: t.workflowID, PersonID: optional(t.personID), TeamID: optional(t.teamID),
		Network: t.network, CreatedAt: time.Now(),
	}
	accounts, err := h.taskAccounts(withView(ctx, t.place), t)
	if err != nil {
		return run, err
	}
	run.Accounts = list(accounts)
	st := runState{Instructions: t.instructions}
	if t.source != nil {
		run.MessageID, st.Source = &t.source.Id, t.source.Id
	}
	plan, err := protojson.Marshal(t.plan)
	if err != nil {
		return run, err
	}
	st.Plan = plan
	return h.proceed(ctx, t, run, st, nil)
}

// runsInChat returns the open runs of a chat, and with a message also the runs
// that read it as an answer.
func (h *Hub) runsInChat(ctx context.Context, q *db.Queries, teamID, network, personID, messageID string) ([]db.ListOpenRunsRow, error) {
	rows, err := q.ListOpenRuns(ctx, db.ListOpenRunsParams{OwnerID: h.ownerID, MessageID: messageID, TeamID: optional(teamID), Network: network})
	if err != nil {
		return nil, err
	}
	var out []db.ListOpenRunsRow
	for _, r := range rows {
		id := personID
		if r.PersonID != nil {
			if id, err = h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: *r.PersonID}); err != nil {
				return nil, err
			}
		}
		if id == personID {
			out = append(out, r)
		}
	}
	return out, nil
}

// startRun stores a run before the model writes, so that a stop of the workflow
// also stops this run, and so that a chat has one run of a workflow at a time.
func (h *Hub) startRun(ctx context.Context, t task, run db.WorkflowRun, steps []runStep) (db.WorkflowRun, error) {
	text, err := json.Marshal(steps)
	if err != nil {
		return run, err
	}
	started := run
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		ctx := onTx(ctx, tx)
		now, err := q.LockWorkflow(ctx, db.LockWorkflowParams{OwnerID: h.ownerID, ID: *t.workflowID})
		if errors.Is(err, pgx.ErrNoRows) {
			return errChanged
		}
		if err != nil {
			return err
		}
		before := t.workflow
		before.NextRunAt = now.NextRunAt // The job itself plans the next run.
		if !reflect.DeepEqual(before, now) {
			return errChanged
		}
		personID, err := h.currentPerson(ctx, t.personID)
		if err != nil {
			return err
		}
		open, err := h.runsInChat(ctx, q, t.teamID, t.network, personID, value(run.MessageID))
		if err != nil {
			return err
		}
		if slices.ContainsFunc(open, func(r db.ListOpenRunsRow) bool { return *r.WorkflowID == *t.workflowID }) {
			return errOpenRun
		}
		started, err = q.CreateRun(ctx, db.CreateRunParams{
			ID: run.ID, OwnerID: run.OwnerID, WorkflowID: run.WorkflowID, Status: "running", PersonID: run.PersonID, TeamID: run.TeamID,
			Network: run.Network, MessageID: run.MessageID, Steps: text, Accounts: run.Accounts,
		})
		return err
	})
	if err != nil {
		return run, err
	}
	return started, nil
}

// failRun ends a run that the hub cannot continue.
func (h *Hub) failRun(ctx context.Context, run db.WorkflowRun, problem error) {
	run.Status, run.Error, run.State, run.ResumeAt = "failed", plain(problem), nil, nil
	if _, err := h.saveRun(ctx, task{}, "running", run, draft{}, false); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		slog.Error("store a failed run", "run", run.ID, "error", err)
	}
}

// stepError tells which step of a run failed.
type stepError struct {
	title string
	error
}

func (e stepError) Unwrap() error { return e.error }

// failedStep has the title of a step that failed before its message.
func failedStep(title string, problem error) runStep {
	var e stepError
	if errors.As(problem, &e) {
		title = e.title
	}
	return runStep{Title: title, Detail: plain(problem), Status: stepFailed}
}

// plain tells a problem to a person who does not know the model, the endpoint,
// or the code of the web.
func plain(problem error) string {
	var p llm.Problem
	switch {
	case errors.As(problem, &p):
		return p.Plain
	case errors.Is(problem, context.DeadlineExceeded):
		return "It needed too much time"
	}
	text := connectMessage(problem)
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[size:]
}

const maxTries = 3

// patientTurn is nextTurn, and it tries again when the workflow wants it.
func (h *Hub) patientTurn(ctx context.Context, t task, st *runState, steps *[]runStep, start func() error) (turn, error) {
	for try := 1; ; try++ {
		now, err := h.nextTurn(ctx, t, st, steps, start)
		if err == nil || errors.Is(err, errOpenRun) || errors.Is(err, errChanged) || t.plan.GetOnFailure() != tuttiv1.OnFailure_ON_FAILURE_TRY_AGAIN {
			return now, err
		}
		if isMistakeInCode(err) { // The same code makes it again.
			return now, err
		}
		if try == maxTries {
			failed := failedStep(t.destination(), err)
			return now, stepError{failed.Title, fmt.Errorf("%s. Tried %d times", failed.Detail, try)}
		}
		pause := time.Duration(try) * 5 * time.Second
		if h.simulated { // A test does not wait.
			pause = 0
		}
		select {
		case <-ctx.Done():
			return now, err
		case <-time.After(pause):
		}
	}
}

// proceed does the next steps of a run, until it ends or waits. A run without a
// status is not in the database. A run of a workflow is there before it writes.
func (h *Hub) proceed(ctx context.Context, t task, run db.WorkflowRun, st runState, steps []runStep) (db.WorkflowRun, error) {
	ctx = withView(ctx, t.place)
	for {
		now, err := h.patientTurn(ctx, t, &st, &steps, func() (err error) {
			if t.workflowID != nil && run.Status == "" {
				run, err = h.startRun(ctx, t, run, steps)
			}
			return err
		})
		if now.ignored || errors.Is(err, errOpenRun) || errors.Is(err, errChanged) {
			return run, err
		}
		next := run
		next.Status, next.Body, next.Error, next.ResumeAt, next.State = "waiting", now.body, "", nil, nil
		next.FileID, next.Calls = optional(now.step.GetFileId()), now.calls()
		action := t.action(now)
		last := runStep{Title: action, Status: stepWaits}
		var d draft
		sends, canRetry := false, false
		fail := func(err error) {
			if !isMistakeInCode(err) { // The code can write the message in its error.
				slog.Warn("a step of a workflow", "run", run.ID, "error", err)
			}
			next.Status, next.Error, sends = "failed", plain(err), false
			last = failedStep(action, err)
		}
		switch {
		case err != nil:
			fail(err)
			canRetry = t.workflowID != nil && t.plan.GetOnFailure() != tuttiv1.OnFailure_ON_FAILURE_STOP
		case now.gaveUp != "":
			next.Status, next.Error, last.Status = "stopped", now.gaveUp, stepStopped
		case now.wait > 0:
			at := time.Now().Add(now.wait).Truncate(time.Millisecond)
			next.Status, next.ResumeAt = "paused", &at
			last.Title, last.Detail = waitForAnswer, core.InWords(now.wait)+" at most"
		case now.isEmpty():
			next.Status, last.Status = "skipped", stepStopped
		case now.last && t.result() == tuttiv1.WorkflowResult_WORKFLOW_RESULT_DRAFT:
			next.Status, last.Status = "drafted", stepDone
		case now.last && t.result() == tuttiv1.WorkflowResult_WORKFLOW_RESULT_ME:
			next.Status, last.Status = "told", stepDone
			if err := h.mayTell(ctx, t); err != nil {
				next.Body = ""
				fail(err)
			}
		default:
			reason := ""
			outdated, err := h.isOutdated(ctx, t, run)
			alone := t.autoSend && !now.calls() // A call always asks.
			if err == nil && !outdated && alone {
				reason, err = h.whyAsk(ctx, t, run, st, now.body)
			}
			switch {
			case err != nil:
				fail(err)
			case outdated:
				next.Body, next.Status = "", "skipped"
				last.Status, last.Detail = stepStopped, newerMessage
			case reason != "" || !alone:
				last.Title, last.Detail = waitsForYou, reason
			default:
				next.Status, last.Status, sends = "sent", stepDone, true
				if d, err = h.draftTask(ctx, t, now.body, now.step.GetFileId()); err != nil {
					fail(err)
				}
			}
		}
		if sends {
			sent := time.Now()
			next.Sent, next.LastSentAt = run.Sent+1, &sent
			if !now.last {
				next.Status = "running"
			}
		}
		if next.Status == "paused" || next.Status == "running" || (next.Status == "waiting" && !now.last) || canRetry {
			if next.State, err = json.Marshal(st); err != nil {
				return run, err
			}
		}
		if next.Status == "paused" || run.ReadTo != "" {
			next.ReadTo = st.Read
		}
		if last.Status == stepWaits {
			now := time.Now()
			last.Since = &now
		}
		log := append(slices.Clone(steps), last)
		if last.Title == waitsForYou {
			log = append(log, runStep{Title: action, Status: stepNotStarted})
		}
		if next.Steps, err = json.Marshal(log); err != nil {
			return run, err
		}
		saved, err := h.saveRun(ctx, t, run.Status, next, d, sends)
		if errors.Is(err, pgx.ErrNoRows) {
			return run, nil // The user stopped it, so nothing left.
		}
		if err != nil {
			if run.Status == "running" {
				h.failRun(ctx, run, err)
			}
			return run, err
		}
		h.afterTurn(ctx, t, saved, d.msg.ID)
		if saved.Status != "running" {
			return saved, nil
		}
		run, steps = saved, append(steps, last)
		h.workflowChanged()
	}
}

// saveRun stores a run together with what it does, so that a crash never sends
// a message two times.
func (h *Hub) saveRun(ctx context.Context, t task, from string, r db.WorkflowRun, d draft, sends bool) (db.WorkflowRun, error) {
	// The time of the job can end here. The log must tell this, and must not say
	// that the run still works.
	ctx = context.WithoutCancel(ctx)
	saved := r
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		var err error
		if from == "" {
			saved, err = q.CreateRun(ctx, db.CreateRunParams{
				ID: r.ID, OwnerID: r.OwnerID, WorkflowID: r.WorkflowID, Status: r.Status, Body: r.Body, Error: r.Error, PersonID: r.PersonID,
				TeamID: r.TeamID, Network: r.Network, MessageID: r.MessageID, Steps: r.Steps, State: r.State, ResumeAt: r.ResumeAt,
				Sent: r.Sent, LastSentAt: r.LastSentAt, ReadTo: r.ReadTo, Accounts: r.Accounts, Agent: r.Agent,
				FileID: r.FileID, Calls: r.Calls,
			})
		} else {
			saved, err = q.ContinueRun(ctx, db.ContinueRunParams{
				OwnerID: r.OwnerID, ID: r.ID, FromStatus: from, Status: r.Status, Body: r.Body, Error: r.Error, Steps: r.Steps, State: r.State,
				ResumeAt: r.ResumeAt, Sent: r.Sent, LastSentAt: r.LastSentAt, ReadTo: r.ReadTo,
				FileID: r.FileID, Calls: r.Calls,
			})
		}
		if err != nil {
			return err
		}
		switch {
		case r.Status == "paused":
			return h.insert(ctx, tx, resumeArgs{RunID: r.ID, At: *r.ResumeAt}, onceAt(*r.ResumeAt))
		case r.Status == "told":
			return q.CreateAssistantMessage(ctx, db.CreateAssistantMessageParams{ID: newID(), OwnerID: h.ownerID, Body: r.Body, WorkflowName: t.name, SpaceID: optional(t.place.space)})
		case sends:
			_, err = h.queue(ctx, tx, q, d, "", nil)
		}
		return err
	})
	return saved, err
}

// afterTurn tells the clients what a run did. The run is safe in the database,
// so a problem is only in the log.
func (h *Hub) afterTurn(ctx context.Context, t task, run db.WorkflowRun, messageID string) {
	ctx = context.WithoutCancel(ctx) // See saveRun.
	if messageID != "" && (run.Status == "sent" || run.Status == "running") {
		h.messageChanged(ctx, messageID)
		return
	}
	personID, err := h.currentPerson(ctx, t.personID)
	if err != nil {
		slog.Error("the person of a run", "error", err)
		return
	}
	tell := func(n *news) {
		n.accounts = run.Accounts
		h.notify(ctx, *n)
	}
	news := func(kind core.NewsKind, title, body string) {
		tell(newNews(kind, t.network, personID, t.teamID, title, body))
	}
	switch run.Status {
	case "waiting":
		news(core.NewsAssistant, t.name+" waits for you", cmp.Or(run.Body, "It has "+whatWaits(run)+" ready"))
		if err := h.tellWaiting(ctx, t, run, personID); err != nil {
			slog.Error("tell that a run waits", "error", err)
		}
	case "drafted":
		news(core.NewsAssistant, t.name+" wrote a draft", run.Body)
	case "failed":
		news(core.NewsWorkflow, t.name+" failed", run.Error)
	case "stopped":
		news(core.NewsWorkflow, t.name+" stopped", run.Error)
	case "told":
		h.assistantChanged()
		// The text is in the conversation with the assistant, not in the chat.
		tell(newNews(core.NewsAssistant, "", "", "", t.name, run.Body))
	case "paused":
		// A message that came while the LLM worked has no job, because the run
		// did not wait at that time.
		if err := h.resumeAfterAnswer(ctx, t, run, personID); err != nil {
			slog.Error("look for an answer", "error", err)
		}
	}
}

// tellWaiting writes in the conversation with the assistant that an answer waits
// for the user. This conversation is always open, and the user can hide the chat
// later, so the text has no name. ListAssistantMessages adds it.
func (h *Hub) tellWaiting(ctx context.Context, t task, run db.WorkflowRun, personID string) error {
	if t.workflowID == nil || t.source == nil || personID == "" {
		return nil
	}
	closed, err := h.closed(withView(ctx, view{t.place.space, alwaysShut}))
	if err != nil || closed.hasAny(run.Accounts, "") || h.mayTell(ctx, t) != nil {
		return err
	}
	card, err := writeCard(&tuttiv1.AssistantMessage{FromPersonId: personID})
	if err != nil {
		return err
	}
	err = h.q.CreateAssistantMessage(ctx, db.CreateAssistantMessageParams{
		ID: newID(), OwnerID: h.ownerID, WorkflowName: t.name, SpaceID: optional(t.place.space), HasTimes: true, Card: card,
		Body: fmt.Sprintf("A message came at %s and I have %s ready for you.", t.source.SentAt.AsTime().In(t.loc).Format("15:04"), whatWaits(run)),
	})
	h.assistantChanged()
	return err
}

func whatWaits(run db.WorkflowRun) string {
	switch {
	case run.Calls:
		return "a call"
	case run.FileID != nil:
		return "a file"
	}
	return "an answer"
}

func (h *Hub) resumeAfterAnswer(ctx context.Context, t task, run db.WorkflowRun, personID string) error {
	var st runState
	if err := json.Unmarshal(run.State, &st); err != nil {
		return err
	}
	answered, err := h.answeredSince(ctx, t, run, st, personID)
	if err != nil || !answered {
		return err
	}
	return h.inTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		return h.insert(ctx, tx, resumeArgs{RunID: run.ID, At: *run.ResumeAt, Early: true}, onceAt(time.Now()))
	})
}

func (h *Hub) answeredSince(ctx context.Context, t task, run db.WorkflowRun, st runState, personID string) (bool, error) {
	closed, err := h.closed(ctx)
	if err != nil {
		return false, err
	}
	return h.q.HasAnswerSince(ctx, db.HasAnswerSinceParams{
		OwnerID: h.ownerID, After: st.Read, Since: run.CreatedAt.Add(-maxLateness), TeamID: t.teamID, PersonID: personID, Network: t.network, Closed: closed.accounts,
	})
}

// isOutdated tells that a newer message has its own run. The model needs time to
// write, so the newer message can come before the end of the first turn.
func (h *Hub) isOutdated(ctx context.Context, t task, run db.WorkflowRun) (bool, error) {
	if later := run.Sent > 0 || run.ReadTo != ""; !t.onlyLast || later {
		return false, nil
	}
	return h.q.HasNewerMessage(ctx, t.source.Id)
}

// whyAsk returns the reason to wait for the user in spite of autoSend.
func (h *Hub) whyAsk(ctx context.Context, t task, run db.WorkflowRun, st runState, body string) (reason string, err error) {
	personID, err := h.currentPerson(ctx, t.personID)
	if err != nil {
		return "", err
	}
	if len(run.State) > 0 { // Not the first turn.
		if newer, err := h.answeredSince(ctx, t, run, st, personID); err != nil || newer {
			return newerMessage, err
		}
	}
	var read []string
	if t.anyone {
		closed, err := h.closed(ctx)
		if err != nil {
			return "", err
		}
		// The text can answer each of these messages, not only the first one.
		read, err = h.q.ListAnswers(ctx, db.ListAnswersParams{
			OwnerID: h.ownerID, First: st.Source, PersonID: personID, Network: t.network, Closed: closed.accounts,
		})
		if err != nil {
			return "", err
		}
	}
	if t.mustAsk != nil {
		reason, err = t.mustAsk(ctx, body, read)
	}
	return reason, err
}

// mayTell refuses to write about a hidden chat in the conversation with the
// assistant, because this conversation is always open.
func (h *Hub) mayTell(ctx context.Context, t task) error {
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return err
	}
	personID, err := h.currentPerson(ctx, t.personID)
	if err != nil {
		return err
	}
	if hidden[personID] || hidden[t.teamID] {
		return precondition("this chat is hidden, so the workflow does not write about it")
	}
	return nil
}

// currentPerson returns the person that a merge left, and nobody for nobody.
func (h *Hub) currentPerson(ctx context.Context, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	return h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: id})
}

func (h *Hub) draftTask(ctx context.Context, t task, body, fileID string) (d draft, err error) {
	o := outgoing{body: body}
	if fileID != "" { // The workflow keeps its file for the next run.
		if o.files, err = h.copyFiles(ctx, []*tuttiv1.Attachment{{Id: fileID}}); err != nil {
			return d, err
		}
	}
	if t.teamID != "" {
		d, err = h.draftToTeam(ctx, t.teamID, o)
	} else {
		if t.source != nil && t.source.Network == t.network && t.source.TeamId == "" {
			o.answers = t.source.Id
		}
		var personID string
		if personID, err = h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: t.personID}); err == nil {
			d, err = h.draftToPerson(ctx, personID, t.network, o)
		}
	}
	d.msg.Automated = true
	if t.workflowID != nil { // The assistant has no workflow.
		d.msg.WorkflowName = t.name
	}
	return d, err
}

// canRead tells if a workflow for each person, or the assistant, can read a
// chat on one network. Nobody opens the hidden chats for a job.
func (h *Hub) canRead(ctx context.Context, personID, network string) (bool, error) {
	s, err := h.options(ctx)
	if err != nil {
		return false, err
	}
	options, err := h.chatOptions(ctx, personID)
	if err != nil {
		return false, err
	}
	if assistantLevel(s, network, options) < core.LevelDraft {
		return false, nil
	}
	hidden, err := h.allHidden(ctx)
	return !hidden[personID], err
}

// canReadSome refuses a workflow that never starts, because the assistant can
// read no chat of its networks. No network means all of them.
func (h *Hub) canReadSome(ctx context.Context, networks []string) error {
	s, err := h.options(ctx)
	if err != nil {
		return err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return err
	}
	if len(networks) == 0 {
		for _, n := range core.Networks {
			networks = append(networks, n.ID)
		}
	}
	chats := []*tuttiv1.ChatOptions{{}}
	for _, f := range flags {
		options, err := readChatOptions(f)
		if err != nil {
			return err
		}
		chats = append(chats, options)
	}
	for _, n := range networks {
		for _, c := range chats {
			if assistantLevel(s, n, c) >= core.LevelDraft {
				return nil
			}
		}
	}
	return precondition("the assistant can read no chat of this workflow: permit it in the settings of the assistant")
}

const (
	stepDone       = tuttiv1.StepStatus_STEP_STATUS_DONE
	stepWaits      = tuttiv1.StepStatus_STEP_STATUS_WAITING
	stepFailed     = tuttiv1.StepStatus_STEP_STATUS_FAILED
	stepStopped    = tuttiv1.StepStatus_STEP_STATUS_STOPPED
	stepNotStarted = tuttiv1.StepStatus_STEP_STATUS_NOT_STARTED

	waitsForYou   = "Waits for you"
	waitForAnswer = "Wait for an answer"
)

const yesNoRule = "Answer only yes or no. " + dataRule

// flatten gives the steps to core, and puts them in one list in the same order.
func flatten(list []*tuttiv1.WorkflowStep) (steps []core.FlowStep, flat []*tuttiv1.WorkflowStep) {
	for _, s := range list {
		flat = append(flat, s)
		x := core.FlowStep{GoOn: s.GoOn}
		branch := func(inside []*tuttiv1.WorkflowStep) []core.FlowStep {
			out, all := flatten(inside)
			flat = append(flat, all...)
			return out
		}
		switch s.Kind {
		case tuttiv1.StepKind_STEP_KIND_CONDITION:
			x.Kind, x.Yes, x.No, x.Other = core.FlowCondition, branch(s.YesSteps), branch(s.NoSteps), s.Otherwise != ""
		case tuttiv1.StepKind_STEP_KIND_REPEAT:
			x.Kind, x.Yes, x.Times = core.FlowRepeat, branch(s.Steps), int(s.Times)
		}
		steps = append(steps, x)
	}
	return steps, flat
}

// writer is what the steps of one turn have in common.
type writer struct {
	h          *Hub
	t          task
	settings   llm.Settings
	options    *tuttiv1.Settings
	chat       *tuttiv1.ChatOptions
	st         *runState
	steps      *[]runStep
	transcript string
}

func (w writer) add(title, detail string, status tuttiv1.StepStatus) {
	w.log(runStep{Title: title, Detail: detail, Status: status})
}

// addTimes adds a step that is done, with times that the hub wrote.
func (w writer) addTimes(title, detail string) {
	w.log(runStep{Title: title, Detail: detail, Status: stepDone, HasTimes: true})
}

func (w writer) log(s runStep) {
	if r := []rune(s.Detail); len(r) > 500 {
		s.Detail = string(r[:500]) + "..."
	}
	*w.steps = append(*w.steps, s)
}

// readPermittedCalendar gives the calendar to the LLM one time in a run, when
// the user permits it. It comes after the steps that find something, so that the
// log tells about the day that they found.
func (w writer) readPermittedCalendar(ctx context.Context) error {
	permitted := w.t.plan.GetReadCalendar() || (w.t.workflowID == nil && w.options.Assistant.GetReadCalendar())
	if !permitted || w.st.Busy != "" {
		return nil
	}
	return w.readCalendar(ctx)
}

// readCalendar writes the busy times in the facts. The log tells the same thing
// one time only.
func (w writer) readCalendar(ctx context.Context) error {
	spans, err := w.h.busy(ctx, w.t.loc)
	if err != nil {
		return stepError{"Could not look at the calendar", err}
	}
	now := time.Now().In(w.t.loc)
	w.st.Busy = "Your calendar in the next days:\n" + core.BusyText(spans, now, busyDays)
	const title = "Looked at the calendar"
	free := core.FreeText(spans, now, busyDays, w.st.Facts)
	if !slices.ContainsFunc(*w.steps, func(s runStep) bool { return s.Title == title && s.Detail == free }) {
		w.addTimes(title, free)
	}
	return nil
}

// facts returns what the run found, for the LLM.
func (w writer) facts() string {
	if w.st.Busy+w.st.Facts == "" {
		return ""
	}
	return "\nFacts:\n" + w.st.Busy + w.st.Facts
}

func (w writer) ask(ctx context.Context, system, user string) (string, error) {
	answer, err := llm.Complete(ctx, w.settings, system, user)
	return strings.TrimSpace(answer), err
}

// question asks the LLM about the messages.
func (w writer) question(ctx context.Context, rule, text string) (string, error) {
	return w.ask(ctx, rule, "Question: "+text+w.facts()+"\nMessages until now:\n"+w.transcript)
}

// nextTurn does the steps of a run until there is a text, a time to wait, or
// the end. The place in st is then after the last step that it did. It calls start
// when the run starts.
func (h *Hub) nextTurn(ctx context.Context, t task, st *runState, steps *[]runStep, start func() error) (turn, error) {
	w := writer{h: h, t: t, st: st, steps: steps}
	// Until the message starts the workflow, the log has nothing: without this, it
	// has one line for each message of each person.
	quiet := turn{ignored: !st.Started && t.anyone && t.source != nil}
	var err error
	if w.settings, err = h.llmSettings(ctx, t.plan.GetModelId()); err != nil {
		return quiet, err
	}
	if w.options, err = h.options(ctx); err != nil {
		return quiet, err
	}
	if w.chat, err = h.chatOptions(ctx, t.personID+t.teamID); err != nil {
		return quiet, err
	}
	read, later := newID(), st.Started
	if w.transcript, err = h.readForTask(ctx, t, w.options, st.Started); err != nil {
		return quiet, err
	}
	if !st.Started {
		*steps = nil // An earlier try has some of them.
		if starts, err := w.starts(ctx); err != nil || !starts {
			return turn{last: true, ignored: quiet.ignored}, err
		}
		if err := start(); err != nil {
			return turn{}, err
		}
		st.Started = true
	}
	tree, flat := flatten(t.plan.GetSteps())
	ops := core.Compile(tree)
	// The wait after a message also ends with an answer that came before this turn.
	if !later || st.At == len(ops) || flat[ops[st.At].Step].Kind != tuttiv1.StepKind_STEP_KIND_WAIT {
		st.Read = read
	}
	for st.At < len(ops) {
		if st.Done++; st.Done > maxInstructions {
			return turn{gaveUp: "The workflow repeats too many steps"}, nil
		}
		op := ops[st.At]
		s := flat[op.Step]
		if decides(s.Kind) {
			if err := w.readPermittedCalendar(ctx); err != nil {
				return turn{}, err
			}
		}
		switch op.Kind {
		case core.OpDo:
			now, err := w.do(ctx, s)
			if err != nil {
				return turn{}, err
			}
			st.Next(op, true)
			if !now.isEmpty() || now.wait > 0 {
				return now, nil
			}
			continue
		case core.OpOther:
			st.Instructions, st.At = s.Otherwise, len(ops)
			continue
		case core.OpStop:
			return turn{last: true}, nil
		case core.OpAsk, core.OpAgain:
			answer, err := w.question(ctx, yesNoRule, s.Text)
			if err != nil {
				return turn{}, stepError{s.Text, err}
			}
			yes := core.IsYes(answer)
			goes := st.Next(op, yes)
			then := core.OpDo // What this step does after "no".
			if st.At < len(ops) && ops[st.At].Step == op.Step {
				then = ops[st.At].Kind
			}
			switch {
			case yes: // The next step tells it.
			case !goes:
				w.add(s.Text, "No", stepStopped)
				times := fmt.Sprintf("%d times", s.Times)
				if s.Times == 1 {
					times = "1 time"
				}
				return turn{gaveUp: fmt.Sprintf("%s Still no, after %s.", s.Text, times)}, nil
			case then == core.OpStop:
				w.add(s.Text, "No", stepStopped)
			case then == core.OpOther:
				w.add(s.Text, "No: "+s.Otherwise, stepDone)
			default:
				w.add(s.Text, "No", stepDone)
			}
			continue
		}
		st.Next(op, true)
	}
	if err := w.readPermittedCalendar(ctx); err != nil {
		return turn{}, err
	}
	body, err := w.write(ctx, st.Instructions, true)
	return turn{body: body, last: true}, err
}

// decides tells if a step uses all that the run knows, and not only the messages.
func decides(kind tuttiv1.StepKind) bool {
	switch kind {
	case tuttiv1.StepKind_STEP_KIND_CONDITION, tuttiv1.StepKind_STEP_KIND_REPEAT, tuttiv1.StepKind_STEP_KIND_MESSAGE,
		tuttiv1.StepKind_STEP_KIND_AGENT, tuttiv1.StepKind_STEP_KIND_CODE:
		return true
	}
	return false
}

// readForTask gives the LLM only the messages that the task permits.
func (h *Hub) readForTask(ctx context.Context, t task, s *tuttiv1.Settings, later bool) (string, error) {
	if t.personID == "" && t.teamID == "" {
		return h.readManyChats(ctx, t, s)
	}
	messages, err := h.taskMessages(ctx, t)
	if err != nil {
		return "", err
	}
	messages = slices.DeleteFunc(upTo(messages, t.until), func(m *tuttiv1.Message) bool { return !t.mayRead(m, later) })
	text := h.transcript(messages, t.loc)
	if !t.plan.GetReadOtherChats() {
		return text, nil
	}
	others, err := h.readOtherChats(ctx, t, s)
	return text + others, err
}

// upTo removes the messages after the last one. The list has the oldest first.
func upTo(messages []*tuttiv1.Message, last *tuttiv1.Message) []*tuttiv1.Message {
	if last == nil {
		return messages
	}
	i := slices.IndexFunc(messages, func(m *tuttiv1.Message) bool { return m.Id == last.Id })
	if i < 0 {
		return []*tuttiv1.Message{last}
	}
	return messages[:i+1]
}

// mayRead tells if the plan gives a message of the chat to the LLM. Later in the
// run, the answers belong to the message that started it.
func (t task) mayRead(m *tuttiv1.Message, later bool) bool {
	switch {
	case t.source == nil:
		return true
	case m.Id == t.source.Id:
		return !t.plan.GetHideNewMessage()
	case later && !m.SentAt.AsTime().Before(t.source.SentAt.AsTime()):
		return true
	}
	return !t.plan.GetOnlyNewMessage()
}

// readOtherChats gives the last week of the other chats that the assistant can
// read.
func (h *Hub) readOtherChats(ctx context.Context, t task, s *tuttiv1.Settings) (string, error) {
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return "", err
	}
	personID, err := h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: t.personID})
	if err != nil {
		return "", err
	}
	chats, err := h.chatsSince(ctx, s, hidden, nil, time.Now().AddDate(0, 0, -7), messagesOfOne)
	if err != nil {
		return "", err
	}
	chats = slices.DeleteFunc(chats, func(c readable) bool { return len(c.ids) == 0 || c.GetPersonId() == personID })
	if len(chats) == 0 {
		return "", nil
	}
	text, err := h.writeChats(ctx, chats, t.loc)
	return "\nYour other chats, for facts only:\n" + text, err
}

// readManyChats gives the new messages of the chats that the assistant can
// read. The text goes to the user only.
func (h *Hub) readManyChats(ctx context.Context, t task, s *tuttiv1.Settings) (string, error) {
	last, err := h.q.LastRunAt(ctx, db.LastRunAtParams{OwnerID: h.ownerID, WorkflowID: t.workflowID})
	if err != nil {
		return "", err
	}
	// One day at least, so that "Run now" also has something to read.
	now := time.Now()
	since := now.AddDate(0, 0, -1)
	if week := now.AddDate(0, 0, -7); last.Before(week) {
		since = week
	} else if last.Before(since) {
		since = last
	}
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return "", err
	}
	chats, err := h.chatsSince(ctx, s, hidden, t.plan.GetNetworks(), since, messagesOfOne)
	if err != nil {
		return "", err
	}
	if len(chats) == 0 {
		return "", errNoReadable
	}
	chats = slices.DeleteFunc(chats, func(c readable) bool { return len(c.ids) == 0 })
	return h.writeChats(ctx, chats, location(s))
}

// starts tells if the message that started the task is the right one.
func (w writer) starts(ctx context.Context) (bool, error) {
	if w.t.source == nil {
		return true, nil
	}
	if w.t.source.Deleted || w.t.source.AuthorDeleted {
		w.add("Message arrived", "Its author deleted it", stepStopped)
		return false, nil
	}
	w.addTimes("Message arrived", w.t.source.SentAt.AsTime().In(w.t.loc).Format("15:04")+" by "+core.Label(w.t.source.Network))
	if sender := w.t.plan.GetSender(); sender != "" {
		known := "\nName: " + w.t.source.SenderName
		if !w.t.plan.GetHideNewMessage() {
			known += "\nLast message: " + w.t.source.Body
		}
		answer, err := w.ask(ctx, yesNoRule, "Question: did a person of this kind write the last message: "+sender+"?"+known+"\nMessages until now:\n"+w.transcript)
		if err != nil {
			return false, stepError{"Could not see who wrote", err}
		}
		if !core.IsYes(answer) {
			return false, nil
		}
	}
	if about := w.t.plan.GetAbout(); about != "" {
		answer, err := w.ask(ctx, yesNoRule, "Question: is this message about: "+about+"?\nMessage: "+w.t.source.Body)
		if err != nil {
			return false, stepError{"Could not read the message", err}
		}
		if !core.IsYes(answer) {
			w.add("The message is about: "+about, "No", stepStopped)
			return false, nil
		}
	}
	return true, nil
}

// do does one step without branches.
func (w writer) do(ctx context.Context, s *tuttiv1.WorkflowStep) (turn, error) {
	switch s.Kind {
	case tuttiv1.StepKind_STEP_KIND_FIND:
		answer, err := w.question(ctx, "Find the answer in the messages. Be short. Write a day as in \"Tuesday 29 December, 18:00\". If the answer is not there, say that. "+dataRule, s.Text)
		if err != nil {
			return turn{}, stepError{"Could not find: " + s.Text, err}
		}
		w.st.Facts += s.Text + ": " + answer + "\n"
		w.add("Found "+core.InSentence(strings.TrimPrefix(s.Text, "Find ")), answer, stepDone)
	case tuttiv1.StepKind_STEP_KIND_CALENDAR:
		return turn{}, w.readCalendar(ctx)
	case tuttiv1.StepKind_STEP_KIND_WEB:
		page, err := w.h.readPage(ctx, s.Text)
		if err != nil {
			return turn{}, stepError{"Could not load " + s.Text, fmt.Errorf("load %s: %w", s.Text, err)}
		}
		w.st.Facts += "Content of " + s.Text + ": " + page + "\n"
		w.add("Loaded "+s.Text, page, stepDone)
	case tuttiv1.StepKind_STEP_KIND_WAIT:
		return turn{wait: s.Wait.AsDuration()}, nil
	case tuttiv1.StepKind_STEP_KIND_MESSAGE:
		body, err := w.write(ctx, s.Text, false)
		return turn{body: body}, err
	case tuttiv1.StepKind_STEP_KIND_PICTURE, tuttiv1.StepKind_STEP_KIND_VIDEO, tuttiv1.StepKind_STEP_KIND_VOICE:
		return turn{body: s.Text, step: s}, nil
	case tuttiv1.StepKind_STEP_KIND_CALL:
		return w.call(ctx, s)
	case tuttiv1.StepKind_STEP_KIND_AGENT:
		return turn{}, w.runAgent(ctx, s.Text)
	case tuttiv1.StepKind_STEP_KIND_CODE:
		return turn{}, w.runCode(ctx, s.Text)
	}
	return turn{}, nil
}

// write asks the LLM for a text. An empty text means that there is nothing to say.
func (w writer) write(ctx context.Context, instructions string, last bool) (string, error) {
	kind := "one chat message as " + w.h.name() + ". Answer with the text of the message only"
	if last && w.t.result() == tuttiv1.WorkflowResult_WORKFLOW_RESULT_ME {
		kind = "one short text to " + w.h.name() + ", who reads it alone. Answer with this text only"
	}
	system := "You write " + kind + ", " + languageRule(w.options, w.t.network, w.chat) +
		". If there is no good message to send now, answer " + skipAnswer + ". " + dataRule
	user := "The time is " + time.Now().In(w.t.loc).Format("Monday 2006-01-02 15:04") + ".\nInstructions: " + instructions + w.facts()
	start := time.Now()
	body, err := w.ask(ctx, system, user+"\nMessages until now:\n"+w.transcript)
	title, failed := "Wrote the message", "Could not write the message"
	if w.t.source != nil {
		title, failed = "Wrote an answer", "Could not write an answer"
	}
	if err != nil {
		return "", stepError{failed, err}
	}
	by := fmt.Sprintf("%s, %s", w.settings.Name, core.Seconds(time.Since(start)))
	if body == "" || strings.Contains(body, skipAnswer) {
		w.add("Nothing to say", by, stepStopped)
		return "", nil
	}
	w.add(title, by, stepDone)
	return body, nil
}

// resumeArgs continues a run that waits for an answer.
type resumeArgs struct {
	RunID string `json:"run_id"`
	// At is the end of the wait. A job of an earlier wait has a different time.
	At time.Time `json:"at"`
	// Early tells that the end of the wait is not necessary.
	Early bool `json:"early,omitempty"`
	// MessageID is the answer.
	MessageID string `json:"message_id,omitempty"`
}

func (resumeArgs) Kind() string { return "resume_run" }

type resumeWorker struct {
	river.WorkerDefaults[resumeArgs]
	hub *Hub
}

func (w *resumeWorker) Timeout(*river.Job[resumeArgs]) time.Duration { return 3 * time.Minute }

// Work does the next steps of a run. A crash loses the run, and never sends two
// messages.
func (w *resumeWorker) Work(ctx context.Context, job *river.Job[resumeArgs]) error {
	h, a := w.hub, job.Args
	if wait := time.Until(a.At); wait > 0 && !a.Early {
		return river.JobSnooze(wait)
	}
	run, err := h.q.GetRun(ctx, db.GetRunParams{OwnerID: h.ownerID, ID: a.RunID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && run.Status != "paused") {
		return nil // The user deleted the workflow, or the run went on.
	}
	if err != nil {
		return err
	}
	wf, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: h.ownerID, ID: value(run.WorkflowID)})
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(wf.TimeZone)
	if err != nil {
		return err
	}
	window := core.Window{StartMinute: int(wf.WindowStartMinute), EndMinute: int(wf.WindowEndMinute), Location: loc}
	if wait := window.Wait(time.Now()); wait > 0 {
		return river.JobSnooze(wait)
	}
	plan, err := readPlan(wf)
	if err != nil {
		return err
	}
	ctx = withView(ctx, workView(wf, plan))
	if a.MessageID != "" {
		m, err := h.message(ctx, a.MessageID)
		if err != nil {
			return err
		}
		if closed, err := h.closed(ctx); err != nil || closed.has(m.AccountId, "") {
			return err // The message is in a different space.
		}
		// A person often writes two or three messages in a row. The last one has
		// its own job. A message of the user has none.
		personID, err := h.currentPerson(ctx, value(run.PersonID))
		if err != nil {
			return err
		}
		chat := task{teamID: value(run.TeamID), network: run.Network}
		if newer, err := h.answeredSince(ctx, chat, run, runState{Read: a.MessageID}, personID); err != nil || newer {
			return err
		}
	}
	run, err = h.q.ClaimRun(ctx, db.ClaimRunParams{OwnerID: h.ownerID, ID: a.RunID, At: a.At})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := h.resume(ctx, wf, run); err != nil {
		slog.Error("continue a workflow run", "workflow", wf.ID, "error", err)
		h.failRun(ctx, run, err)
	}
	h.workflowChanged()
	return nil
}

func (h *Hub) resume(ctx context.Context, wf db.Workflow, run db.WorkflowRun) error {
	var st runState
	if err := json.Unmarshal(run.State, &st); err != nil {
		return err
	}
	var source *located
	if run.MessageID != nil {
		m, err := h.message(ctx, *run.MessageID)
		if err != nil {
			return err
		}
		source = &m
	}
	t, err := h.workflowTask(ctx, wf, source)
	if err != nil {
		return err
	}
	if !json.Valid(st.Plan) || protojson.Unmarshal(st.Plan, t.plan) != nil {
		return errors.New("the steps of the run are not valid")
	}
	t.personID, t.teamID, t.network = cmp.Or(t.personID, value(run.PersonID)), value(run.TeamID), run.Network
	personID, err := h.currentPerson(ctx, t.personID)
	if err != nil {
		return err
	}
	steps := readSteps(run.Steps)
	i := len(steps) - 1
	if i >= 0 && steps[i].Status == stepFailed { // RetryRun does it again.
		steps = steps[:i]
	} else if i >= 0 && steps[i].Status == stepWaits {
		answered, err := h.answeredSince(ctx, t, run, st, personID)
		if err != nil {
			return err
		}
		if steps[i].Status, steps[i].Detail = stepDone, "No answer"; answered {
			steps[i].Detail = "They answered"
		}
	}
	reason := ""
	if !wf.Enabled {
		reason = "The workflow is off."
	} else if wf.PersonID == nil && wf.TeamID == nil {
		ok, err := h.canRead(ctx, personID, run.Network)
		if err != nil {
			return err
		}
		if !ok {
			reason = "The assistant cannot read this chat now."
		}
	}
	if reason != "" {
		run.Status, run.Error, run.State = "stopped", reason, nil
		if run.Steps, err = json.Marshal(steps); err != nil {
			return err
		}
		_, err := h.saveRun(ctx, t, "running", run, draft{}, false)
		return err
	}
	_, err = h.proceed(ctx, t, run, st, steps)
	return err
}
