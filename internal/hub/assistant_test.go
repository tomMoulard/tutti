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
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestTimeZoneKeepsTheOtherOptions(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	Must(e.SetTimeZone(ctx, &v1.SetTimeZoneRequest{TimeZone: "Europe/Paris"}))(t)
	s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	if s.TimeZone != "Europe/Paris" || s.Assistant.GetLevel() != v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT {
		t.Errorf("settings = %v", s)
	}
	_, err := e.SetTimeZone(ctx, &v1.SetTimeZoneRequest{TimeZone: "Mars/One"})
	wantCode(t, err, connect.CodeInvalidArgument)
}

func setAssistant(t *testing.T, e *Env, a *v1.AssistantSettings) {
	t.Helper()
	s := Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
	s.Assistant = a
	Must(e.UpdateSettings(t.Context(), &v1.UpdateSettingsRequest{Settings: s}))(t)
}

func waiting(t *testing.T, e *Env) []*v1.WorkflowRun {
	t.Helper()
	return Must(e.ListWorkflows(t.Context(), &v1.ListWorkflowsRequest{}))(t).Waiting
}

func TestDraftReply(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	r := &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: sam}, Network: "sms"}
	_, err := e.DraftReply(ctx, r)
	wantCode(t, err, connect.CodeFailedPrecondition) // The assistant is off.
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	if d := Must(e.DraftReply(ctx, r))(t); d.Body != "Fake draft from 1 messages." {
		t.Errorf("draft = %q", d.Body)
	}
	r.Draft, r.Change = "Yes", "shorter"
	if d := Must(e.DraftReply(ctx, r))(t); d.Body != "Fake draft, shorter." {
		t.Errorf("draft = %q", d.Body)
	}
	if len(e.Sent()) != 0 {
		t.Errorf("a draft left: %v", e.Sent())
	}
}

// A group has the rule of its network, and the options of its chat.
func TestDraftReplyInATeamFollowsTheRules(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	groupOf(t, e, "First", "U0CAROL")
	id := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Second", Members: []*v1.FakeContact{{Address: "U0CAROL"}}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", GroupId: id, Body: "in Second"})
	first := chatOf(t, e, "First").GetTeamId()
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	const off, draft = v1.AssistantLevel_ASSISTANT_LEVEL_OFF, v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT
	for _, tt := range []struct {
		settings, network, chat v1.AssistantLevel
		want                    bool
	}{
		{settings: draft, want: true},
		{settings: draft, network: off},
		{network: draft, want: true},
		{settings: off, network: draft},
		{settings: draft, chat: off},
		{settings: draft, network: off, chat: draft, want: true},
	} {
		changeSettings(t, e, func(s *v1.Settings) {
			s.Assistant = &v1.AssistantSettings{Level: tt.settings}
			s.NetworkRules = map[string]*v1.NetworkRules{"slack": {Assistant: tt.network}}
		})
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: first}, Options: &v1.ChatOptions{Assistant: tt.chat}}))(t)
		chat := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: first}))(t)
		if len(chat.Teams) != 2 {
			t.Fatalf("teams = %v", chat.Teams)
		}
		for _, team := range chat.Teams {
			if slices.Contains(chat.AssistantTeamIds, team.Id) != tt.want {
				t.Errorf("%+v: the assistant writes in %v", tt, chat.AssistantTeamIds)
			}
			_, err := e.DraftReply(ctx, &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_TeamId{TeamId: team.Id}})
			if (err == nil) != tt.want {
				t.Errorf("%+v, %s: %v", tt, team.Name, err)
			}
		}
	}
}

func TestDraftReplyAnswersOneMessage(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	question, _ := receive(t, e, alice("Where is the key?"))
	receive(t, e, alice("Did you eat?"))
	permitDrafts(t, e)
	prompt, _ := digestServer(t, e, "On the table.")
	r := &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: personOf(t, e, "Alice")}, Network: "whatsapp", MessageId: question}
	Must(e.DraftReply(ctx, r))(t)
	_, answer, _ := strings.Cut(prompt(), "Answer this message: ")
	answer, _, _ = strings.Cut(answer, "Messages until now")
	if !strings.Contains(answer, "Where is the key?") || strings.Contains(answer, "eat") {
		t.Errorf("the draft answers %q", answer)
	}
	r.MessageId, _ = receive(t, e, carol("On a different network"))
	_, err := e.DraftReply(ctx, r)
	wantCode(t, err, connect.CodeNotFound)
	r.Target, r.MessageId = &v1.DraftReplyRequest_TeamId{TeamId: "nothing"}, ""
	_, err = e.DraftReply(ctx, r)
	wantCode(t, err, connect.CodeNotFound)
}

