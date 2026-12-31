package hub_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const (
	find      = v1.StepKind_STEP_KIND_FIND
	condition = v1.StepKind_STEP_KIND_CONDITION
	repeat    = v1.StepKind_STEP_KIND_REPEAT
	wait      = v1.StepKind_STEP_KIND_WAIT
	message   = v1.StepKind_STEP_KIND_MESSAGE
	onMessage = v1.TriggerKind_TRIGGER_KIND_MESSAGE
	atATime   = v1.TriggerKind_TRIGGER_KIND_SET_TIME
	toMe      = v1.WorkflowResult_WORKFLOW_RESULT_ME
	toDraft   = v1.WorkflowResult_WORKFLOW_RESULT_DRAFT
)

// script is an LLM that a function answers for. The function gets the rule and
// the question.
func script(t *testing.T, e *Env, answer func(system, prompt string) string) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&in)
		text := answer(in.Messages[0].Content, in.Messages[1].Content)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": text}}}})
	}))
	t.Cleanup(s.Close)
	setLLM(t, e, s.URL, "")
}

// says writes the instructions back, and answers yes when the prompt has a word.
func says(word string) func(system, prompt string) string {
	return func(system, prompt string) string {
		if strings.HasPrefix(system, "Answer only yes or no") {
			if strings.Contains(prompt, word) {
				return "Yes"
			}
			return "No"
		}
		_, text, found := strings.Cut(prompt, "Instructions: ")
		if !found {
			return "The LLM found it."
		}
		text, _, _ = strings.Cut(text, "\n")
		return text
	}
}

func assistantReads(t *testing.T, e *Env) {
	t.Helper()
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
}

// onlyRun waits until the only run has a status.
func onlyRun(t *testing.T, e *Env, status v1.RunStatus) *v1.WorkflowRun {
	t.Helper()
	var list []*v1.WorkflowRun
	e.Eventually(status.String(), func() bool {
		list = runs(t, e)
		return len(list) == 1 && list[0].Status == status
	})
	return list[0]
}

// askForADate asks for a date until there is one, then answers.
func askForADate(times int32) *v1.WorkflowPlan {
	return &v1.WorkflowPlan{Trigger: onMessage, Steps: []*v1.WorkflowStep{{
		Kind: condition, Text: "Is there a date?", NoSteps: []*v1.WorkflowStep{{
			Kind: repeat, Text: "Is there a date now?", Times: times, Steps: []*v1.WorkflowStep{
				{Kind: message, Text: "Which day?"}, {Kind: wait, Wait: durationpb.New(24 * time.Hour)},
			},
		}},
	}}}
}

func resumeAt(t *testing.T, e *Env, run string) time.Time {
	t.Helper()
	var at time.Time
	if err := e.Pool.QueryRow(t.Context(), "SELECT resume_at FROM workflow_run WHERE id = $1", run).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func early(t *testing.T, e *Env, run string) time.Time {
	t.Helper()
	at := time.Now().Add(-time.Second).Truncate(time.Millisecond)
	if _, err := e.Pool.Exec(t.Context(), "UPDATE workflow_run SET resume_at = $2 WHERE id = $1", run, at); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestWorkflowAsksUntilThereIsAnAnswer(t *testing.T) {
	t.Parallel()
	e := Start(t)
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("Tuesday"))
	w := workflow(bob, false, "See you there")
	w = allDay(t, e, w, askForADate(3))

	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED)
	e.Eventually("the question leaves", func() bool { return slices.Equal(e.Sent(), []string{"sms:Which day?"}) })
	if s := run.Steps[len(run.Steps)-1]; s.Title != "Wait for an answer" || s.Detail != "1 day at most" || run.Sent != 1 {
		t.Errorf("the run waits: %v", run)
	}
	// A job of an earlier wait does nothing, and a job before its time waits.
	if err := e.Hub.WorkResume(t.Context(), run.Id, time.Now().Add(-time.Hour)); err != nil {
		t.Error(err)
	}
	if err := e.Hub.WorkResume(t.Context(), run.Id, resumeAt(t, e, run.Id)); err == nil {
		t.Error("the wait ends too early")
	}
	e.Receive("sms", "+33600000003", "Bob", "I do not know")
	e.Eventually("the second question", func() bool { return len(e.Sent()) == 2 })
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED)
	e.Receive("sms", "+33600000003", "Bob", "Tuesday at six")
	run = onlyRun(t, e, v1.RunStatus_RUN_STATUS_SENT)
	e.Eventually("the answer", func() bool {
		return slices.Equal(e.Sent(), []string{"sms:Which day?", "sms:Which day?", "sms:See you there"})
	})
	if run.Sent != 3 || !slices.ContainsFunc(run.Steps, func(s *v1.RunStep) bool { return s.Detail == "They answered" }) {
		t.Errorf("the run: %v", run)
	}
	if m := last(t, e, bob); !m.Automated || m.WorkflowName != w.Name {
		t.Errorf("the last message: %v", m)
	}
	// The end of the wait comes after the end of the run.
	if err := e.Hub.WorkResume(t.Context(), run.Id, time.Now()); err != nil || len(e.Sent()) != 3 {
		t.Errorf("a late job: %v, sent %v", err, e.Sent())
	}
}

