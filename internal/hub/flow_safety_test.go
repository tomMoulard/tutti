package hub_test

import (
	"context"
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

// Two messages in a row can both have a job, because a run is not there when
// they come. Only one of them asks the question.
func TestTwoMessagesStartOneRunThatWaits(t *testing.T) {
	t.Parallel()
	for name, together := range map[string]bool{"one after the other": false, "at the same moment": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, ctx := Start(t), t.Context()
			bob := e.Receive("sms", "+33600000003", "Bob", "hello")
			var both sync.WaitGroup
			both.Add(2)
			var checks atomic.Int64
			script(t, e, func(system, prompt string) string {
				if strings.Contains(prompt, "is this message about") {
					if together && checks.Add(1) <= 2 {
						both.Done()
						both.Wait()
					}
					return "Yes"
				}
				return says("Tuesday")(system, prompt)
			})
			plan := &v1.WorkflowPlan{Trigger: onMessage, About: "a flat", Steps: []*v1.WorkflowStep{{
				Kind: repeat, Text: "Is there a date?", Times: 3, Steps: []*v1.WorkflowStep{
					{Kind: message, Text: "Which day?"}, {Kind: wait, Wait: durationpb.New(24 * time.Hour)},
				},
			}}}
			w := workflow(bob, false, "See you there")
			w.Enabled = false // The jobs start when the test wants it.
			w = allDay(t, e, w, plan)
			var ids []string
			for _, body := range []string{"I have a flat for you", "The flat has a lift"} {
				e.Receive("sms", "+33600000003", "Bob", body)
				ids = append(ids, idOf(t, e, body))
			}
			w.Enabled = true
			Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
			errs := make([]error, 2)
			if together {
				var jobs sync.WaitGroup
				for i, id := range ids {
					jobs.Go(func() { errs[i] = e.Hub.WorkTrigger(ctx, w.Id, id) })
				}
				jobs.Wait()
				if (errs[0] == nil) == (errs[1] == nil) {
					t.Errorf("one job waits for the other: %v", errs)
				}
			}
			for _, id := range ids { // The queue starts the job that waited again.
				if err := e.Hub.WorkTrigger(ctx, w.Id, id); err != nil && !together {
					t.Error(err)
				}
			}
			onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED)
			e.Receive("sms", "+33600000003", "Bob", "Tuesday")
			onlyRun(t, e, v1.RunStatus_RUN_STATUS_SENT)
			// The run read both messages, so a late job does not start it again.
			if err := e.Hub.WorkTrigger(ctx, w.Id, ids[1]); err != nil {
				t.Error(err)
			}
			onlyRun(t, e, v1.RunStatus_RUN_STATUS_SENT)
			e.Eventually("the messages", func() bool { return slices.Equal(e.Sent(), []string{"sms:Which day?", "sms:See you there"}) })
		})
	}
}

// While a run writes, the user cannot start a second one, and a message waits.
func TestAChatHasOneRunOfAWorkflowAtATime(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	writes, goOn := make(chan bool, 1), make(chan bool)
	script(t, e, func(system, prompt string) string {
		if strings.Contains(prompt, "Instructions: ") {
			writes <- true
			<-goOn
		}
		return says("x")(system, prompt)
	})
	w := allDay(t, e, workflow(bob, false, "ok"), &v1.WorkflowPlan{Trigger: onMessage, OnlyNewMessage: true})
	e.Receive("sms", "+33600000003", "Bob", "one")
	<-writes
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_RUNNING)
	_, err := e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id})
	wantCode(t, err, connect.CodeFailedPrecondition)
	e.Receive("sms", "+33600000003", "Bob", "two")
	if err := e.Hub.WorkTrigger(ctx, w.Id, idOf(t, e, "two")); err == nil {
		t.Error("the second message does not wait")
	}
	if len(runs(t, e)) != 1 {
		t.Errorf("runs = %v", runs(t, e))
	}
	close(goOn)
	// Without a wait in the steps, each message gets its answer.
	e.Eventually("two answers", func() bool { return slices.Equal(e.Sent(), []string{"sms:ok", "sms:ok"}) })
}

