package hub_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func changeSettings(t *testing.T, e *Env, change func(*v1.Settings)) {
	t.Helper()
	s := Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
	change(s)
	Must(e.UpdateSettings(t.Context(), &v1.UpdateSettingsRequest{Settings: s}))(t)
}

func signals(t *testing.T, e *Env) []string {
	t.Helper()
	return Must(e.Fake.ListSignals(t.Context(), &v1.ListSignalsRequest{}))(t).Signals
}

// look opens the chat of a person, as a client does.
func look(t *testing.T, e *Env, person string) {
	t.Helper()
	Must(e.MarkRead(t.Context(), &v1.MarkReadRequest{
		Target: &v1.MarkReadRequest_PersonId{PersonId: person}, LastMessageId: last(t, e, person).Id,
	}))(t)
}

func TestReceiptsFollowTheOptions(t *testing.T) {
	t.Parallel()
	e := Start(t)
	sam := mergedFriend(t, e)
	look(t, e, sam) // The options are off.
	changeSettings(t, e, func(s *v1.Settings) { s.ReadReceipts = true })
	e.Receive("sms", "+33600000001", "Sam", "sms has none")
	look(t, e, sam)
	e.Receive("whatsapp", "+33600000001", "Sam R", "and now?")
	look(t, e, sam)
	want := []string{"whatsapp read direct:+33600000001"}
	e.Eventually("receipt", func() bool { return len(signals(t, e)) > 0 })
	changeSettings(t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"whatsapp": {ReadReceipts: proto.Bool(false)}}
	})
	e.Receive("whatsapp", "+33600000001", "Sam R", "secretly")
	look(t, e, sam)
	// A signal of the other kind proves that the hub did all the work before it.
	changeSettings(t, e, func(s *v1.Settings) { s.TypingSignal = true })
	for _, network := range []string{"sms", "whatsapp"} {
		Must(e.SetTyping(t.Context(), &v1.SetTypingRequest{PersonId: sam, Network: network}))(t)
	}
	want = append(want, "whatsapp typing direct:+33600000001")
	if got := signals(t, e); !slices.Equal(got, want) {
		t.Errorf("signals = %v, want %v", got, want)
	}
}

func TestReadStateOfMyMessages(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	send := func(body string) {
		Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "whatsapp", Body: body}))(t)
		e.Eventually("sent", func() bool { return last(t, e, sam).Deliveries[0].Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT })
	}
	send("one")
	send("two")
	var conv, external string
	if err := e.Pool.QueryRow(ctx, `SELECT c.external_id, d.external_id FROM delivery d JOIN conversation c ON c.id = d.conversation_id
		JOIN message m ON m.id = d.message_id WHERE m.body = 'one'`).Scan(&conv, &external); err != nil {
		t.Fatal(err)
	}
	Must(e.Fake.ReadReceived(ctx, &v1.ReadReceivedRequest{Network: "whatsapp", ConversationId: conv, ExternalId: external}))(t)
	e.Eventually("read", func() bool {
		m := chat(t, e, sam).Messages
		return m[len(m)-2].ReadAt != nil
	})
	if m := last(t, e, sam); m.ReadAt != nil {
		t.Error("the person did not read the second message")
	}
}

func TestTypingShowsOnlyWhereItIsPermitted(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	next := func(kind v1.ChangeKind) *v1.SubscribeResponse {
		for stream.Receive() {
			if m := stream.Msg(); m.Kind == kind || m.Kind == v1.ChangeKind_CHANGE_KIND_TYPING {
				return m
			}
		}
		t.Fatal(stream.Err())
		return nil
	}
	next(v1.ChangeKind_CHANGE_KIND_READY)
	types := func() {
		Must(e.Fake.TypeReceived(ctx, &v1.TypeReceivedRequest{Network: "whatsapp", FromAddress: alice("").FromAddress}))(t)
	}
	types()
	if m := next(v1.ChangeKind_CHANGE_KIND_TYPING); m.PersonId != person || m.Typing.Network != "whatsapp" {
		t.Errorf("typing = %v", m)
	}
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	types()
	receive(t, e, carol("marker"))                                              // The hub is ready with the signal before the end of this.
	_, _ = e.DeleteCalendar(ctx, &v1.DeleteCalendarRequest{CalendarId: "none"}) // It publishes an event.
	if m := next(v1.ChangeKind_CHANGE_KIND_TOOLS); m.Kind == v1.ChangeKind_CHANGE_KIND_TYPING {
		t.Errorf("a hidden chat shows %v", m)
	}
}