func TestWorkflowGivesUpAndTellsTheUser(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("Tuesday"))
	allDay(t, e, workflow(bob, false, "See you there"), askForADate(1))
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED)
	if err := e.Hub.WorkResume(ctx, run.Id, early(t, e, run.Id)); err != nil {
		t.Fatal(err)
	}
	run = onlyRun(t, e, v1.RunStatus_RUN_STATUS_STOPPED)
	e.Eventually("one question", func() bool { return len(e.Sent()) == 1 })
	if run.Error != "Is there a date now? Still no, after 1 time." {
		t.Errorf("run = %v", run)
	}
	if !slices.ContainsFunc(run.Steps, func(s *v1.RunStep) bool { return s.Detail == "No answer" }) {
		t.Errorf("steps = %v", run.Steps)
	}
}

// Each message in the middle of a workflow waits for the user too.
func TestWorkflowContinuesAfterAnApproval(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("Tuesday"))
	w := allDay(t, e, workflow(bob, false, "See you there"), askForADate(3))
	w.AutoSend = false
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING)
	// The next message does not start a second run in the same chat.
	e.Receive("sms", "+33600000003", "Bob", "Are you there?")
	if list := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows[0].RecentRuns; len(list) != 1 || list[0].TargetName != "Bob" || len(e.Sent()) != 0 {
		t.Fatalf("runs = %v, sent %v", list, e.Sent())
	}
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run.Id, Body: "Which day, Bob?"}))(t)
	e.Eventually("the question leaves", func() bool { return slices.Contains(e.Sent(), "sms:Which day, Bob?") })
	// He wrote before the question, so this is no answer to it.
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED)
	e.Receive("sms", "+33600000003", "Bob", "I do not know")
	run = onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING)
	Must(e.DismissRun(ctx, &v1.DismissRunRequest{RunId: run.Id}))(t)
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_DISMISSED)
	if len(e.Sent()) != 1 {
		t.Errorf("sent %v", e.Sent())
	}
}

func TestUserStopsARunThatWaits(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("Tuesday"))
	w := allDay(t, e, workflow(bob, false, "See you there"), askForADate(3))
	pause := func() string {
		t.Helper()
		if _, err := e.Pool.Exec(ctx, "DELETE FROM workflow_run"); err != nil {
			t.Fatal(err)
		}
		e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
		return onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED).Id
	}
	pause()
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	if r := onlyRun(t, e, v1.RunStatus_RUN_STATUS_STOPPED); r.Error != "You changed the workflow." {
		t.Errorf("after a change: %v", r)
	}
	id := pause()
	Must(e.StopWorkflows(ctx, &v1.StopWorkflowsRequest{}))(t)
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_STOPPED)
	if err := e.Hub.WorkResume(ctx, id, early(t, e, id)); err != nil {
		t.Error(err)
	}
	// "Run now" of a workflow that is off ends at its first wait.
	if _, err := e.Pool.Exec(ctx, "DELETE FROM workflow_run"); err != nil {
		t.Fatal(err)
	}
	r := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t).Run
	if err := e.Hub.WorkResume(ctx, r.Id, early(t, e, r.Id)); err != nil {
		t.Error(err)
	}
	if r := onlyRun(t, e, v1.RunStatus_RUN_STATUS_STOPPED); r.Error != "The workflow is off." {
		t.Errorf("a workflow that is off: %v", r)
	}
	// A state that no version wrote is a failed run.
	w.Enabled = true
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
	for _, state := range []string{`[]`, `{"plan": {"steps": 3}}`} {
		id = pause()
		if _, err := e.Pool.Exec(ctx, "UPDATE workflow_run SET state = $2 WHERE id = $1", id, state); err != nil {
			t.Fatal(err)
		}
		if err := e.Hub.WorkResume(ctx, id, early(t, e, id)); err != nil {
			t.Error(err)
		}
		onlyRun(t, e, v1.RunStatus_RUN_STATUS_FAILED)
	}
	// After a stop of the hub, it is not known what a run did.
	id = pause()
	if _, err := e.Pool.Exec(ctx, "UPDATE workflow_run SET status = 'running' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	e.Restart()
	if r := onlyRun(t, e, v1.RunStatus_RUN_STATUS_FAILED); r.Error != "Tutti stopped during the run." {
		t.Errorf("after a stop: %v", r)
	}
}

