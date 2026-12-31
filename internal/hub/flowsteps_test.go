package hub_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const (
	sendPicture   = v1.StepKind_STEP_KIND_PICTURE
	sendVideo     = v1.StepKind_STEP_KIND_VIDEO
	sendRecording = v1.StepKind_STEP_KIND_VOICE
	startCall     = v1.StepKind_STEP_KIND_CALL
	runAgent      = v1.StepKind_STEP_KIND_AGENT
	runCode       = v1.StepKind_STEP_KIND_CODE
)

// withSteps answers a person by SMS, with these steps before the last message.
func withSteps(person string, autoSend bool, steps ...*v1.WorkflowStep) *v1.Workflow {
	w := answerTo(person)
	w.AutoSend, w.Plan.Steps = autoSend, steps
	return w
}

func saved(t *testing.T, e *Env, w *v1.Workflow) *v1.Workflow {
	t.Helper()
	return Must(e.SaveWorkflow(t.Context(), &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
}

func runNow(t *testing.T, e *Env, w *v1.Workflow) *v1.WorkflowRun {
	t.Helper()
	return Must(e.RunWorkflow(t.Context(), &v1.RunWorkflowRequest{WorkflowId: saved(t, e, w).Id}))(t).Run
}

func filesOf(t *testing.T, e *Env, person string) (names []string) {
	t.Helper()
	for _, m := range Must(e.GetPersonChat(t.Context(), &v1.GetPersonChatRequest{PersonId: person}))(t).Messages {
		for _, a := range m.Attachments {
			names = append(names, a.Name+" "+m.Body)
		}
	}
	return names
}

func TestAWorkflowSendsItsPictureEachTime(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("whatsapp", "+33600000003", "Bob", "hello")
	script(t, e, says("never"))
	id, _ := upload(t, e, "map.png", string(picture(t, 9)))
	w := withSteps(bob, true, &v1.WorkflowStep{Kind: sendPicture, Text: "The way", FileId: id, FileName: "wrong"})
	w.Network = "whatsapp"
	w = saved(t, e, w)
	if name := w.Plan.Steps[0].FileName; name != "map.png" {
		t.Errorf("the step names its file %q", name)
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE attachment SET created_at = now() - interval '9 days' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 2; n++ {
		run := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t).Run
		if log := titles(run); run.Sent != 2 || !strings.Contains(log, "Send a picture by WhatsApp") || !strings.HasSuffix(log, "Send by WhatsApp") {
			t.Errorf("run = %v", run)
		}
		if names := filesOf(t, e, bob); len(names) != n || names[0] != "map.png The way" {
			t.Errorf("files = %v", names)
		}
	}
	w.AutoSend = false
	run := runNow(t, e, w)
	if run.Status != v1.RunStatus_RUN_STATUS_WAITING || run.Body != "The way" || onlyWaiting(t, e).File.GetName() != "map.png" {
		t.Errorf("a picture asks first: %v", run)
	}
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run.Id, Body: "This way"}))(t)
	e.Eventually("the picture leaves with the new text", func() bool { return filesOf(t, e, bob)[2] == "map.png This way" })
	e.Eventually("then the message waits", func() bool { r := onlyWaiting(t, e); return r != nil && r.Body == "See you there" && r.File == nil })
}

// onlyWaiting returns the run that waits for the user.
func onlyWaiting(t *testing.T, e *Env) (waiting *v1.WorkflowRun) {
	t.Helper()
	for _, r := range runs(t, e) {
		if r.Status == v1.RunStatus_RUN_STATUS_WAITING {
			waiting = r
		}
	}
	return waiting
}

