package hub_test

import (
	"testing"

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