// The chat and the user do not wait while the model writes.
func TestSomethingHappensWhileTheWorkflowWrites(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		during string
		event  func(e *Env)
		want   v1.RunStatus
		sent   int
	}{
		"an answer before the wait ends it": {
			"Question: the day", func(e *Env) { e.Receive("sms", "+33600000003", "Bob", "Tuesday") }, v1.RunStatus_RUN_STATUS_SENT, 2,
		},
		"a newer message stops the send": {
			"Instructions: See you there", func(e *Env) { e.Receive("sms", "+33600000003", "Bob", "No, wait") }, v1.RunStatus_RUN_STATUS_WAITING, 1,
		},
		"after a stop, nothing leaves": {"Instructions: See you there", func(e *Env) {
			_, _ = e.StopWorkflows(context.Background(), &v1.StopWorkflowsRequest{})
		}, v1.RunStatus_RUN_STATUS_STOPPED, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := Start(t)
			bob := e.Receive("sms", "+33600000003", "Bob", "hello")
			var once sync.Once
			script(t, e, func(system, prompt string) string {
				if strings.Contains(prompt, x.during) {
					once.Do(func() { x.event(e) })
				}
				return says("x")(system, prompt)
			})
			allDay(t, e, workflow(bob, false, "See you there"), &v1.WorkflowPlan{Trigger: onMessage, OnlyNewMessage: true, Steps: []*v1.WorkflowStep{
				{Kind: message, Text: "Which day?"}, {Kind: find, Text: "the day"}, {Kind: wait, Wait: durationpb.New(time.Hour)},
			}})
			e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
			if x.want != v1.RunStatus_RUN_STATUS_SENT {
				onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED)
				e.Receive("sms", "+33600000003", "Bob", "Tuesday")
			}
			onlyRun(t, e, x.want)
			e.Eventually("the messages", func() bool { return len(e.Sent()) == x.sent })
		})
	}
}