// The user approves one message of the old steps, and no other one leaves.
func TestApprovalAfterAChangeOfTheWorkflow(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("x"))
	w := allDay(t, e, workflow(bob, false, "C"), &v1.WorkflowPlan{Trigger: onMessage, OnlyNewMessage: true, Steps: []*v1.WorkflowStep{
		{Kind: message, Text: "A"}, {Kind: wait, Wait: durationpb.New(time.Hour)}, {Kind: message, Text: "B"},
	}})
	w.AutoSend = false
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	id := onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING).Id
	w.AutoSend, w.Plan = true, &v1.WorkflowPlan{Trigger: onMessage, OnlyNewMessage: true, Result: toMe}
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: id}))(t)
	if r := onlyRun(t, e, v1.RunStatus_RUN_STATUS_SENT); r.Sent != 1 {
		t.Errorf("run = %v", r)
	}
	e.Receive("sms", "+33600000003", "Bob", "Tuesday")
	e.Eventually("the new workflow", func() bool { return len(runs(t, e)) == 2 && runs(t, e)[0].Status == v1.RunStatus_RUN_STATUS_TOLD })
	e.Eventually("one message", func() bool { return slices.Equal(e.Sent(), []string{"sms:A"}) })
}

func TestStopInTheFirstTurn(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		during string
		event  func(e *Env, w *v1.Workflow) error
		runs   int
	}{
		"the message is not checked yet": {"is this message about", func(e *Env, _ *v1.Workflow) error {
			_, err := e.StopWorkflows(context.Background(), &v1.StopWorkflowsRequest{})
			return err
		}, 0},
		"the first message is not ready yet": {"Instructions: A", func(e *Env, _ *v1.Workflow) error {
			_, err := e.StopWorkflows(context.Background(), &v1.StopWorkflowsRequest{})
			return err
		}, 1},
		"the user changes the workflow": {"Instructions: A", func(e *Env, w *v1.Workflow) error {
			_, err := e.SaveWorkflow(context.Background(), &v1.SaveWorkflowRequest{Workflow: w})
			return err
		}, 1},
		"the user deletes the workflow": {"is this message about", func(e *Env, w *v1.Workflow) error {
			_, err := e.DeleteWorkflow(context.Background(), &v1.DeleteWorkflowRequest{WorkflowId: w.Id})
			return err
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := Start(t)
			bob := e.Receive("sms", "+33600000003", "Bob", "hello")
			w := workflow(bob, false, "C")
			script(t, e, func(system, prompt string) string {
				if strings.Contains(prompt, x.during) {
					if err := x.event(e, w); err != nil {
						t.Error(err)
					}
				}
				return says("x")(system, prompt)
			})
			w.Enabled = false
			w = allDay(t, e, w, &v1.WorkflowPlan{Trigger: onMessage, About: "x", Steps: []*v1.WorkflowStep{{Kind: message, Text: "A"}, {Kind: message, Text: "B"}}})
			e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
			w.Enabled = true
			w = Must(e.SaveWorkflow(t.Context(), &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
			if err := e.Hub.WorkTrigger(t.Context(), w.Id, idOf(t, e, "Can we meet?")); err != nil {
				t.Error(err)
			}
			if r := runs(t, e); len(r) != x.runs || (x.runs == 1 && (r[0].Status != v1.RunStatus_RUN_STATUS_STOPPED || r[0].Sent != 0)) {
				t.Errorf("runs = %v", r)
			}
			if len(e.Sent()) != 0 {
				t.Errorf("sent %v", e.Sent())
			}
		})
	}
}

// The text answers the last message, and not the one that started the run.
func TestAnAnswerAboutMoneyWaitsForTheUser(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	assistantReads(t, e)
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: bob, Network: "sms", Body: "hi"}))(t)
	script(t, e, says("flat"))
	w := agents()
	w.Instructions = "Yes, I confirm"
	w.Plan.Steps = []*v1.WorkflowStep{{Kind: message, Text: "Which day?"}, {Kind: wait, Wait: durationpb.New(24 * time.Hour)}}
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
	for _, deleted := range []bool{false, true} {
		if _, err := e.Pool.Exec(ctx, "DELETE FROM workflow_run"); err != nil {
			t.Fatal(err)
		}
		e.Receive("sms", "+33600000003", "Bob", "the flat is free")
		onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED)
		if deleted {
			if _, err := e.Pool.Exec(ctx, "DELETE FROM message WHERE id = (SELECT message_id FROM workflow_run)"); err != nil {
				t.Fatal(err)
			}
		}
		e.Receive("sms", "+33600000003", "Bob", "Friday. Please confirm the deposit of 900 euros")
		r := onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING)
		if got := r.Steps[len(r.Steps)-2].Detail; got != "It is about a code, a password, or money." {
			t.Errorf("deleted %v: %q", deleted, got)
		}
	}
	if slices.Contains(e.Sent(), "sms:Yes, I confirm") {
		t.Errorf("sent %v", e.Sent())
	}
}

