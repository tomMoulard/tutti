package hub_test

import (
	"io"
	"io/fs"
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
	"github.com/tomMoulard/tutti/internal/store"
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

func TestDeviceKeepsTheSelectedTimeZone(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	zoneAfter := func(own bool) string {
		changeSettings(t, e, func(s *v1.Settings) { s.TimeZone, s.OwnTimeZone = "Europe/Paris", own })
		Must(e.SetTimeZone(ctx, &v1.SetTimeZoneRequest{TimeZone: "Asia/Tokyo"}))(t)
		return Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings.TimeZone
	}
	if zone := zoneAfter(true); zone != "Europe/Paris" {
		t.Errorf("a device changed the selected time zone to %s", zone)
	}
	if zone := zoneAfter(false); zone != "Asia/Tokyo" {
		t.Errorf("the time zone of the device is %s", zone)
	}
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
	if d := Must(e.DraftReply(ctx, r))(t); d.Body != "Fake draft from 1 messages." {
		t.Errorf("draft = %q", d.Body)
	}
	r.Draft, r.Change = "Yes", "shorter"
	if d := Must(e.DraftReply(ctx, r))(t); d.Body != "Fake draft, shorter." {
		t.Errorf("draft = %q", d.Body)
	}
	// The user asks for it, so the level of the chat does not matter.
	setLevel(ctx, t, e, sam, v1.AssistantLevel_ASSISTANT_LEVEL_OFF)
	Must(e.DraftReply(ctx, r))(t)
	if len(e.Sent()) != 0 {
		t.Errorf("a draft left: %v", e.Sent())
	}
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_OFF})
	_, err := e.DraftReply(ctx, r)
	wantCode(t, err, connect.CodeFailedPrecondition) // The user stopped the assistant.
}

// An update of Tutti must not give the assistant more than the user permitted.
func TestAnOldLevelDoesNotDoMoreByItself(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("first"))
	person := personOf(t, e, "Alice")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "hi"}))(t)
	e.Eventually("hi", func() bool { return len(e.Sent()) == 1 })
	var asked atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Yes, see you."}}]}`))
	}))
	defer server.Close()
	setLLM(t, e, server.URL, "")
	store := func(settings, chat string) {
		t.Helper()
		if _, err := e.Pool.Exec(ctx, "UPDATE settings SET options = $1 WHERE owner_id = 'me'", settings); err != nil {
			t.Fatal(err)
		}
		_, err := e.Pool.Exec(ctx, `INSERT INTO chat_flags (owner_id, chat_id, options) VALUES ('me', $1, $2)
			ON CONFLICT (owner_id, chat_id) DO UPDATE SET options = excluded.options`, person, chat)
		if err != nil {
			t.Fatal(err)
		}
	}
	// The answers that the assistant started.
	jobs := func() (n int) {
		t.Helper()
		if err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind = 'assistant_answer'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const quiet, writes, sends = "quiet", "writes", "sends"
	everywhere := func(level string) string { return `{"assistant": {"level": "ASSISTANT_LEVEL_` + level + `"}}` }
	network := func(level string) string {
		return `{"networkRules": {"whatsapp": {"assistant": "ASSISTANT_LEVEL_` + level + `"}}}`
	}
	chat := func(level string) string { return `{"assistant": "ASSISTANT_LEVEL_` + level + `"}` }
	for _, old := range []struct{ settings, chat, want string }{
		{"{}", "{}", quiet},
		{everywhere("OFF"), "{}", quiet},
		{everywhere("DRAFT"), "{}", quiet},
		{everywhere("ASK"), "{}", writes},
		{everywhere("ALONE"), "{}", sends},
		{network("OFF"), "{}", quiet},
		{network("DRAFT"), "{}", quiet},
		{network("ASK"), "{}", writes},
		{network("ALONE"), "{}", sends},
		{"{}", chat("OFF"), quiet},
		{"{}", chat("DRAFT"), quiet},
		{"{}", chat("ASK"), writes},
		{"{}", chat("ALONE"), sends},
		{everywhere("ALONE"), chat("DRAFT"), quiet},
		{network("ALONE"), chat("ASK"), writes},
		{everywhere("OFF"), chat("ALONE"), quiet},
	} {
		store(old.settings, old.chat)
		before, sent := jobs(), len(e.Sent())
		receive(t, e, alice("See you?"))
		switch old.want {
		case quiet:
			if n := jobs() - before; n != 0 {
				t.Errorf("%v: %d jobs", old, n)
			}
		case writes:
			e.Eventually("a draft waits", func() bool { return len(waiting(t, e)) == 1 })
		case sends:
			sent++
			e.Eventually("a reply leaves", func() bool { return len(e.Sent()) == sent })
		}
		if len(e.Sent()) != sent || old.want != writes && len(waiting(t, e)) != 0 {
			t.Errorf("%v: %v waits, sent %v", old, waiting(t, e), e.Sent())
		}
	}
	if n := asked.Load(); n != 7 {
		t.Errorf("the model got %d requests", n)
	}
}

func TestADraftWaitsUntilTheNextMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("first"))
	receive(t, e, carol("first"))
	person := personOf(t, e, "Alice")
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ASK})
	draft := func(source string) {
		t.Helper()
		e.Eventually("a draft for "+source, func() bool { w := waiting(t, e); return len(w) == 1 && w[0].Source == source })
	}
	closed := func(source string) {
		t.Helper()
		for _, r := range runs(t, e) {
			if r.Source == source && (r.Status != v1.RunStatus_RUN_STATUS_DISMISSED || r.Steps[len(r.Steps)-1].Detail != "The chat got a newer message") {
				t.Errorf("run = %v", r)
			}
		}
	}
	receive(t, e, alice("Lunch?"))
	draft("Lunch?")
	receive(t, e, carol("A different chat")) // Its own draft does not end the one of Alice.
	e.Eventually("two drafts", func() bool { return len(waiting(t, e)) == 2 })
	receive(t, e, alice("Or dinner?")) // The person writes again.
	e.Eventually("a new draft for Alice", func() bool {
		w := waiting(t, e)
		return len(w) == 2 && w[0].Source == "Or dinner?"
	})
	closed("Lunch?")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "Dinner"}))(t)
	draft("A different chat")
	closed("Or dinner?")
	receive(t, e, alice("Where?"))
	e.Eventually("a third draft", func() bool { return len(waiting(t, e)) == 2 })
	peer := &connector.Contact{Address: "+33600000002", Name: "Alice"}
	own := connector.MessageReceived{
		Conversation: connector.Conversation{ID: "direct:" + peer.Address, Peer: peer}, ExternalID: "from-my-phone", Body: "At home", At: time.Now(),
	}
	if err := e.Hub.Ingest(ctx, "whatsapp", own); err != nil {
		t.Fatal(err)
	}
	draft("A different chat")
	closed("Where?")
}

func TestAnAnswerOnADifferentNetworkEndsTheDraft(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	person := e.Receive("whatsapp", "+33600000002", "Alice", "first")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: e.Receive("sms", "+33600000009", "Al", "first")}))(t)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ASK})
	receive(t, e, alice("Lunch?"))
	receive(t, e, carol("Lunch?"))
	e.Eventually("two drafts", func() bool { return len(waiting(t, e)) == 2 })
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "sms", Body: "Yes"}))(t)
	if w := waiting(t, e); len(w) != 1 || w[0].GetPersonId() == person {
		t.Errorf("drafts = %v", w)
	}
}

// migrateAgain runs a migration a second time, on the rows of an older version.
func migrateAgain(t *testing.T, e *Env, name string) {
	t.Helper()
	files := Must(fs.Glob(store.Migrations(), "migrations/*_"+name+".sql"))(t)
	if len(files) != 1 {
		t.Fatalf("migrations = %v", files)
	}
	up, _, _ := strings.Cut(string(Must(fs.ReadFile(store.Migrations(), files[0]))(t)), "-- +goose Down")
	if _, err := e.Pool.Exec(t.Context(), up); err != nil {
		t.Fatal(err)
	}
}