func TestBranchesOfAWorkflow(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "Tuesday")
	run := func(steps ...*v1.WorkflowStep) *v1.WorkflowRun {
		t.Helper()
		w := workflow(bob, false, "the end")
		w.Plan = &v1.WorkflowPlan{Steps: steps}
		id := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow.Id
		return Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: id}))(t).Run
	}
	script(t, e, says("Tuesday"))
	has := func(r *v1.WorkflowRun, title string) bool {
		return slices.ContainsFunc(r.Steps, func(s *v1.RunStep) bool { return s.Title == title })
	}
	branches := &v1.WorkflowStep{Kind: condition, Text: "Is there a date?", YesSteps: []*v1.WorkflowStep{{Kind: find, Text: "a"}}, NoSteps: []*v1.WorkflowStep{{Kind: find, Text: "b"}}}
	if r := run(branches, &v1.WorkflowStep{Kind: find, Text: "c"}); !has(r, "Found: a") || has(r, "Found: b") || !has(r, "Found: c") || r.Body != "the end" {
		t.Errorf("yes: %v", r)
	}
	script(t, e, says("Never"))
	if r := run(branches, &v1.WorkflowStep{Kind: find, Text: "c"}); has(r, "Found: a") || !has(r, "Found: b") || !has(r, "Found: c") || r.Body != "the end" {
		t.Errorf("no: %v", r)
	}
	if r := run(&v1.WorkflowStep{Kind: condition, Text: "x", GoOn: true}); r.Body != "the end" {
		t.Errorf("no goes on: %v", r)
	}
	if r := run(&v1.WorkflowStep{Kind: condition, Text: "x", Otherwise: "sorry"}, &v1.WorkflowStep{Kind: find, Text: "c"}); r.Body != "sorry" || has(r, "Found: c") {
		t.Errorf("no writes other text: %v", r)
	}
	if r := run(&v1.WorkflowStep{Kind: condition, Text: "x"}); r.Status != v1.RunStatus_RUN_STATUS_SKIPPED {
		t.Errorf("no stops: %v", r)
	}
	inside := &v1.WorkflowStep{Kind: repeat, Text: "x", Times: 20, GoOn: true, Steps: []*v1.WorkflowStep{{Kind: find, Text: "c"}}}
	if r := run(&v1.WorkflowStep{Kind: repeat, Text: "x", Times: 20, GoOn: true, Steps: []*v1.WorkflowStep{inside}}); r.Error != "the workflow repeats too many steps" {
		t.Errorf("a repeat without an end: %v", r.Error)
	}
}

func agents() *v1.Workflow {
	w := workflow("", true, "I am free")
	w.Target, w.Network, w.WindowStartMinute, w.WindowEndMinute = nil, "", 0, 24*60
	w.Plan = &v1.WorkflowPlan{Trigger: onMessage, Sender: "an estate agent", Networks: []string{"sms", "whatsapp"}}
	return w
}

func TestEachPersonOfAKindStartsAWorkflow(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	var asked atomic.Int64
	script(t, e, func(system, prompt string) string {
		if strings.Contains(prompt, "of this kind") {
			asked.Add(1)
		}
		return says("flat")(system, prompt)
	})
	_, err := e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: agents()})
	wantCode(t, err, connect.CodeFailedPrecondition) // The assistant can read no chat.
	assistantReads(t, e)
	w := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: agents()}))(t).Workflow
	if w.Target != nil || w.NextRunAt != nil {
		t.Errorf("workflow = %v", w)
	}
	_, err = e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// A person of a different kind gives no line in the log. A different network
	// does not start it.
	e.Receive("sms", "+33600000003", "Bob", "beer?")
	e.Receive("telegram", "@ann", "Ann", "the flat is free")
	e.Eventually("the first person", func() bool { return asked.Load() == 1 })
	// The user never wrote to this person, so the text waits.
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000009", FromName: "Camille", Body: "the flat is free"})
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING)
	if run.TargetName != "Camille" || run.Network != "whatsapp" || !strings.HasPrefix(run.Steps[len(run.Steps)-2].Detail, "You never wrote to this person") {
		t.Errorf("run = %v", run)
	}
	list := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows[0].RecentRuns
	if len(list) != 1 || list[0].TargetName != "Camille" {
		t.Errorf("runs of the workflow = %v", list)
	}
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run.Id}))(t)
	e.Eventually("the answer", func() bool { return slices.Equal(e.Sent(), []string{"whatsapp:I am free"}) })

	// Now the workflow answers alone, until the limit of the day. Never about money.
	camille := personOf(t, e, "Camille")
	answers := func(body string, status v1.RunStatus, detail string) {
		t.Helper()
		n := len(runs(t, e))
		e.Receive("whatsapp", "+33600000009", "Camille", body)
		e.Eventually(body, func() bool { return len(runs(t, e)) == n+1 && runs(t, e)[0].Status != v1.RunStatus_RUN_STATUS_RUNNING })
		r := runs(t, e)[0]
		if got := titles(r); r.Status != status || !strings.Contains(got, detail) {
			t.Errorf("%s: %v, %q", body, r.Status, got)
		}
	}
	answers("the flat has a lift", v1.RunStatus_RUN_STATUS_SENT, "")
	answers("the flat costs 900 euros", v1.RunStatus_RUN_STATUS_WAITING, "It is about a code, a password, or money.")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT, MaxMessagesADay: 2})
	answers("the flat is big", v1.RunStatus_RUN_STATUS_WAITING, "It sent 2 messages today already.")

	// The model does not read a chat that is off, or hidden.
	before := asked.Load()
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: camille}, Options: &v1.ChatOptions{Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}))(t)
	m, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000009", Body: "the flat is off"})
	if err := e.Hub.WorkTrigger(ctx, w.Id, m); err != nil {
		t.Error(err)
	}
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: camille}, Options: &v1.ChatOptions{}}))(t)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: camille}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	m, _ = receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000009", Body: "the flat is hidden"})
	if err := e.Hub.WorkTrigger(ctx, w.Id, m); err != nil {
		t.Error(err)
	}
	if asked.Load() != before {
		t.Errorf("the model got %d questions about a closed chat", asked.Load()-before)
	}
	if list := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows[0].RecentRuns; len(list) != 0 {
		t.Errorf("the runs of a hidden chat: %v", list)
	}
}