// At night, the job of an answer waits for the morning. A message of the user has
// no job, so it does not take the place of the answer.
func TestTheUserWritesAfterTheAnswer(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("x"))
	allDay(t, e, workflow(bob, false, "See you there"), &v1.WorkflowPlan{Trigger: onMessage, OnlyNewMessage: true, Steps: []*v1.WorkflowStep{
		{Kind: message, Text: "Which day?"}, {Kind: wait, Wait: durationpb.New(7 * 24 * time.Hour)},
	}})
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	id := onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED).Id
	at := resumeAt(t, e, id)
	hold := func(status string) {
		t.Helper()
		if _, err := e.Pool.Exec(ctx, "UPDATE workflow_run SET status = $2 WHERE id = $1", id, status); err != nil {
			t.Fatal(err)
		}
	}
	hold("running") // The queue does not start it, so only this test does.
	e.Receive("sms", "+33600000003", "Bob", "Tuesday")
	e.Receive("sms", "+33600000003", "Bob", "At six")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: bob, Network: "sms", Body: "thanks"}))(t)
	hold("paused")
	if err := e.Hub.WorkResumeEarly(ctx, id, at, idOf(t, e, "Tuesday")); err != nil {
		t.Error(err)
	}
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED) // The next answer has its own job.
	if err := e.Hub.WorkResumeEarly(ctx, id, at, idOf(t, e, "At six")); err != nil {
		t.Error(err)
	}
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_SENT)
}

func TestTheTimeOfAFirstTurnEnds(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	short, cancel := context.WithCancel(ctx)
	defer cancel()
	script(t, e, func(system, prompt string) string {
		if strings.Contains(prompt, "Instructions: ") {
			cancel()
			<-short.Done()
		}
		return says("x")(system, prompt)
	})
	w := workflow(bob, false, "ok")
	w.Enabled = false
	w = allDay(t, e, w, &v1.WorkflowPlan{Trigger: onMessage})
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	w.Enabled = true
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
	if err := e.Hub.WorkTrigger(short, w.Id, idOf(t, e, "Can we meet?")); err != nil {
		t.Error(err)
	}
	if r := onlyRun(t, e, v1.RunStatus_RUN_STATUS_FAILED); r.Error == "" || len(e.Sent()) != 0 {
		t.Errorf("run = %v, sent %v", r, e.Sent())
	}
}

func TestAProblemOfTheModelGivesNoRunForEachPerson(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	assistantReads(t, e)
	e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("x"))
	w := agents()
	w.Enabled = false
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	e.Receive("sms", "+33600000003", "Bob", "beer?")
	w.Enabled = true
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
	try := func() {
		t.Helper()
		if err := e.Hub.WorkTrigger(ctx, w.Id, idOf(t, e, "beer?")); err != nil {
			t.Error(err)
		}
		if r := runs(t, e); len(r) != 0 {
			t.Errorf("runs = %v", r)
		}
	}
	setLLM(t, e, "http://127.0.0.1:1", "") // It is not started.
	try()
	if _, err := e.Pool.Exec(ctx, "DELETE FROM llm_model"); err != nil {
		t.Fatal(err)
	}
	try()
}

// The messages of a summary that failed are in the next one.
func TestSummaryAfterAFailedOne(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	assistantReads(t, e)
	e.Receive("sms", "+33600000003", "Bob", "I am late")
	if _, err := e.Pool.Exec(ctx, "UPDATE message SET sent_at = sent_at - interval '3 days'"); err != nil {
		t.Fatal(err)
	}
	w := workflow("", true, "Bob is late")
	w.Target, w.Network, w.Plan = nil, "", &v1.WorkflowPlan{Trigger: atATime, Result: toMe, At: &v1.SetTime{}}
	setLLM(t, e, "http://127.0.0.1:1", "")
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	if r := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t).Run; r.Status != v1.RunStatus_RUN_STATUS_FAILED {
		t.Errorf("run = %v", r)
	}
	var read atomic.Value
	script(t, e, func(system, prompt string) string {
		read.Store(prompt)
		return says("x")(system, prompt)
	})
	Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t)
	if prompt := read.Load().(string); !strings.Contains(prompt, "I am late") {
		t.Errorf("the model read %q", prompt)
	}
}
