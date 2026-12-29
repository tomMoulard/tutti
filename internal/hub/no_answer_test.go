package hub_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// allDay is a workflow that a message starts at each hour, and that sends its
// message without a question.
func allDay(t *testing.T, e *Env, w *v1.Workflow, plan *v1.WorkflowPlan) *v1.Workflow {
	t.Helper()
	w.WindowStartMinute, w.WindowEndMinute, w.AutoSend, w.Plan = 0, 24*60, true, plan
	return Must(e.SaveWorkflow(t.Context(), &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
}

func idOf(t *testing.T, e *Env, body string) string {
	t.Helper()
	var id string
	if err := e.Pool.QueryRow(t.Context(), "SELECT id FROM message WHERE body = $1", body).Scan(&id); err != nil {
		t.Fatalf("the message %q: %v", body, err)
	}
	return id
}

func runs(t *testing.T, e *Env) []*v1.WorkflowRun {
	t.Helper()
	return Must(e.ListRuns(t.Context(), &v1.ListRunsRequest{}))(t).Runs
}

func TestNoAnswerInATeamSeesTheAnswerOfTheOwner(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, _, _ := relayTeam(t, e)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	w := workflow("", false, "say that you look at it")
	w.Target = &v1.Workflow_TeamId{TeamId: team.Id}
	w = allDay(t, e, w, &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_NO_ANSWER, NoAnswerAfter: durationpb.New(time.Hour)})

	e.Receive("sms", "+33600000003", "Bob", "#Trip when do we leave?")
	question := idOf(t, e, "when do we leave?")
	q := db.New(e.Pool)
	if newer, err := q.HasNewerMessage(ctx, question); err != nil || newer {
		t.Fatalf("a newer message before the answer: %v, %v", newer, err)
	}
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "at eight"}))(t)
	e.Eventually("the answer leaves", func() bool { return len(e.Sent()) == 8 })
	// The hour ends. The owner answered, so the workflow has nothing to do.
	if err := e.Hub.WorkTrigger(ctx, w.Id, question); err != nil {
		t.Fatal(err)
	}
	if r := runs(t, e); len(r) != 0 || len(e.Sent()) != 8 {
		t.Errorf("runs after an answer of the owner = %v, sent %v", r, e.Sent())
	}
	// A message of a different member is also an answer.
	e.Receive("sms", "+33600000003", "Bob", "#Trip and where?")
	second := idOf(t, e, "and where?")
	e.Receive("whatsapp", "+33600000002", "Alice", "private words")
	wa := e.Nets["whatsapp"]
	var group string
	for _, m := range Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages {
		if m.Network == "whatsapp" && m.Group {
			group = m.ConversationId
		}
	}
	if newer, err := q.HasNewerMessage(ctx, second); err != nil || newer {
		t.Errorf("a private message counts as an answer in the team: %v, %v", newer, err)
	}
	wa.Emit(Must(wa.Receive(connector.Contact{Address: "+33600000002", Name: "Alice"}, group, "at the station"))(t))
	e.Eventually("the message of Alice", func() bool {
		newer, err := q.HasNewerMessage(ctx, second)
		return err == nil && newer
	})
	// Nobody answers the last message, so the workflow runs for it.
	last, sent := idOf(t, e, "at the station"), 12
	e.Eventually("the message of Alice leaves", func() bool { return len(e.Sent()) == sent })
	if err := e.Hub.WorkTrigger(ctx, w.Id, last); err != nil {
		t.Fatal(err)
	}
	if r := runs(t, e); len(r) != 1 || r[0].Status != v1.RunStatus_RUN_STATUS_SENT {
		t.Errorf("runs without an answer = %v", r)
	}
	e.Eventually("the message of the workflow leaves", func() bool { return len(e.Sent()) == sent+3 })
}