// The answer goes to the address and to the network of the message, also when
// the person has others.
func TestWorkflowAnswersOnTheNetworkTheyUsed(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := mergedFriend(t, e)
	other := e.Receive("sms", "+33600000007", "Sam 2", "second phone")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: sam, MergePersonId: other}))(t)
	script(t, e, says("x"))
	w := workflow(sam, false, "ok")
	allDay(t, e, w, &v1.WorkflowPlan{Trigger: onMessage, OnlyNewMessage: true, Networks: []string{"sms", "whatsapp"}})
	e.Receive("whatsapp", "+33600000001", "Sam", "one")
	e.Eventually("the first answer", func() bool { return slices.Equal(e.Sent(), []string{"whatsapp:ok"}) })
	e.Receive("sms", "+33600000001", "Sam", "two")
	e.Eventually("the second answer", func() bool { return len(e.Sent()) == 2 })
	if m := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages[1]; m.Network != "sms" || m.To[0] != "+33600000001" {
		t.Errorf("the answer went to %v", m)
	}
	_, err := e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: func() *v1.Workflow {
		x := workflow(sam, false, "ok")
		x.Plan = &v1.WorkflowPlan{Trigger: onMessage, Networks: []string{"sms", "telegram"}}
		return x
	}()})
	wantCode(t, err, connect.CodeNotFound)
}

