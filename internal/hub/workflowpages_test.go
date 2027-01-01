package hub_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// titles writes the log of a run in one line.
func titles(r *v1.WorkflowRun) string {
	var out []string
	for _, s := range r.Steps {
		out = append(out, strings.TrimSpace(s.Title+" "+s.Detail))
	}
	return strings.Join(out, " > ")
}

func answerTo(person string) *v1.Workflow {
	w := workflow(person, false, "See you there")
	w.WindowStartMinute, w.WindowEndMinute = 0, 24*60
	w.Plan = &v1.WorkflowPlan{Trigger: onMessage}
	return w
}

func TestARunThatWaitsTellsItsAddress(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: answerTo(bob)}))(t)
	other := e.Receive("sms", "+33600000004", "Bob D", "my new number")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: bob, MergePersonId: other}))(t)
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING)
	if run.To.GetAddress() != "+33600000003" || run.SourceFrom.GetAddress() != "+33600000003" || run.SourceAt == nil {
		t.Errorf("to %v, from %v at %v", run.To, run.SourceFrom, run.SourceAt)
	}
	n := len(run.Steps)
	if waits, sends := run.Steps[n-2], run.Steps[n-1]; waits.Title != "Waits for you" || sends.Title != "Send by SMS" || sends.Status != v1.StepStatus_STEP_STATUS_NOT_STARTED {
		t.Errorf("steps = %v", run.Steps)
	}
	if said := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages; len(said) != 1 ||
		!strings.HasPrefix(said[0].Body, "Bob wrote at ") || !said[0].HasTimes || said[0].WorkflowName != "Check in" {
		t.Errorf("the assistant said %v", said)
	}
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run.Id}))(t)
	run = onlyRun(t, e, v1.RunStatus_RUN_STATUS_SENT)
	if log := titles(run); !strings.HasSuffix(log, "Asked you You approved it > Send by SMS") {
		t.Errorf("log = %s", log)
	}
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: bob}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if said := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages; !strings.HasPrefix(said[0].Body, "A message came at ") {
		t.Errorf("a notice about a hidden chat = %v", said)
	}
}

func TestTheAssistantIsSilentAboutAHiddenChat(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: answerTo(bob)}))(t)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: passphrase}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: bob}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	unlocked := unlock(t, e)
	e.Eventually("the run", func() bool {
		list := Must(e.ListRuns(unlocked, &v1.ListRunsRequest{}))(t).Runs
		return len(list) == 1 && list[0].Status == v1.RunStatus_RUN_STATUS_WAITING
	})
	if said := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages; len(said) != 0 {
		t.Errorf("the assistant said %v", said)
	}
}

func TestPermissionsOfAStep(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("whatsapp", "+33600000002", "Alice", "The word is lemon")
	receive(t, e, carol("The word is orange"))
	bob := e.Receive("sms", "+33600000003", "Bob", "The word is plum")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	changeSettings(t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"slack": {Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}
	})
	Must(e.AddCalendar(ctx, &v1.AddCalendarRequest{Name: "Work", Url: e.URL + "/fake/calendar.ics"}))(t)
	var prompt atomic.Value
	script(t, e, func(_, p string) string { prompt.Store(p); return "Fine" })
	e.Receive("sms", "+33600000003", "Bob", "The word is cherry")

	for name, x := range map[string]struct {
		plan       *v1.WorkflowPlan
		reads, not []string
	}{
		"the start":           {&v1.WorkflowPlan{}, []string{"plum", "cherry"}, []string{"lemon", "orange", "Your calendar"}},
		"only the message":    {&v1.WorkflowPlan{OnlyNewMessage: true}, []string{"cherry"}, []string{"plum"}},
		"only what is before": {&v1.WorkflowPlan{HideNewMessage: true}, []string{"plum"}, []string{"cherry"}},
		"the calendar":        {&v1.WorkflowPlan{ReadCalendar: true}, []string{"Your calendar"}, []string{"lemon"}},
		"the other chats":     {&v1.WorkflowPlan{ReadOtherChats: true}, []string{"plum", "lemon"}, []string{"orange"}},
	} {
		w := answerTo(bob)
		x.plan.Trigger = onMessage
		w.Plan, w.AutoSend = x.plan, true
		run := Must(e.TestWorkflow(ctx, &v1.TestWorkflowRequest{Workflow: w, MessageId: idOf(t, e, "The word is cherry")}))(t).Run
		p := prompt.Load().(string)
		for _, word := range x.reads {
			if !strings.Contains(p, word) {
				t.Errorf("%s: no %q in %s", name, word, p)
			}
		}
		for _, word := range x.not {
			if strings.Contains(p, word) {
				t.Errorf("%s: %q is in %s", name, word, p)
			}
		}
		if run.Body != "Fine" {
			t.Errorf("%s: run = %v", name, run)
		}
	}
	each := agents()
	each.Plan.HideNewMessage = true
	Must(e.TestWorkflow(ctx, &v1.TestWorkflowRequest{Workflow: each, MessageId: idOf(t, e, "The word is cherry")}))(t)
	if p := prompt.Load().(string); !strings.Contains(p, "Name: Bob") || !strings.Contains(p, "plum") || strings.Contains(p, "cherry") {
		t.Errorf("the question about the sender: %s", p)
	}
	each.Plan.About = "a flat"
	_, err := e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: each})
	wantCode(t, err, connect.CodeInvalidArgument)
	// A text that knows the other chats never leaves alone.
	allDay(t, e, workflow(bob, true, "hi"), &v1.WorkflowPlan{Trigger: onMessage, ReadOtherChats: true})
	e.Receive("sms", "+33600000003", "Bob", "And now?")
	if run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING); !strings.Contains(titles(run), "Waits for you It can read your other chats.") {
		t.Errorf("log = %s", titles(run))
	}
	team, _, _ := relayTeam(t, e)
	w := answerTo("")
	w.Target, w.Plan = &v1.Workflow_TeamId{TeamId: team.Id}, &v1.WorkflowPlan{Trigger: onMessage, ReadOtherChats: true}
	_, err = e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w})
	wantCode(t, err, connect.CodeInvalidArgument)
	w.Plan = &v1.WorkflowPlan{OnFailure: 9}
	_, err = e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w})
	wantCode(t, err, connect.CodeInvalidArgument)
}