func TestTheUpdateEndsTheOldDrafts(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("Lunch?"))
	receive(t, e, alice("Never mind"))
	receive(t, e, carol("Dinner?"))
	for _, body := range []string{"Lunch?", "Never mind", "Dinner?"} {
		_, err := e.Pool.Exec(ctx, `INSERT INTO workflow_run (id, owner_id, status, body, person_id, network, message_id, steps)
			SELECT 'run-' || m.id, m.owner_id, 'waiting', 'Yes', i.person_id, 'whatsapp', m.id, '[{"title": "Send", "status": 2}]'
			FROM message m JOIN conversation c ON c.id = m.conversation_id JOIN identity i ON i.id = c.identity_id WHERE m.body = $1`, body)
		if err != nil {
			t.Fatal(err)
		}
	}
	migrateAgain(t, e, "old_drafts")
	for _, r := range runs(t, e) {
		want, detail := v1.RunStatus_RUN_STATUS_WAITING, ""
		if r.Source == "Lunch?" {
			want, detail = v1.RunStatus_RUN_STATUS_DISMISSED, "The chat got a newer message"
		}
		if r.Status != want || len(r.Steps) != 1 || r.Steps[0].Title != "Send" || r.Steps[0].Detail != detail {
			t.Errorf("run = %v", r)
		}
	}
	if n := len(waiting(t, e)); n != 2 {
		t.Errorf("%d drafts wait", n)
	}
}

func TestLimitOfAnAnswer(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("first"))
	person := personOf(t, e, "Alice")
	var prompt atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		prompt.Store(string(data))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"I will call you."}}]}`))
	}))
	defer server.Close()
	setLLM(t, e, server.URL, "")
	limit := func(text string) error {
		_, err := e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{
			Target:  &v1.SetChatOptionsRequest_PersonId{PersonId: person},
			Options: &v1.ChatOptions{Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_ASK, AssistantLimit: text},
		})
		return err
	}
	wantCode(t, limit(strings.Repeat("é", 1001)), connect.CodeInvalidArgument)
	if err := limit("  May say you will call "); err != nil {
		t.Fatal(err)
	}
	if o := chatOf(t, e, "Alice").Options; o.AssistantLimit != "May say you will call" {
		t.Errorf("options = %v", o)
	}
	receive(t, e, alice("Are you free?"))
	e.Eventually("a draft", func() bool { return len(waiting(t, e)) == 1 })
	if p := prompt.Load().(string); !strings.Contains(p, "limit for the answers in this chat: May say you will call.") {
		t.Errorf("prompt = %s", p)
	}
}

func TestDraftReplyWorksInATeamUntilTheUserStopsTheAssistant(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	groupOf(t, e, "First", "U0CAROL")
	id := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Second", Members: []*v1.FakeContact{{Address: "U0CAROL"}}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", GroupId: id, Body: "in Second"})
	first := chatOf(t, e, "First").GetTeamId()
	const off = v1.AssistantLevel_ASSISTANT_LEVEL_OFF
	// Teams with the same people are one chat, and the first one has its options.
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{
		Target:  &v1.SetChatOptionsRequest_TeamId{TeamId: first},
		Options: &v1.ChatOptions{Assistant: off, ReplyLanguages: []string{"Italian"}},
	}))(t)
	prompt, _ := digestServer(t, e, "Ciao.")
	draft := func(team *v1.Team) error {
		_, err := e.DraftReply(ctx, &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_TeamId{TeamId: team.Id}})
		return err
	}
	teams := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: first}))(t).Teams
	if len(teams) != 2 {
		t.Fatalf("teams = %v", teams)
	}
	for _, team := range teams {
		if err := draft(team); err != nil || !strings.Contains(prompt(), "in Italian") {
			t.Errorf("%s: %v, prompt = %s", team.Name, err, prompt())
		}
	}
	setAssistant(t, e, &v1.AssistantSettings{Level: off})
	for _, team := range teams {
		wantCode(t, draft(team), connect.CodeFailedPrecondition)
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

// The user asks for the draft, so the level of a network does not matter.
func TestDraftReplyInARelayReadsEachNetwork(t *testing.T) {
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
	if p := prompt(); !strings.Contains(p, "lemon") || !strings.Contains(p, "orange") {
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

	// The user turned the limit off.
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ALONE, MaxMessagesADay: 2, AllowManyMessages: true})
	receive(t, e, alice("And on Sunday?"))
	e.Eventually("no limit", func() bool { return len(e.Sent()) == 4 })

	// Off stops everything.
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_OFF})
	receive(t, e, alice("Still there?"))
	time.Sleep(500 * time.Millisecond)
	if n := len(waiting(t, e)); n > 1 || len(e.Sent()) != 4 {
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
	if run.WorkflowName != "Check in" || run.Source != "Which date is good?" || run.TargetName != "Bob" || len(run.Steps) < 3 || !strings.Contains(run.Steps[1].Detail, "found it") {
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