func TestLinkPreview(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	preview := func(id string) *v1.LinkPreview {
		return Must(e.GetLinkPreview(ctx, &v1.GetLinkPreviewRequest{MessageId: id}))(t).Preview
	}
	link := "look: " + e.URL + "/fake/page."
	id, _ := receive(t, e, alice(link))
	if p := preview(id); p != nil {
		t.Errorf("a stranger learns that the user read the message: %v", p)
	}
	person := personOf(t, e, "Alice")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "nice"}))(t)
	if p := preview(id); p.GetTitle() != "Two rooms, 14 rue Oberkampf" || p.Site != "127.0.0.1" || p.ImageType != "image/png" || len(p.Image) == 0 || p.Url != e.URL+"/fake/page" {
		t.Errorf("preview = %v", p)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.HideLinkPreviews = true })
	if p := preview(id); p != nil {
		t.Errorf("the option is off, but preview = %v", p)
	}
}

// firstRun waits for the message of a workflow.
func firstRun(t *testing.T, e *Env) (run *v1.WorkflowRun) {
	t.Helper()
	e.Eventually("run", func() bool {
		for _, w := range Must(e.ListWorkflows(t.Context(), &v1.ListWorkflowsRequest{}))(t).Workflows {
			if len(w.RecentRuns) > 0 {
				run = w.RecentRuns[0]
			}
		}
		return run != nil
	})
	return run
}

func TestModels(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	save := func(m *v1.Model, key string) *v1.Model {
		return Must(e.SaveModel(ctx, &v1.SaveModelRequest{Model: m, ApiKey: key}))(t).Model
	}
	url := e.URL + "/fake/llm/v1"
	a := save(&v1.Model{Name: "A", BaseUrl: url, Model: "named-a"}, "sk-0123456789-7Q2A")
	b := save(&v1.Model{Name: "B", BaseUrl: url, Model: "named-b"}, "short")
	if !a.InUse || b.InUse || a.KeyEnd != "7Q2A" || b.KeyEnd != "" || !b.HasApiKey {
		t.Errorf("a = %v, b = %v", a, b)
	}
	if r := Must(e.TestModel(ctx, &v1.TestModelRequest{ModelId: b.Id}))(t); !strings.HasPrefix(r.Answer, "named-b") {
		t.Errorf("answer = %q", r.Answer)
	}
	sam := mergedFriend(t, e)
	analyze := func() (string, error) {
		r, err := e.AnalyzeChat(ctx, &v1.AnalyzeChatRequest{Target: &v1.AnalyzeChatRequest_PersonId{PersonId: sam}})
		return r.GetAnswer(), err
	}
	Must(e.UseModel(ctx, &v1.UseModelRequest{ModelId: b.Id}))(t)
	if got, err := analyze(); err != nil || !strings.HasPrefix(got, "named-b") {
		t.Errorf("analysis = %q, %v", got, err)
	}
	// A workflow has its own model.
	w := workflow(sam, false, "Say hello.")
	w.Plan = &v1.WorkflowPlan{ModelId: a.Id}
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t)
	run := firstRun(t, e)
	if !strings.HasPrefix(run.Body, "named-a") || !strings.Contains(run.String(), "Write the message (A, ") {
		t.Errorf("run = %v", run)
	}
	// No other model takes the place of a deleted one.
	Must(e.DeleteModel(ctx, &v1.DeleteModelRequest{ModelId: b.Id}))(t)
	_, err := analyze()
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestCalendar(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	_, err := e.AddCalendar(ctx, &v1.AddCalendarRequest{Url: e.URL + "/fake/page"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	c := Must(e.AddCalendar(ctx, &v1.AddCalendarRequest{Name: "Work", Url: e.URL + "/fake/calendar.ics"}))(t).Calendar
	if strings.Contains(c.String(), "calendar.ics") {
		t.Errorf("the API returns the secret address: %v", c)
	}
	events := Must(e.ListEvents(ctx, &v1.ListEventsRequest{}))(t).Events
	if len(events) != 2 || events[0].Title != "Secret meeting" {
		t.Errorf("events = %v", events)
	}
	next := notifications(t, e)
	changeSettings(t, e, func(s *v1.Settings) { s.Notifications = &v1.NotificationSettings{QuietWhenBusy: true} })
	receive(t, e, alice("are you free?"))
	if n := next(); len(n) != 0 {
		t.Errorf("a notification during a meeting: %v", n)
	}
	Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: &v1.Settings{AutoLockMinutes: 5}}))(t)

	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	person := personOf(t, e, "Alice")
	draft := func(calendar bool) string {
		setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT, ReadCalendar: calendar})
		return Must(e.DraftReply(ctx, &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: person}, Network: "whatsapp"}))(t).Body
	}
	if d := draft(false); strings.Contains(d, "calendar") {
		t.Errorf("the LLM got the calendar without permission: %q", d)
	}
	if d := draft(true); !strings.Contains(d, "I see your calendar") {
		t.Errorf("draft = %q", d)
	}
	w := workflow(person, false, "Propose a time.")
	w.Network = "whatsapp"
	w.Plan = &v1.WorkflowPlan{Steps: []*v1.WorkflowStep{{Kind: v1.StepKind_STEP_KIND_CALENDAR}}}
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t)
	run := firstRun(t, e)
	if s := run.Steps[0]; !strings.Contains(s.Detail, "busy") || strings.Contains(s.String(), "Secret meeting") {
		t.Errorf("step = %v", s)
	}
	if !strings.Contains(run.Body, "I see your calendar") {
		t.Errorf("body = %q", run.Body)
	}
	// Without a calendar, the workflow stops. "Free" is not a safe guess.
	Must(e.DeleteCalendar(ctx, &v1.DeleteCalendarRequest{CalendarId: c.Id}))(t)
	Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t)
	e.Eventually("failed run", func() bool {
		runs := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows[0].RecentRuns
		return slices.ContainsFunc(runs, func(r *v1.WorkflowRun) bool { return strings.Contains(r.Error, "add a calendar") })
	})
}

