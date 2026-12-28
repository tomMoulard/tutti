package hub_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestTriggerOfAWorkflow(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	var answer atomic.Value
	answer.Store("no")
	model(t, e, &answer)
	sam := e.Receive("sms", "+33600000001", "Sam", "hello")
	w := workflow(sam, false, "say hi")
	w.WindowStartMinute, w.WindowEndMinute, w.TimeZone = 0, 24*60, "UTC"
	// The queue starts this workflow after an hour, so only this test does it.
	w.Plan = &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_NO_ANSWER, NoAnswerAfter: durationpb.New(time.Hour), About: "lunch", OnlyNewMessage: true}
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	message, _ := receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", Body: "A table for two?"})
	runs := func() (out []*v1.WorkflowRun) {
		for _, x := range Must(e.ListRuns(ctx, &v1.ListRunsRequest{}))(t).Runs {
			if x.WorkflowId == w.Id {
				out = append(out, x)
			}
		}
		return out
	}
	start := func() error { return e.Hub.WorkTrigger(ctx, w.Id, message) }
	if err := start(); err != nil {
		t.Fatal(err)
	}
	if r := runs(); len(r) != 1 || r[0].Status != v1.RunStatus_RUN_STATUS_SKIPPED || r[0].Steps[1].Detail != "No" {
		t.Errorf("a different subject: %v", r)
	}
	answer.Store("Yes")
	if err := start(); err != nil {
		t.Fatal(err)
	}
	if r := runs(); len(r) != 2 || r[0].Status != v1.RunStatus_RUN_STATUS_WAITING {
		t.Errorf("the correct subject: %v", r)
	}
	answer.Store("")
	if err := start(); err != nil {
		t.Fatal(err)
	}
	if r := runs(); len(r) != 3 || r[0].Status != v1.RunStatus_RUN_STATUS_FAILED {
		t.Errorf("a broken model: %v", r)
	}

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Hub.WorkTrigger(ctx, w.Id, "nothing"); err == nil {
		t.Error("a trigger without its message works")
	}
	// Outside its hours, the workflow waits.
	at := time.Now().Add(-time.Second).Truncate(time.Millisecond)
	from := (time.Now().UTC().Hour()*60 + 180) % 1380
	exec("UPDATE workflow SET window_start_minute = $2, window_end_minute = $3 WHERE id = $1", w.Id, from, from+30)
	if err := start(); err == nil {
		t.Error("a workflow starts outside its hours")
	}
	if err := e.Hub.WorkWorkflow(ctx, w.Id, time.Now().Add(time.Hour)); err == nil {
		t.Error("a workflow starts too early")
	}
	exec("UPDATE workflow SET window_start_minute = 0, window_end_minute = 1440, time_zone = 'Moon/Base', next_run_at = $2 WHERE id = $1", w.Id, at)
	for name, err := range map[string]error{
		"trigger": start(), "time": e.Hub.WorkWorkflow(ctx, w.Id, at), "RunWorkflow": run1(e.RunWorkflow, &v1.RunWorkflowRequest{WorkflowId: w.Id})(ctx),
	} {
		if err == nil {
			t.Errorf("%s: a time zone of the moon works", name)
		}
	}
	exec(`UPDATE workflow SET time_zone = 'UTC', plan = '{"trigger": []}' WHERE id = $1`, w.Id)
	for name, err := range map[string]error{
		"trigger": start(), "ListWorkflows": run1(e.ListWorkflows, &v1.ListWorkflowsRequest{})(ctx), "RunWorkflow": run1(e.RunWorkflow, &v1.RunWorkflowRequest{WorkflowId: w.Id})(ctx),
	} {
		if err == nil {
			t.Errorf("%s: a broken plan works", name)
		}
	}
	exec("UPDATE workflow SET plan = '{}', enabled = false WHERE id = $1", w.Id)
	if err := start(); err != nil || len(runs()) != 3 {
		t.Errorf("a stopped workflow: %v, %d runs", err, len(runs()))
	}
	// A run of an older version has no log and no person.
	exec("UPDATE workflow_run SET person_id = NULL, steps = '[]' WHERE status = 'waiting'")
	id := ""
	for _, r := range runs() {
		if r.Status == v1.RunStatus_RUN_STATUS_WAITING {
			id = r.Id
		}
	}
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: id, Body: "See you"}))(t)
	e.Eventually("the message leaves", func() bool { return len(e.Sent()) == 1 })
}

func TestLongPageInTheLog(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(strings.Repeat("é", 900))) }))
	t.Cleanup(s.Close)
	w := workflow(e.Receive("sms", "+33600000001", "Sam", "hello"), false, "say hi")
	w.Plan = &v1.WorkflowPlan{Steps: []*v1.WorkflowStep{{Kind: v1.StepKind_STEP_KIND_WEB, Text: s.URL}}}
	id := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow.Id
	if r := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: id}))(t).Run; len([]rune(r.Steps[0].Detail)) != 503 {
		t.Errorf("step = %v", r.Steps[0])
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE workflow SET network = 'pigeon'"); err != nil {
		t.Fatal(err)
	}
	if r := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: id}))(t).Run; r.Status != v1.RunStatus_RUN_STATUS_FAILED {
		t.Errorf("run = %v", r)
	}
}