func TestAStepRefusesAWrongFile(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("never"))
	photo, _ := upload(t, e, "map.png", string(picture(t, 9)))
	video, _ := upload(t, e, "clip.mp4", "\x00\x00\x00\x18ftypmp42")
	voice, _ := upload(t, e, "hello.webm&voice=true&duration_ms=900", "sound")
	saved(t, e, withSteps(bob, false,
		&v1.WorkflowStep{Kind: sendPicture, FileId: photo}, &v1.WorkflowStep{Kind: sendVideo, FileId: video}, &v1.WorkflowStep{Kind: sendRecording, FileId: voice}))
	long := strings.Repeat("a", 1<<20)
	team, _, _ := relayTeam(t, e)
	toTeam := withSteps("", false, &v1.WorkflowStep{Kind: startCall})
	toTeam.Target = &v1.Workflow_TeamId{TeamId: team.Id}
	onlyDraft := withSteps(bob, false, &v1.WorkflowStep{Kind: sendPicture, FileId: photo})
	onlyDraft.Plan.Result = v1.WorkflowResult_WORKFLOW_RESULT_DRAFT
	for name, w := range map[string]*v1.Workflow{
		"no file":             withSteps(bob, false, &v1.WorkflowStep{Kind: sendPicture}),
		"a video as picture":  withSteps(bob, false, &v1.WorkflowStep{Kind: sendPicture, FileId: video}),
		"a picture as sound":  withSteps(bob, false, &v1.WorkflowStep{Kind: sendRecording, FileId: photo}),
		"a picture as video":  withSteps(bob, false, &v1.WorkflowStep{Kind: sendVideo, FileId: photo}),
		"a very long code":    withSteps(bob, false, &v1.WorkflowStep{Kind: runCode, Text: long}),
		"an agent, no task":   withSteps(bob, false, &v1.WorkflowStep{Kind: runAgent}),
		"a call without text": withSteps(bob, false, &v1.WorkflowStep{Kind: startCall}),
		"a call with a team":  toTeam,
		"a draft and a file":  onlyDraft,
	} {
		_, err := e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w})
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestACallAlwaysAsksTheUser(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	script(t, e, says("never"))
	run := runNow(t, e, withSteps(bob, true, &v1.WorkflowStep{Kind: startCall, Text: "Ask about the keys"}))
	waiting := onlyWaiting(t, e)
	if run.Status != v1.RunStatus_RUN_STATUS_WAITING || !waiting.Call.GetInApp() || waiting.Body != "Ask about the keys" || len(e.Sent()) != 0 {
		t.Fatalf("run = %v", waiting)
	}
	if log := titles(waiting); !strings.HasSuffix(log, "Waits for you > Start a call") {
		t.Errorf("log = %s", log)
	}
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run.Id, Body: waiting.Body}))(t)
	run = onlyRun(t, e, v1.RunStatus_RUN_STATUS_SENT)
	if sent := e.Sent(); len(sent) != 1 || sent[0] != "sms:See you there" || run.Sent != 1 {
		t.Errorf("after the call: sent %v, run %v", sent, run)
	}
	zoe := e.Receive("bluesky", "did:plc:zoe", "Zoe", "hello")
	w := withSteps(zoe, true, &v1.WorkflowStep{Kind: startCall, Text: "Say hello"})
	w.Network = "bluesky"
	if run := runNow(t, e, w); run.Status != v1.RunStatus_RUN_STATUS_FAILED || !strings.Contains(titles(run), "Could not start a call There are no calls by Bluesky") {
		t.Errorf("a network without calls: %v", run)
	}
}

func TestAWorkflowRunsCode(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000003", "Bob", "2 nights, 3 persons")
	bob := personOf(t, e, "Bob")
	var prompt atomic.Value
	script(t, e, func(_, p string) string { prompt.Store(p); return "Fine" })
	code := func(text string) *v1.WorkflowRun {
		t.Helper()
		w := withSteps(bob, false, &v1.WorkflowStep{Kind: runCode, Text: text})
		return Must(e.TestWorkflow(ctx, &v1.TestWorkflowRequest{Workflow: w, MessageId: idOf(t, e, "2 nights, 3 persons")}))(t).Run
	}
	run := code("const [nights, persons] = message.match(/\\d+/g); nights * persons * 20")
	if !strings.Contains(titles(run), "Ran the code 120") || !strings.Contains(prompt.Load().(string), "Result of the code: 120") {
		t.Errorf("run = %v", run)
	}
	for text, want := range map[string]string{"while (true) {}": "more than 2 seconds", "nights": "nights"} {
		if run := code(text); run.Status != v1.RunStatus_RUN_STATUS_FAILED || !strings.Contains(titles(run), "Could not run the code") || !strings.Contains(run.Error, want) {
			t.Errorf("%s: %v", text, run)
		}
	}
}