func TestWorkflowWritesOnlyToTheUser(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	assistantReads(t, e)
	bob := e.Receive("sms", "+33600000003", "Bob", "I am late")
	e.Receive("telegram", "@ann", "Ann", "the secret of Ann")
	carol := e.Receive("sms", "+33600000004", "Carol", "the secret of Carol")
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: carol}, Options: &v1.ChatOptions{Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}))(t)
	var read atomic.Value
	script(t, e, func(system, prompt string) string {
		read.Store(prompt)
		if strings.Contains(system, "You are the assistant") {
			return "I know nothing."
		}
		return says("x")(system, prompt)
	})
	w := workflow("", true, "Bob is late")
	w.Target, w.Network = nil, ""
	now := time.Now().UTC()
	w.TimeZone, w.Plan = "UTC", &v1.WorkflowPlan{Trigger: atATime, Result: toMe, Networks: []string{"sms"}, At: &v1.SetTime{Minute: int32(now.Hour()*60 + now.Minute())}}
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	if next := w.NextRunAt.AsTime(); next.Before(now) || next.After(now.Add(24*time.Hour)) || next.Hour()*60+next.Minute() != now.Hour()*60+now.Minute() {
		t.Errorf("next run = %v", next)
	}
	at := time.Now().Add(-time.Second).Truncate(time.Millisecond)
	start := func(at time.Time) {
		t.Helper()
		if _, err := e.Pool.Exec(ctx, "UPDATE workflow SET next_run_at = $2 WHERE id = $1", w.Id, at); err != nil {
			t.Fatal(err)
		}
		if err := e.Hub.WorkWorkflow(ctx, w.Id, at); err != nil {
			t.Fatal(err)
		}
	}
	start(at.AddDate(0, 0, -1)) // The computer was off all day.
	if len(runs(t, e)) != 0 {
		t.Error("a run on the wrong day")
	}
	start(at)
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_TOLD)
	if prompt := read.Load().(string); !strings.Contains(prompt, "I am late") || strings.Contains(prompt, "secret") {
		t.Errorf("the model read %q", prompt)
	}
	if run.Body != "Bob is late" || len(e.Sent()) != 0 {
		t.Errorf("run = %v, sent %v", run, e.Sent())
	}
	list := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages
	if len(list) != 1 || list[0].FromMe || list[0].Body != "Bob is late" || list[0].WorkflowName != "Check in" {
		t.Errorf("messages = %v", list)
	}
	// The assistant does not read it, because a workflow can read more chats.
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "Hello"}))(t)
	if strings.Contains(read.Load().(string), "Bob is late") {
		t.Error("the assistant read the text of a workflow")
	}

	// Three days later, it reads the messages of three days.
	if _, err := e.Pool.Exec(ctx, "UPDATE workflow_run SET created_at = created_at - interval '3 days'"); err != nil {
		t.Fatal(err)
	}
	if r := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t).Run; r.Status != v1.RunStatus_RUN_STATUS_TOLD {
		t.Errorf("run = %v", r)
	}

	// The conversation with the assistant is open, so a hidden chat is not in it.
	x := workflow(bob, true, "about Bob")
	x.Plan = &v1.WorkflowPlan{Result: toMe}
	x = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: x}))(t).Workflow
	if r := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: x.Id}))(t).Run; r.Status != v1.RunStatus_RUN_STATUS_TOLD {
		t.Errorf("one chat: %v", r)
	}
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: bob}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	before := len(Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages)
	if _, err := e.Pool.Exec(ctx, "UPDATE workflow SET next_run_at = $2, window_start_minute = 0, window_end_minute = 1440 WHERE id = $1", x.Id, at); err != nil {
		t.Fatal(err)
	}
	if err := e.Hub.WorkWorkflow(ctx, x.Id, at); err != nil {
		t.Fatal(err)
	}
	if n := len(Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages); n != before {
		t.Error("the text about a hidden chat is in the conversation with the assistant")
	}
}

func TestWorkflowSavesADraft(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	other := e.Receive("sms", "+33600000004", "Carol", "hello")
	script(t, e, says("x"))
	w := workflow(bob, true, "a draft")
	w.Plan = &v1.WorkflowPlan{Result: toDraft}
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	for range 2 {
		if r := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t).Run; r.Status != v1.RunStatus_RUN_STATUS_DRAFTED {
			t.Fatalf("run = %v", r)
		}
	}
	drafts := func() int { return len(Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Drafts) }
	take := func(person string) *v1.TakeDraftResponse {
		t.Helper()
		return Must(e.TakeDraft(ctx, &v1.TakeDraftRequest{Target: &v1.TakeDraftRequest_PersonId{PersonId: person}}))(t)
	}
	if d := take(other); drafts() != 2 || d.Body != "" {
		t.Errorf("the draft of a different chat: %v", d)
	}
	if d := take(bob); d.Body != "a draft" || d.Network != "sms" {
		t.Errorf("draft = %v", d)
	}
	// The second device gets nothing, so the user does not send it two times.
	if d := take(bob); d.Body != "" || drafts() != 0 || len(e.Sent()) != 0 {
		t.Errorf("a second draft: %v, sent %v", d, e.Sent())
	}
}