func TestAWorkflowWithAnOldMessage(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "one")
	e.Receive("sms", "+33600000003", "Bob", "two")
	e.Receive("sms", "+33600000003", "Bob", "three")
	receive(t, e, carol("four"))
	assistantReads(t, e)
	var prompt atomic.Value
	script(t, e, func(system, p string) string { prompt.Store(p); return says("nobody")(system, p) })
	test := func(w *v1.Workflow, body string) *v1.WorkflowRun {
		t.Helper()
		return Must(e.TestWorkflow(ctx, &v1.TestWorkflowRequest{Workflow: w, MessageId: idOf(t, e, body)}))(t).Run
	}
	w := answerTo(bob)
	list := Must(e.ListTestMessages(ctx, &v1.ListTestMessagesRequest{Workflow: w}))(t).Messages
	if bodies(list) != "three|two|one" {
		t.Errorf("messages = %s", bodies(list))
	}
	run := test(w, "two")
	if p := prompt.Load().(string); strings.Contains(p, "three") || !strings.Contains(p, "one") {
		t.Errorf("prompt = %s", p)
	}
	if run.Body != "See you there" || run.Source != "two" || run.To.GetAddress() != "+33600000003" || !strings.HasSuffix(titles(run), "Send by SMS") {
		t.Errorf("run = %v", run)
	}

	w.Plan.Steps = []*v1.WorkflowStep{{Kind: message, Text: "Which day?"}, {Kind: wait, Wait: durationpb.New(time.Hour)}}
	if log := titles(test(w, "two")); !strings.HasSuffix(log, "Send by SMS Which day? > Wait for an answer 1 hour at most. The test ends here") {
		t.Errorf("a wait: %s", log)
	}
	w.Plan.Steps = []*v1.WorkflowStep{{Kind: condition, Text: "Is there a flat?"}}
	if run := test(w, "two"); run.Status != v1.RunStatus_RUN_STATUS_SKIPPED {
		t.Errorf("a no: %v", run)
	}
	w.Plan.Steps = []*v1.WorkflowStep{{Kind: repeat, Text: "Is there a flat?", Times: 1, Steps: []*v1.WorkflowStep{{Kind: find, Text: "x"}}}}
	if run := test(w, "two"); run.Status != v1.RunStatus_RUN_STATUS_STOPPED {
		t.Errorf("a repeat: %v", run)
	}
	w.Plan.Steps = []*v1.WorkflowStep{{Kind: v1.StepKind_STEP_KIND_CALENDAR}}
	if run := test(w, "two"); run.Status != v1.RunStatus_RUN_STATUS_FAILED || !strings.Contains(titles(run), "Could not look at the calendar") {
		t.Errorf("no calendar: %v", run)
	}
	each := agents()
	each.Plan.Networks = []string{"slack"}
	if run := test(each, "four"); !strings.Contains(titles(run), "This message does not start the workflow") {
		t.Errorf("a different kind of person: %v", run)
	}
	atTime := answerTo(bob)
	atTime.Plan = &v1.WorkflowPlan{}
	if run := test(atTime, "two"); run.Body != "See you there" {
		t.Errorf("a workflow at a time: %v", run)
	}
	many := agents()
	many.Plan = &v1.WorkflowPlan{Trigger: atATime, At: &v1.SetTime{Minute: 1}, Result: toMe}
	_, err := e.ListTestMessages(ctx, &v1.ListTestMessagesRequest{Workflow: many})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.TestWorkflow(ctx, &v1.TestWorkflowRequest{Workflow: w, MessageId: idOf(t, e, "four")})
	wantCode(t, err, connect.CodeNotFound)
	if len(e.Sent()) != 0 || len(runs(t, e)) != 0 || len(Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows) != 0 {
		t.Error("a test sent or stored something")
	}
}