func TestProblemsWithFiles(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	if _, status := upload(t, e, "a.txt", ""); status != http.StatusBadRequest {
		t.Errorf("an empty file = %d", status)
	}
	if _, status, _ := download(t, e, "nothing", ""); status != http.StatusNotFound {
		t.Errorf("an unknown file = %d", status)
	}
	m, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", FromName: "Alice", Body: "see", Files: []*v1.FakeFile{{Name: "a.txt", MediaType: "text/plain", Data: []byte("a")}}})
	person := personOf(t, e, "Alice")
	file := last(t, e, person).Attachments[0].Id
	if _, err := e.Pool.Exec(ctx, "UPDATE attachment SET remote = 'gone' WHERE message_id = $1", m); err != nil {
		t.Fatal(err)
	}
	if _, status, _ := download(t, e, file, ""); status != http.StatusBadGateway {
		t.Errorf("a file that is not on the network = %d", status)
	}
	// A forward needs the file, so nothing leaves.
	_, err := e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: m, Targets: []*v1.ForwardTarget{{PersonId: person, Network: "sms"}}})
	if err == nil || len(e.Sent()) != 0 {
		t.Errorf("a forward without its file: %v, %v", err, e.Sent())
	}
	// Two messages cannot have the same file.
	id, _ := upload(t, e, "b.txt", "b")
	send := &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "x", AttachmentIds: []string{id}}
	Must(e.SendMessage(ctx, send))(t)
	_, err = e.SendMessage(ctx, send)
	wantCode(t, err, connect.CodeInvalidArgument)
}

func TestProblemsWithCalls(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("whatsapp", "+33600000001", "Sam", "hello")
	call := Must(e.StartCall(ctx, &v1.StartCallRequest{PersonId: person, Network: "whatsapp"}))(t).Call.Id
	_, err := e.AnswerCall(ctx, &v1.AnswerCallRequest{CallId: call})
	wantCode(t, err, connect.CodeFailedPrecondition)
	Must(e.EndCall(ctx, &v1.EndCallRequest{CallId: call}))(t)

	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "offline"}))(t)
	if c := Must(e.StartCall(ctx, &v1.StartCallRequest{PersonId: person, Network: "whatsapp"}))(t).Call; c.State != v1.CallState_CALL_STATE_FAILED || c.Error == "" {
		t.Errorf("a call without a network = %v", c)
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp"}))(t)

	// The person called, but the network forgot the call.
	peer := connector.Contact{Address: "+33600000001", Name: "Sam"}
	if err := e.Hub.Ingest(ctx, "whatsapp", connector.CallReceived{CallID: "lost", From: peer, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	active := Must(e.ListActiveCalls(ctx, &v1.ListActiveCallsRequest{}))(t).Calls
	if len(active) != 1 {
		t.Fatalf("calls = %v", active)
	}
	_, err = e.AnswerCall(ctx, &v1.AnswerCallRequest{CallId: active[0].Id})
	wantCode(t, err, connect.CodeUnavailable)

	// The phone rings for a hidden chat, but nobody sees who it is.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "correct horse"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if c := Must(e.GetCall(ctx, &v1.GetCallRequest{CallId: active[0].Id}))(t).Call; c.PersonId != "" || c.PersonName != "Hidden contact" {
		t.Errorf("call = %v", c)
	}
	Must(e.EndCall(ctx, &v1.EndCallRequest{CallId: active[0].Id}))(t)
}

// Events about things that Tutti does not know change nothing.
func TestUnknownEvents(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("whatsapp", "+33600000001", "Sam", "hello")
	conv := "direct:+33600000001"
	for _, event := range []connector.Event{
		connector.Connected{},
		connector.ReactionChanged{ConversationID: conv, ExternalID: "nothing", Emoji: "👍"},
		connector.ReactionChanged{ConversationID: "nothing", ExternalID: "nothing", Emoji: "👍"},
		connector.MessageEdited{ConversationID: conv, ExternalID: "nothing", Body: "x"},
		connector.MessageEdited{ConversationID: "nothing", ExternalID: "nothing", Body: "x"},
		connector.MessageDeleted{ConversationID: conv, ExternalID: "nothing"},
		connector.MessagesRead{ConversationID: conv, ExternalID: "nothing"},
	} {
		if err := e.Hub.Ingest(ctx, "whatsapp", event); err != nil {
			t.Errorf("%T = %v", event, err)
		}
	}
	if err := e.Hub.Ingest(ctx, "whatsapp", nil); err == nil {
		t.Error("an event of no kind works")
	}
	if got := bodies(chat(t, e, person).Messages); got != "hello" {
		t.Errorf("messages = %s", got)
	}

	// A send is in progress, so its echo and its receipt wait.
	m := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "x", SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	if _, err := e.Pool.Exec(ctx, "UPDATE delivery SET status = 'sending' WHERE message_id = $1", m); err != nil {
		t.Fatal(err)
	}
	peer := &connector.Contact{Address: "+33600000001", Name: "Sam"}
	for _, event := range []connector.Event{
		connector.MessagesRead{ConversationID: conv, ExternalID: "new"},
		connector.MessageReceived{Conversation: connector.Conversation{ID: conv, Peer: peer}, ExternalID: "new", Body: "x", At: time.Now()},
	} {
		if err := e.Hub.Ingest(ctx, "whatsapp", event); err == nil {
			t.Errorf("%T does not wait for the send", event)
		}
	}
}
