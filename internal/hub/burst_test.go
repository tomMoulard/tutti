package hub_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestWorkflowAnswersManyMessagesOneTime(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	w := workflow(bob, false, "say hello")
	w.Enabled = false // The queue does not start it, so only this test does.
	w = allDay(t, e, w, &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_MESSAGE})
	var ids []string
	for _, body := range []string{"Are you there?", "Hello?", "Tom?"} {
		e.Receive("sms", "+33600000003", "Bob", body)
		ids = append(ids, idOf(t, e, body))
	}
	w.Enabled = true
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	// The window opens, and the three jobs run.
	for _, id := range ids {
		if err := e.Hub.WorkTrigger(ctx, w.Id, id); err != nil {
			t.Fatal(err)
		}
	}
	if r := runs(t, e); len(r) != 1 || r[0].Source != "Tom?" || r[0].Status != v1.RunStatus_RUN_STATUS_SENT {
		t.Errorf("runs = %v", r)
	}
	e.Eventually("one answer leaves", func() bool { return len(e.Sent()) == 1 })

	// A workflow that looks at each message alone runs for each one.
	for _, plan := range []*v1.WorkflowPlan{
		{Trigger: v1.TriggerKind_TRIGGER_KIND_MESSAGE, OnlyNewMessage: true},
		{Trigger: v1.TriggerKind_TRIGGER_KIND_MESSAGE, About: "a date"},
	} {
		w.Plan = plan
		w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
		before := len(runs(t, e))
		if err := e.Hub.WorkTrigger(ctx, w.Id, ids[0]); err != nil {
			t.Fatal(err)
		}
		if r := runs(t, e); len(r) != before+1 || r[0].Source != "Are you there?" {
			t.Errorf("plan %v: runs = %v", plan, r)
		}
	}
}

func TestWorkflowDoesNotAnswerAMessageThatIsNotTheLast(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	started, release := make(chan struct{}, 1), make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 { // The model is slow for the first message.
			started <- struct{}{}
			<-release
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Yes, I am here."}}]}`))
	}))
	defer server.Close()
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	setLLM(t, e, server.URL, "")
	w := workflow(bob, false, "say hello")
	w.Enabled = false // The queue does not start it, so only this test does.
	w = allDay(t, e, w, &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_MESSAGE})
	e.Receive("sms", "+33600000003", "Bob", "Are you there?")
	first := idOf(t, e, "Are you there?")
	w.Enabled = true
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	done := make(chan error, 1)
	go func() { done <- e.Hub.WorkTrigger(ctx, w.Id, first) }()
	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("the workflow did not start")
	}
	// Bob writes again while the model writes. The queue starts no job here.
	// SaveWorkflow would stop the run.
	if _, err := e.Pool.Exec(ctx, "UPDATE workflow SET enabled = false WHERE id = $1", w.Id); err != nil {
		t.Fatal(err)
	}
	e.Receive("sms", "+33600000003", "Bob", "Hello?")
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	r := runs(t, e)
	if len(r) != 1 || r[0].Status != v1.RunStatus_RUN_STATUS_SKIPPED || r[0].Body != "" || len(e.Sent()) != 0 {
		t.Fatalf("runs = %v, sent %v", r, e.Sent())
	}
	if detail := r[0].Steps[len(r[0].Steps)-1].Detail; detail != "The chat got a newer message while the workflow wrote." {
		t.Errorf("detail = %q", detail)
	}
	// The run of the last message answers. A database problem before the send
	// gives a failed run, and no answer.
	w.Enabled = true
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	last := idOf(t, e, "Hello?")
	for at := 1; at < 100 && runs(t, e)[0].Status != v1.RunStatus_RUN_STATUS_SENT; at++ {
		_ = e.Hub.WorkTrigger(WithFault(ctx, at), w.Id, last)
	}
	failed, sent := 0, 0
	for _, run := range runs(t, e) {
		switch run.Status {
		case v1.RunStatus_RUN_STATUS_FAILED:
			failed++
		case v1.RunStatus_RUN_STATUS_SENT:
			sent++
		}
	}
	if r := runs(t, e); r[0].Source != "Hello?" || sent != 1 || failed < 2 {
		t.Errorf("%d failed runs, %d sent runs, runs = %v", failed, sent, r)
	}
	e.Eventually("one answer leaves", func() bool { return len(e.Sent()) == 1 })
	time.Sleep(300 * time.Millisecond) // Time for a wrong second answer.
	if got := e.Sent(); len(got) != 1 {
		t.Errorf("sent %v", got)
	}
}