func TestAnOldMessageAfterAMerge(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	script(t, e, says("x"))
	w := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: answerTo(bob)}))(t).Workflow
	other := e.Receive("sms", "+33600000004", "Bob D", "my new number")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: other, MergePersonId: bob}))(t)
	w.Target = &v1.Workflow_PersonId{PersonId: other}
	list := Must(e.ListTestMessages(ctx, &v1.ListTestMessagesRequest{Workflow: w}))(t).Messages
	if bodies(list) != "my new number|Can we meet?" {
		t.Errorf("messages = %s", bodies(list))
	}
	run := Must(e.TestWorkflow(ctx, &v1.TestWorkflowRequest{Workflow: w, MessageId: idOf(t, e, "Can we meet?")}))(t).Run
	if run.Body != "See you there" || run.To.GetAddress() != "+33600000003" {
		t.Errorf("run = %v", run)
	}
}

func TestAStepTellsSinceWhenItWaits(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("x"))
	w := answerTo(bob)
	w.Plan.Steps = []*v1.WorkflowStep{{Kind: message, Text: "Which day?"}, {Kind: wait, Wait: durationpb.New(time.Hour)}}
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING).Id}))(t)
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED)
	answered := time.Now()
	e.Receive("sms", "+33600000003", "Bob", "Monday")
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING)
	if waits := run.Steps[len(run.Steps)-2]; waits.Title != "Waits for you" || waits.Since.AsTime().Before(answered) {
		t.Errorf("waits = %v, and the answer came at %v", waits, answered)
	}
}