func TestAnAgentWorksOnATask(t *testing.T) {
	t.Parallel()
	e := Start(t)
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	moves := func(answers ...string) (last *atomic.Value) {
		last = &atomic.Value{}
		script(t, e, func(system, p string) string {
			if !strings.HasPrefix(system, "You work on a task alone") {
				return "Fine"
			}
			last.Store(p)
			return answers[min(strings.Count(p, "\nResult: "), len(answers)-1)]
		})
		return last
	}
	agent := withSteps(bob, false, &v1.WorkflowStep{Kind: runAgent, Text: "Read " + e.URL + "/fake/page and tell me the rent of a year"})
	last := moves("PAGE: "+e.URL+"/fake/page", "PAGE: "+e.URL+"/fake/page?secret=hello", "CODE: 12 * 1000", "CODE: nothing()", "DONE: 12000 euros")
	run := runNow(t, e, agent)
	if !strings.Contains(titles(run), "The agent did its task 12000 euros") || run.Status != v1.RunStatus_RUN_STATUS_WAITING {
		t.Errorf("run = %v", run)
	}
	for _, want := range []string{"Two rooms", "Error: this address is not in the task", "Result: 12000\n", "Result: Error: "} {
		if p := last.Load().(string); !strings.Contains(p, want) {
			t.Errorf("no %q in %s", want, p)
		}
	}
	moves("CODE: 1")
	if run := runNow(t, e, agent); run.Error != "It had no result after 8 moves" {
		t.Errorf("an agent without an end: %v", run)
	}
	moves("")
	if run := runNow(t, e, agent); !strings.Contains(titles(run), "The agent did not end its task The model gave an answer that Tutti cannot read") {
		t.Errorf("a model without an answer: %v", run)
	}
}

func TestTheAssistantKeepsTheFileOfAStep(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hello")
	assistantReads(t, e)
	id, _ := upload(t, e, "map.png", string(picture(t, 9)))
	w := withSteps(bob, false, &v1.WorkflowStep{Kind: sendPicture, Text: "The way", FileId: id})
	script(t, e, func(_, p string) string {
		if !strings.Contains(p, id) {
			return "I see no file."
		}
		return fmt.Sprintf("Done.\n```workflow\n{\"person\": \"Bob\", \"name\": \"New\", \"instructions\": \"x\", \"steps\": [{\"kind\": \"picture\", \"file\": %q}, {\"kind\": \"call\", \"text\": \"keys\"}, {\"kind\": \"agent\", \"text\": \"look\"}, {\"kind\": \"code\", \"text\": \"1\"}]}\n```", id)
	})
	draft := Must(e.DraftWorkflow(ctx, &v1.DraftWorkflowRequest{Workflow: w, Talk: []*v1.AssistantMessage{{FromMe: true, Body: "Call him too"}}}))(t).Workflow
	if steps := draft.GetPlan().GetSteps(); len(steps) != 4 || steps[0].FileId != id || steps[1].Kind != startCall || steps[2].Kind != runAgent || steps[3].Kind != runCode {
		t.Errorf("draft = %v", draft)
	}
}

func TestTheAssistantLooksAtAPicture(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	assistantReads(t, e)
	receive(t, e, alice("hello"))
	var asked atomic.Value
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		asked.Store(string(data))
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "A gray square."}}}})
	}))
	t.Cleanup(s.Close)
	setLLM(t, e, s.URL, "")
	id, _ := upload(t, e, "square.png", string(picture(t, 9)))
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{FileId: id}))(t)
	if p := asked.Load().(string); !strings.Contains(p, "data:image/jpeg;base64,") || !strings.Contains(p, "[Picture]") {
		t.Errorf("prompt = %s", p)
	}
	list := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages
	if len(list) != 2 || list[0].File.GetName() != "square.png" || list[1].Body != "A gray square." {
		t.Errorf("messages = %v", list)
	}
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "And now?"}))(t)
	if p := asked.Load().(string); strings.Contains(p, "base64") || !strings.Contains(p, "[Picture]") {
		t.Errorf("the next prompt = %s", p)
	}
	text, _ := upload(t, e, "a.txt", "no picture")
	for _, r := range []*v1.AskAssistantRequest{{}, {FileId: "nothing"}, {FileId: text}} {
		if _, err := e.AskAssistant(ctx, r); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%v: %v", r, err)
		}
	}
}