func TestReminder(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	id, _ := receive(t, e, alice("call me back"))
	person := personOf(t, e, "Alice")
	set := func(at time.Time) error {
		_, err := e.SetReminder(ctx, &v1.SetReminderRequest{MessageId: id, At: timestamppb.New(at)})
		return err
	}
	wantCode(t, set(time.Now().Add(-time.Hour)), connect.CodeInvalidArgument)
	reminders := func() []*v1.Activity { return activity(t, e, v1.ActivityKind_ACTIVITY_KIND_REMINDER).Items }
	// The second time replaces the first one.
	if err := set(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if last(t, e, person).RemindAt == nil {
		t.Error("the message does not show its reminder")
	}
	next := notifications(t, e)
	if err := set(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	e.Eventually("reminder", func() bool { return len(reminders()) == 1 })
	if r := reminders()[0]; r.Body != "call me back" || r.GetPersonId() != person || last(t, e, person).RemindAt != nil {
		t.Errorf("reminder = %v", r)
	}
	if n := next(); len(n) != 1 || n[0].Notification.Title != "Reminder: Alice" {
		t.Errorf("notifications = %v", n)
	}
	if len(e.Sent()) != 0 {
		t.Errorf("a reminder sent %v", e.Sent())
	}
}

func TestTranslate(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, alice("other secret"))
	id, _ := receive(t, e, alice("bonjour"))
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	changeSettings(t, e, func(s *v1.Settings) { s.Language = "French" })
	r := Must(e.TranslateMessage(t.Context(), &v1.TranslateMessageRequest{MessageId: id}))(t)
	if r.Body != "Translation of: bonjour" || r.Language != "French" {
		t.Errorf("translation = %v", r)
	}
}

func TestExport(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("secret plan"))
	receive(t, e, &v1.ReceiveRequest{
		Network: "slack", FromAddress: "U1", FromName: "Carol", Body: "public", Files: []*v1.FakeFile{{Name: "a.txt", MediaType: "text/plain", Data: []byte("content")}},
	})
	setLLM(t, e, e.URL+"/fake/llm/v1", "sk-never-export-this")
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	person := personOf(t, e, "Alice")
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	export := func(token string) string {
		req := Must(http.NewRequestWithContext(ctx, http.MethodGet, e.URL+"/export", nil))(t)
		req.Header.Set("Tutti-Unlock", token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		data := Must(io.ReadAll(res.Body))(t)
		z := Must(zip.NewReader(bytes.NewReader(data), int64(len(data))))(t)
		all := ""
		for _, f := range z.File {
			r := Must(f.Open())(t)
			all += f.Name + "\n" + string(Must(io.ReadAll(r))(t)) + "\n"
		}
		return all
	}
	closed := export("")
	if !strings.Contains(closed, "public") || strings.Contains(closed, "secret plan") || strings.Contains(closed, "Alice") || strings.Contains(closed, "sk-never") {
		t.Errorf("export = %s", closed)
	}
	token := Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token
	if open := export(token); !strings.Contains(open, "secret plan") {
		t.Errorf("export after the unlock = %s", open)
	}
}