func TestAWorkflowForEachPersonTriesAgain(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000003", "Bob", "hello")
	assistantReads(t, e)
	var asked atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) == 1 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"choices": [{"message": {"role": "assistant", "content": "Yes"}}]}`))
	}))
	t.Cleanup(model.Close)
	setLLM(t, e, model.URL, "")
	w := agents()
	w.AutoSend, w.Plan.OnFailure = false, v1.OnFailure_ON_FAILURE_TRY_AGAIN
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t)
	e.Receive("sms", "+33600000003", "Bob", "the flat is free")
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING)
}

func TestARunTriesAgain(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	var broken atomic.Bool
	var calls atomic.Int32
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1); broken.Load() {
			http.Error(w, "down", http.StatusBadGateway)
		}
	}))
	t.Cleanup(page.Close)
	script(t, e, says("x"))
	w := answerTo(bob)
	w.Plan.Steps = []*v1.WorkflowStep{{Kind: message, Text: "One moment"}, {Kind: v1.StepKind_STEP_KIND_WEB, Text: page.URL}}
	save := func(onFailure v1.OnFailure) {
		w.AutoSend, w.Plan.OnFailure = true, onFailure
		w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
		calls.Store(0)
	}
	broken.Store(true)
	save(v1.OnFailure_ON_FAILURE_UNSPECIFIED)
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_FAILED)
	if !run.CanRetry || calls.Load() != 1 || !strings.Contains(titles(run), "Could not load ") {
		t.Errorf("run = %v after %d calls", run, calls.Load())
	}
	Must(e.RetryRun(ctx, &v1.RetryRunRequest{RunId: run.Id}))(t)
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_FAILED)
	broken.Store(false)
	Must(e.RetryRun(ctx, &v1.RetryRunRequest{RunId: run.Id}))(t)
	run = onlyRun(t, e, v1.RunStatus_RUN_STATUS_SENT)
	e.Eventually("each message leaves one time", func() bool { return slices.Equal(e.Sent(), []string{"sms:One moment", "sms:See you there"}) })
	if strings.Contains(titles(run), "Could not") {
		t.Errorf("log = %s", titles(run))
	}
	_, err := e.RetryRun(ctx, &v1.RetryRunRequest{RunId: run.Id})
	wantCode(t, err, connect.CodeNotFound)

	broken.Store(true)
	save(v1.OnFailure_ON_FAILURE_TRY_AGAIN)
	run = Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t).Run
	if calls.Load() != 3 || !strings.HasSuffix(run.Error, ". Tried 3 times") {
		t.Errorf("%d calls, error %q", calls.Load(), run.Error)
	}
	save(v1.OnFailure_ON_FAILURE_STOP)
	Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t)
	if got := runs(t, e); calls.Load() != 1 || got[0].CanRetry || got[1].CanRetry {
		t.Errorf("a run after a stop, or of the old steps, can continue: %v", got)
	}
}

func TestStopRun(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("x"))
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: answerTo(bob)}))(t)
	e.Receive("sms", "+33600000003", "Bob", "Can we meet?")
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_WAITING)
	Must(e.StopRun(ctx, &v1.StopRunRequest{RunId: run.Id}))(t)
	run = onlyRun(t, e, v1.RunStatus_RUN_STATUS_STOPPED)
	if run.Error != "You stopped it" || !strings.Contains(titles(run), "Asked you You stopped it") {
		t.Errorf("run = %v", run)
	}
	_, err := e.StopRun(ctx, &v1.StopRunRequest{RunId: run.Id})
	wantCode(t, err, connect.CodeNotFound)
}

func TestTheAssistantDraftsAWorkflow(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "a secret word")
	receive(t, e, carol("x"))
	_, err := e.DraftWorkflow(ctx, &v1.DraftWorkflowRequest{})
	wantCode(t, err, connect.CodeInvalidArgument)
	talk := func(texts ...string) (out []*v1.AssistantMessage) {
		for i, x := range texts {
			out = append(out, &v1.AssistantMessage{FromMe: i%2 == 0, Body: x})
		}
		return out
	}
	var prompt, answer atomic.Value
	script(t, e, func(_, p string) string { prompt.Store(p); return answer.Load().(string) })
	answer.Store("Who?")
	draft := func(w *v1.Workflow, texts ...string) (*v1.DraftWorkflowResponse, error) {
		return e.DraftWorkflow(ctx, &v1.DraftWorkflowRequest{Workflow: w, Talk: talk(texts...)})
	}
	_, err = draft(nil, "Answer Bob")
	wantCode(t, err, connect.CodeFailedPrecondition) // The assistant is off.
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	changeSettings(t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"slack": {Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}
	})
	if r := Must(draft(nil, "Answer"))(t); r.Answer != "Who?" || r.Workflow != nil {
		t.Errorf("answer = %v", r)
	}
	if p := prompt.Load().(string); !strings.Contains(p, "Bob (networks: sms)") || strings.Contains(p, "Carol") || strings.Contains(p, "secret") {
		t.Errorf("prompt = %s", p)
	}
	answer.Store("Done.\n```workflow\n{\"person\": \"Bob\", \"name\": \"Hello\", \"instructions\": \"say hi\", \"trigger\": \"message\"}\n```")
	w := Must(draft(nil, "Answer", "Who?", "Bob"))(t).Workflow
	if w.GetPersonId() != bob || w.Enabled || w.AutoSend || w.Id != "" {
		t.Errorf("workflow = %v", w)
	}
	// The choices of the user stay after a change.
	w.AutoSend, w.Plan.ReadCalendar, w.Plan.OnFailure = true, true, v1.OnFailure_ON_FAILURE_STOP
	answer.Store("Done.\n```workflow\n{\"name\": \"Hello\", \"instructions\": \"say hello\", \"trigger\": \"message\"}\n```")
	w = Must(draft(w, "say hello"))(t).Workflow
	if w.GetPersonId() != bob || !w.AutoSend || !w.Plan.ReadCalendar || w.Plan.OnFailure != v1.OnFailure_ON_FAILURE_STOP || w.Instructions != "say hello" {
		t.Errorf("workflow = %v", w)
	}
	if p := prompt.Load().(string); !strings.Contains(p, "The workflow until now is for Bob:") || strings.Contains(p, bob) {
		t.Errorf("prompt = %s", p)
	}
	// The LLM cannot change the networks of the chat, and it sees where a "no" goes on.
	if other := e.Receive("whatsapp", "+33600000003", "Bob", "x"); other != bob {
		Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: bob, MergePersonId: other}))(t)
	}
	w.Plan.Networks, w.Plan.Steps = []string{"sms", "whatsapp"}, []*v1.WorkflowStep{{Kind: condition, Text: "Is there a date?", GoOn: true}}
	answer.Store("Done.\n```workflow\n{\"person\": \"Bob\", \"network\": \"sms\", \"name\": \"Hello\", \"instructions\": \"be polite\", \"trigger\": \"message\", \"steps\": [{\"kind\": \"condition\", \"text\": \"Is there a date?\", \"go_on\": true}]}\n```")
	w = Must(draft(w, "be more polite"))(t).Workflow
	if !slices.Equal(w.GetPlan().GetNetworks(), []string{"sms", "whatsapp"}) || len(w.Plan.Steps) != 1 || !w.Plan.Steps[0].GoOn {
		t.Errorf("workflow = %v", w)
	}
	carolFlow := answerTo(personOf(t, e, "Carol"))
	if Must(draft(carolFlow, "say hello"))(t); !strings.Contains(prompt.Load().(string), "a chat that you cannot see") {
		t.Errorf("prompt = %s", prompt.Load())
	}
	answer.Store("Done.\n```workflow\nnothing\n```")
	if r := Must(draft(nil, "Bob"))(t); !strings.Contains(r.Answer, "I could not make this workflow") || r.Workflow != nil {
		t.Errorf("a broken block = %v", r)
	}
	if n := len(Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows); n != 0 {
		t.Errorf("%d workflows are saved", n)
	}
	setLLM(t, e, "http://127.0.0.1:1", "")
	_, err = draft(nil, "Bob")
	wantCode(t, err, connect.CodeUnavailable)
}