// A team on many networks gives the assistant no message of a network where it is off.
func TestDraftReplyInARelaySkipsANetwork(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	team, _, _ := relayTeam(t, e)
	fruit := map[string]*v1.ReceiveRequest{"whatsapp": alice("a lemon"), "slack": carol("an orange")}
	for _, m := range Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages {
		if r := fruit[m.Network]; r != nil && m.Group {
			r.GroupId = m.ConversationId
			receive(t, e, r)
		}
	}
	changeSettings(t, e, func(s *v1.Settings) {
		s.Assistant = &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT}
		s.NetworkRules = map[string]*v1.NetworkRules{"slack": {Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}
	})
	prompt, _ := digestServer(t, e, "Yes.")
	Must(e.DraftReply(ctx, &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_TeamId{TeamId: team.Id}}))(t)
	if p := prompt(); !strings.Contains(p, "lemon") || strings.Contains(p, "orange") {
		t.Errorf("prompt = %s", p)
	}
}

func TestAssistantAnswers(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("first"))
	person := personOf(t, e, "Alice")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "hi"}))(t)
	e.Eventually("hi", func() bool { return len(e.Sent()) == 1 })
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ASK, MaxMessagesADay: 1})

	receive(t, e, alice("Lunch?"))
	e.Eventually("an answer waits", func() bool { return len(waiting(t, e)) == 1 })
	run := waiting(t, e)[0]
	if run.TargetName != "Alice" || run.Network != "whatsapp" || run.Source != "Lunch?" || len(e.Sent()) != 1 {
		t.Errorf("run = %v, sent %v", run, e.Sent())
	}
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run.Id, Body: "Sure"}))(t)
	e.Eventually("approved", func() bool { return slices.Contains(e.Sent(), "whatsapp:Sure") })

	// Alone: it answers, but not about a code, and not after its limit.
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ALONE, MaxMessagesADay: 2})
	receive(t, e, alice("What is the password of the door?"))
	e.Eventually("the password question waits", func() bool { return len(waiting(t, e)) == 1 })
	if len(e.Sent()) != 2 {
		t.Errorf("sent %v", e.Sent())
	}
	Must(e.DismissRun(ctx, &v1.DismissRunRequest{RunId: waiting(t, e)[0].Id}))(t)
	receive(t, e, alice("See you at six"))
	e.Eventually("alone", func() bool { return len(e.Sent()) == 3 })
	e.Eventually("the message is marked", func() bool { return last(t, e, person).Automated && last(t, e, person).WorkflowName == "" })
	receive(t, e, alice("And tomorrow?"))
	e.Eventually("over the limit", func() bool { return len(waiting(t, e)) == 1 })
	if len(e.Sent()) != 3 {
		t.Errorf("sent %v", e.Sent())
	}

	// A new person never gets an answer alone.
	receive(t, e, carol("Hello, I sell windows"))
	e.Eventually("new person", func() bool { return len(waiting(t, e)) == 2 })

	// Off stops everything.
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_OFF})
	receive(t, e, alice("Still there?"))
	time.Sleep(500 * time.Millisecond)
	if n := len(waiting(t, e)); n > 2 || len(e.Sent()) != 3 {
		t.Errorf("%d answers wait, sent %v", n, e.Sent())
	}
}

func TestAskAssistant(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	var prompts atomic.Value
	prompts.Store("")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(data)
		prompts.Store(string(data))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Alice wrote."}}]}`))
	}))
	defer server.Close()
	receive(t, e, alice("The code word is lemon"))
	receive(t, e, carol("The word at work is orange"))
	setLLM(t, e, server.URL, "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	s.NetworkRules = map[string]*v1.NetworkRules{"slack": {Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}
	Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s}))(t)
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "Who wrote?"}))(t)
	list := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages
	if len(list) != 2 || !list[0].FromMe || list[1].Body != "Alice wrote." {
		t.Fatalf("messages = %v", list)
	}
	if p := prompts.Load().(string); !strings.Contains(p, "lemon") || strings.Contains(p, "orange") {
		t.Errorf("prompt = %s", p)
	}
	Must(e.ClearAssistantMessages(ctx, &v1.ClearAssistantMessagesRequest{}))(t)

	// A workflow that it writes is off.
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "make a workflow for Alice"}))(t)
	list = Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages
	flows := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows
	if len(list) != 2 || list[1].WorkflowId == "" || len(flows) != 1 || flows[0].Enabled || flows[0].AutoSend || strings.Contains(list[1].Body, "```") {
		t.Errorf("messages = %v, workflows = %v", list, flows)
	}
}

func TestWorkflowStartedByAMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	w := workflow(bob, false, "say the date")
	w.WindowStartMinute, w.WindowEndMinute = 0, 24*60 // The test also runs in the evening.
	w.Plan = &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_MESSAGE, About: "a date", Steps: []*v1.WorkflowStep{
		{Kind: v1.StepKind_STEP_KIND_FIND, Text: "The date"},
		{Kind: v1.StepKind_STEP_KIND_CONDITION, Text: "Is it impossible?", Otherwise: "say that you are busy"},
	}}
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	if w.NextRunAt != nil {
		t.Errorf("next run = %v", w.NextRunAt)
	}
	e.Receive("sms", "+33600000003", "Bob", "Which date is good?")
	var run *v1.WorkflowRun
	e.Eventually("run", func() bool {
		runs := Must(e.ListRuns(ctx, &v1.ListRunsRequest{}))(t).Runs
		if len(runs) == 1 && runs[0].Status == v1.RunStatus_RUN_STATUS_WAITING {
			run = runs[0]
		}
		return run != nil
	})
	if run.WorkflowName != "Check in" || run.Source != "Which date is good?" || run.TargetName != "Bob" || len(run.Steps) < 3 || !strings.Contains(run.Steps[2].Detail, "found it") {
		t.Errorf("run = %v", run)
	}
	// The card of the Workflows page shows the message that the run answers.
	if recent := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows[0].RecentRuns; len(recent) != 1 || recent[0].Source != run.Source {
		t.Errorf("recent runs = %v", recent)
	}
	Must(e.StopWorkflows(ctx, &v1.StopWorkflowsRequest{}))(t)
	if w := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows[0]; w.Enabled {
		t.Error("the workflow is still on")
	}
	_, err := e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run.Id})
	if err == nil && len(e.Sent()) == 0 {
		e.Eventually("sent", func() bool { return len(e.Sent()) == 1 })
	}

	// A condition with no second text stops the run.
	w.Plan.Steps = w.Plan.Steps[1:]
	w.Plan.Steps[0].Otherwise = ""
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	if run := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t).Run; run.Status != v1.RunStatus_RUN_STATUS_SKIPPED {
		t.Errorf("run = %v", run)
	}
	w.Plan = &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_NO_ANSWER, NoAnswerAfter: durationpb.New(time.Second)}
	_, err = e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w})
	wantCode(t, err, connect.CodeInvalidArgument)
}

func TestPasskeyNeedsAnUnlock(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	_, err := e.StartPasskey(ctx, &v1.StartPasskeyRequest{})
	wantCode(t, err, connect.CodePermissionDenied)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	_, err = e.StartPasskey(ctx, &v1.StartPasskeyRequest{})
	wantCode(t, err, connect.CodePermissionDenied)
	_, err = e.StartPasskeyUnlock(ctx, &v1.StartPasskeyUnlockRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.FinishPasskeyUnlock(ctx, &v1.FinishPasskeyUnlockRequest{SessionId: "x", AnswerJson: "{}"})
	if err == nil {
		t.Error("an unknown session was accepted")
	}
}

func TestAssistantDoesNotAnswerAHiddenChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("first"))
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Alice")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ASK})

	receive(t, e, alice("a secret question?"))
	receive(t, e, carol("Lunch?"))
	e.Eventually("the answer for Carol waits", func() bool { return len(waiting(t, e)) == 1 })
	time.Sleep(300 * time.Millisecond)
	if runs := waiting(t, e); len(runs) != 1 || runs[0].TargetName != "Carol" {
		t.Errorf("runs = %v", runs)
	}
	var jobs int
	if err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind = 'assistant_answer'").Scan(&jobs); err != nil || jobs != 1 {
		t.Errorf("%d answer jobs, %v", jobs, err)
	}
}

func TestAnEventWithBadTextArrives(t *testing.T) {
	t.Parallel()
	e := Start(t)
	c := &connector.Contact{Address: "+33600000009", Name: "Ze\x00ro \xff"}
	bad := connector.MessageReceived{
		Conversation: connector.Conversation{ID: "direct:" + c.Address, Peer: c}, Sender: c, ExternalID: "bad-1", At: time.Now(),
		Body: "be\x00fore \xc3\x28 after", Files: []connector.File{{Name: "a\x00.txt", Data: []byte{0, 0xff}}},
	}
	if err := e.Hub.Ingest(t.Context(), "whatsapp", bad); err != nil {
		t.Fatal(err)
	}
	m := last(t, e, personOf(t, e, "Zero \ufffd"))
	if m.Body != "before \ufffd( after" || len(m.Attachments) != 1 || m.Attachments[0].Name != "a.txt" || m.Attachments[0].Size != 2 {
		t.Errorf("message = %v", m)
	}
	if c.Name != "Ze\x00ro \xff" {
		t.Errorf("the event of the connector changed: %q", c.Name)
	}
}