func TestResumeTellsADatabaseProblem(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	assistantReads(t, e)
	e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("flat"))
	w := agents()
	w.AutoSend = false
	w.Plan.Steps = []*v1.WorkflowStep{{Kind: wait, Wait: durationpb.New(time.Hour)}}
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
	e.Receive("sms", "+33600000003", "Bob", "the flat is free")
	id := onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED).Id
	var state []byte
	if err := e.Pool.QueryRow(ctx, "SELECT state FROM workflow_run WHERE id = $1", id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	// Before the claim, the queue gets the error. After it, the log has it.
	ends := 0
	for at := 1; at < 60 && ends == 0; at++ {
		if _, err := e.Pool.Exec(ctx, "UPDATE workflow_run SET status = 'paused', error = '', state = $2 WHERE id = $1", id, state); err != nil {
			t.Fatal(err)
		}
		err := e.Hub.WorkResume(WithFault(ctx, at), id, early(t, e, id))
		switch r := runs(t, e)[0]; r.Status {
		case v1.RunStatus_RUN_STATUS_PAUSED:
			if err == nil {
				t.Errorf("query %d failed, and nobody knows", at)
			}
		case v1.RunStatus_RUN_STATUS_FAILED:
		case v1.RunStatus_RUN_STATUS_WAITING:
			ends = at
		default:
			t.Errorf("after query %d: %v", at, r)
		}
	}
	if ends < 5 || len(e.Sent()) != 0 {
		t.Errorf("the run works after %d queries, sent %v", ends, e.Sent())
	}
	// At night, the run waits for the morning.
	window := "13 * 60, window_end_minute = 14 * 60"
	if time.Now().UTC().Hour() > 11 {
		window = "60, window_end_minute = 120"
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE workflow SET time_zone = 'UTC', window_start_minute = "+window); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE workflow_run SET status = 'paused', state = $2 WHERE id = $1", id, state); err != nil {
		t.Fatal(err)
	}
	if err := e.Hub.WorkResume(ctx, id, early(t, e, id)); err == nil {
		t.Error("the run goes on at night")
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE workflow SET window_start_minute = 0, window_end_minute = 1440"); err != nil {
		t.Fatal(err)
	}
	// The user closes the chat for the assistant while the run waits.
	if _, err := e.Pool.Exec(ctx, "UPDATE workflow_run SET status = 'paused', state = $2 WHERE id = $1", id, state); err != nil {
		t.Fatal(err)
	}
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_OFF})
	if err := e.Hub.WorkResume(ctx, id, early(t, e, id)); err != nil {
		t.Error(err)
	}
	if r := onlyRun(t, e, v1.RunStatus_RUN_STATUS_STOPPED); r.Error != "The assistant cannot read this chat now." {
		t.Errorf("run = %v", r)
	}
}

func TestProposalOfATimeAndOfAKindOfPerson(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000003", "Bob", "hello")
	assistantReads(t, e)
	propose := func(block string) (*v1.AssistantMessage, *v1.Workflow) {
		t.Helper()
		script(t, e, func(string, string) string { return "Here.\n```workflow\n" + block + "\n```" })
		Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "Hello"}))(t)
		list := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages
		m := list[len(list)-1]
		for _, w := range Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows {
			if w.Id == m.WorkflowId {
				return m, w
			}
		}
		return m, nil
	}
	_, w := propose(`{"name": "Agents", "sender": "an estate agent", "networks": ["sms"], "trigger": "message", "result": "draft", "instructions": "x",
		"steps": [{"kind": "condition", "text": "A date?", "no": [{"kind": "repeat", "text": "A date?", "times": 3, "steps": [{"kind": "wait", "hours": 24}]}]}]}`)
	if w == nil || w.Enabled || w.AutoSend || w.Target != nil || w.Plan.Sender != "an estate agent" || w.Plan.Result != toDraft ||
		w.Plan.Steps[0].NoSteps[0].Steps[0].Wait.AsDuration() != 24*time.Hour {
		t.Errorf("a kind of person: %v", w)
	}
	if _, w = propose(`{"name": "Morning", "trigger": "time", "at": "08:00", "weekdays": [1], "result": "me", "instructions": "x"}`); w == nil || w.Plan.At.Minute != 480 || w.Plan.At.Weekdays[0] != 1 {
		t.Errorf("a time: %v", w)
	}
	if _, w = propose(`{"name": "Birthday", "person": "Bob", "trigger": "time", "at": "10:00", "date": "02-29", "instructions": "x"}`); w == nil || w.Plan.At.Month != 2 || w.Plan.At.Day != 29 {
		t.Errorf("a date: %v", w)
	}
	for block, want := range map[string]string{
		`{"name": "x", "trigger": "time", "at": "noon", "result": "me", "instructions": "x"}`:                   "is not a time",
		`{"name": "x", "trigger": "time", "at": "10:00", "date": "31-12", "result": "me", "instructions": "x"}`: "is not a date",
	} {
		if m, _ := propose(block); !strings.Contains(m.Body, want) {
			t.Errorf("%s: %q", block, m.Body)
		}
	}
}