func TestADraftCanUseADifferentModel(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000003", "Bob", "hi")
	script(t, e, func(_, _ string) string { return "From the model in use" })
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	inUse := func() string {
		for _, m := range Must(e.ListModels(ctx, &v1.ListModelsRequest{}))(t).Models {
			if m.InUse {
				return m.Id
			}
		}
		return ""
	}
	before := inUse()
	other := Must(e.SaveModel(ctx, &v1.SaveModelRequest{Model: &v1.Model{Name: "Other", BaseUrl: e.URL + "/fake/llm/v1", Model: "fake"}}))(t).Model
	Must(e.UseModel(ctx, &v1.UseModelRequest{ModelId: before}))(t)
	ask := func(model string) (*v1.DraftWorkflowResponse, error) {
		return e.DraftWorkflow(ctx, &v1.DraftWorkflowRequest{ModelId: model, Talk: []*v1.AssistantMessage{{FromMe: true, Body: "hello"}}})
	}
	if r := Must(ask(other.Id))(t); r.Answer == "From the model in use" {
		t.Errorf("the other model did not answer: %v", r)
	}
	if r := Must(ask(""))(t); r.Answer != "From the model in use" {
		t.Errorf("the model in use did not answer: %v", r)
	}
	if now := inUse(); now != before {
		t.Errorf("the model in use = %s, want %s", now, before)
	}
	_, err := ask("nothing")
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestTheWordsOfTheUserTurnTheProposalOn(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000003", "Bob", "hello")
	assistantReads(t, e)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	ask := func(body string) string {
		t.Helper()
		Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: body}))(t)
		list := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages
		return list[len(list)-1].Body
	}
	isOn := func() bool {
		return Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows[0].Enabled
	}
	ask("make a workflow for Bob")
	ask("do not turn it on now")
	ask("Turn it on.") // The last message is not the proposal.
	if isOn() {
		t.Error("the workflow is on")
	}
	ask("make a workflow for Bob")
	for _, body := range []string{"Do not, for now, turn it on.", "When I am back, turn it on."} {
		if ask(body); isOn() {
			t.Errorf("%q turned the workflow on", body)
		}
	}
	for _, w := range Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows {
		Must(e.DeleteWorkflow(ctx, &v1.DeleteWorkflowRequest{WorkflowId: w.Id}))(t)
	}
	ask("make a workflow for Bob")
	// A different workflow writes before the user answers.
	if _, err := e.Pool.Exec(ctx, "INSERT INTO assistant_message (id, owner_id, from_me, body, workflow_name) SELECT id || '0', owner_id, false, 'x', 'Other' FROM assistant_message ORDER BY id DESC LIMIT 1"); err != nil {
		t.Fatal(err)
	}
	if got := ask("Good. Turn it on."); got != "Fake workflow is on." || !isOn() {
		t.Errorf("answer = %q, on %v", got, isOn())
	}
}
