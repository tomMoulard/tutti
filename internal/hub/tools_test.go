package hub_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/hub"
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
	conv, external := externalID(t, e, "one")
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
			if m := stream.Msg(); m.Kind == kind || m.GetTyping().GetName() != "" {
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
	if m := next(v1.ChangeKind_CHANGE_KIND_TYPING); m.PersonId != person || m.Typing.Network != "whatsapp" || m.Typing.Name != "Alice" {
		t.Errorf("typing = %v", m)
	}
	receive(t, e, alice("I wrote it"))
	if m := next(v1.ChangeKind_CHANGE_KIND_TYPING); m.PersonId != person || m.Typing.Name != "" || m.Typing.IdentityId == "" {
		t.Errorf("after the message, typing = %v", m)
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
	// The list of the endpoint, with a new key or with the saved one.
	for _, r := range []*v1.ListEndpointModelsRequest{{BaseUrl: url + "/", ApiKey: "sk-1"}, {BaseUrl: url, ModelId: a.Id}} {
		if got := Must(e.ListEndpointModels(ctx, r))(t).Models; !slices.Equal(got, []string{"fake", "named-large"}) {
			t.Errorf("models = %v", got)
		}
	}
	// A saved key never goes to a different address.
	var got http.Header
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		_, _ = w.Write([]byte(`{"data": []}`))
	}))
	defer other.Close()
	_, err := e.ListEndpointModels(ctx, &v1.ListEndpointModelsRequest{BaseUrl: other.URL, ModelId: a.Id})
	wantCode(t, err, connect.CodeUnimplemented)
	if got == nil || got.Get("Authorization") != "" {
		t.Errorf("headers = %v", got)
	}
	_, err = e.ListEndpointModels(ctx, &v1.ListEndpointModelsRequest{BaseUrl: "nothing"})
	wantCode(t, err, connect.CodeInvalidArgument)
	_, err = e.ListEndpointModels(ctx, &v1.ListEndpointModelsRequest{BaseUrl: url, ModelId: "unknown"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	for status, want := range map[int]connect.Code{
		http.StatusUnauthorized: connect.CodeFailedPrecondition, http.StatusForbidden: connect.CodeFailedPrecondition,
		http.StatusNotFound: connect.CodeUnimplemented, http.StatusBadGateway: connect.CodeUnavailable,
	} {
		refuses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		_, err = e.ListEndpointModels(ctx, &v1.ListEndpointModelsRequest{BaseUrl: refuses.URL})
		wantCode(t, err, want)
		refuses.Close()
		_, err = e.ListEndpointModels(ctx, &v1.ListEndpointModelsRequest{BaseUrl: refuses.URL})
		wantCode(t, err, connect.CodeUnavailable)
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
	if !strings.HasPrefix(run.Body, "named-a") || !strings.Contains(run.String(), "A, 1 second") {
		t.Errorf("run = %v", run)
	}
	// No other model takes the place of a deleted one.
	Must(e.DeleteModel(ctx, &v1.DeleteModelRequest{ModelId: b.Id}))(t)
	_, err = analyze()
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
		return slices.ContainsFunc(runs, func(r *v1.WorkflowRun) bool { return strings.Contains(r.Error, "Add a calendar") })
	})
}

// calendarServer answers each request after the next wait of the list. A
// negative wait never answers. After the list, it answers immediately.
func calendarServer(t *testing.T, waits ...time.Duration) (string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := int(hits.Add(1)) - 1; n < len(waits) {
			wait := r.Context().Done()
			if waits[n] >= 0 {
				timer := time.NewTimer(waits[n])
				defer timer.Stop()
				select {
				case <-timer.C:
				case <-wait:
					return
				}
			} else {
				<-wait
				return
			}
		}
		_, _ = w.Write([]byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:test\r\nEND:VCALENDAR\r\n"))
	}))
	t.Cleanup(server.Close)
	return server.URL + "/a.ics", &hits
}

// A calendar server that is too slow for a caller is an error that the hub
// keeps for the callers with as little time, so the next message does not wait
// for it again. A caller that left tells nothing. A caller with more time
// tries, and its events are then for all.
func TestSlowCalendarIsKept(t *testing.T) {
	t.Parallel()
	// The add, then three requests without an answer, then a good server.
	address, hits := calendarServer(t, 0, -1, -1, -1)
	e, ctx := Start(t), t.Context()
	Must(e.AddCalendar(ctx, &v1.AddCalendarRequest{Url: address}))(t)
	Must(e.ListCalendars(ctx, &v1.ListCalendarsRequest{}))(t)
	if got := hits.Load(); got != 1 {
		t.Fatalf("%d requests for a new calendar", got)
	}
	e.Restart() // The memory is empty again.
	list := func(ctx context.Context) string {
		t.Helper()
		return Must(e.Hub.ListCalendars(ctx, &v1.ListCalendarsRequest{}))(t).Calendars[0].Error
	}
	short := func() string {
		t.Helper()
		limited, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		defer cancel()
		return list(limited)
	}

	left, leave := context.WithCancel(ctx)
	defer leave()
	// The caller leaves during the request to the calendar, not during a query of the database.
	go func() {
		for hits.Load() < 2 && left.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		leave()
	}()
	list(left)
	if got := short(); got == "" || hits.Load() != 3 {
		t.Fatalf("a slow server = %q after %d requests", got, hits.Load())
	}
	if got := short(); got == "" || hits.Load() != 3 {
		t.Errorf("the next call with the same limit = %q after %d requests", got, hits.Load())
	}
	// The short limit says nothing to a caller that can wait.
	longer, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	defer cancel()
	if got := list(longer); got == "" || hits.Load() != 4 {
		t.Errorf("a call with twice the time = %q after %d requests", got, hits.Load())
	}
	if got := list(ctx); got != "" || hits.Load() != 5 {
		t.Errorf("a call without a limit = %q after %d requests", got, hits.Load())
	}
	if got := short(); got != "" || hits.Load() != 5 {
		t.Errorf("a short call after a good read = %q after %d requests", got, hits.Load())
	}
}

// A read that ends at its time limit does not replace the events that a
// different caller loaded in the same moment.
func TestSlowCalendarKeepsGoodEvents(t *testing.T) {
	t.Parallel()
	// The add, then one late answer, then one request without an answer.
	address, hits := calendarServer(t, 0, 400*time.Millisecond, -1)
	e, ctx := Start(t), t.Context()
	Must(e.AddCalendar(ctx, &v1.AddCalendarRequest{Url: address}))(t)
	e.Restart()
	list := func(ctx context.Context) string {
		return Must(e.Hub.ListCalendars(ctx, &v1.ListCalendarsRequest{}))(t).Calendars[0].Error
	}
	patient := make(chan string, 1)
	go func() { patient <- list(ctx) }()
	e.Eventually("the first read", func() bool { return hits.Load() == 2 })
	limited, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if got := list(limited); got == "" {
		t.Error("a server without an answer gave no error")
	}
	if got := <-patient; got != "" {
		t.Fatalf("the patient read = %q", got)
	}
	if got := list(ctx); got != "" || hits.Load() != 3 {
		t.Errorf("after the two reads = %q after %d requests", got, hits.Load())
	}
}

// The memory holds the events of the calendars that exist, and no others.
func TestCalendarMemory(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, err := e.AddCalendar(ctx, &v1.AddCalendarRequest{Url: e.URL + "/fake/page"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if n := e.Hub.KeptCalendars(); n != 0 {
		t.Errorf("%d calendars stay after a wrong address", n)
	}
	c := Must(e.AddCalendar(ctx, &v1.AddCalendarRequest{Url: e.URL + "/fake/calendar.ics"}))(t).Calendar
	if n := e.Hub.KeptCalendars(); n != 1 {
		t.Errorf("%d calendars in the memory", n)
	}
	Must(e.DeleteCalendar(ctx, &v1.DeleteCalendarRequest{CalendarId: c.Id}))(t)
	if n := e.Hub.KeptCalendars(); n != 0 {
		t.Errorf("%d calendars stay after the deletion", n)
	}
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
	if n := next(1); len(n) != 1 || n[0].Notification.Title != "Reminder: Alice" {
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
	if r.Body != "Translation of: bonjour" || r.Language != "French" || r.From != "French" {
		t.Errorf("translation = %v", r)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.Languages = []string{"German", "Italian"} })
	for ask, want := range map[string]string{"": "German", "Italian": "Italian", "Arabic": "Arabic"} {
		r := Must(e.TranslateMessage(t.Context(), &v1.TranslateMessageRequest{MessageId: id, Language: ask}))(t)
		if r.Language != want {
			t.Errorf("translation for %q = %v", ask, r)
		}
	}
	_, err := e.TranslateMessage(t.Context(), &v1.TranslateMessageRequest{MessageId: id, Language: "Klingon"})
	wantCode(t, err, connect.CodeInvalidArgument)
	s := Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
	s.Languages = []string{" "}
	_, err = e.UpdateSettings(t.Context(), &v1.UpdateSettingsRequest{Settings: s})
	wantCode(t, err, connect.CodeInvalidArgument)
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
		res, err := e.HTTP.Do(req)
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

func TestFollowThreads(t *testing.T) {
	t.Parallel()
	e := Start(t)
	g := Must(e.Fake.CreateGroup(t.Context(), &v1.CreateGroupRequest{Network: "slack", Title: "Office", Members: []*v1.FakeContact{{Address: "U1", Name: "Dan"}, {Address: "U2", Name: "Eve"}}}))(t).GroupId
	_, at := receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U1", GroupId: g, Body: "Who comes?"})
	_, direct := receive(t, e, carol("Which date?"))
	for _, x := range []struct {
		follow v1.FollowThreads
		want   int // The new lines of the activity after one reply in each thread.
	}{
		{v1.FollowThreads_FOLLOW_THREADS_UNSPECIFIED, 1}, {v1.FollowThreads_FOLLOW_THREADS_ALL, 2}, {v1.FollowThreads_FOLLOW_THREADS_NONE, 0},
	} {
		changeSettings(t, e, func(s *v1.Settings) { s.FollowThreads = x.follow })
		count := func() int { return len(activity(t, e, v1.ActivityKind_ACTIVITY_KIND_THREAD).Items) }
		before := count()
		receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U2", GroupId: g, Body: "I do", ReplyTo: at.ExternalId})
		answer := carol("Monday")
		answer.ReplyTo = direct.ExternalId
		receive(t, e, answer)
		if n := count() - before; n != x.want {
			t.Errorf("%v: %d new lines, want %d", x.follow, n, x.want)
		}
	}
}

func TestFollowOneThread(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Office", Members: []*v1.FakeContact{{Address: "U1", Name: "Dan"}, {Address: "U2", Name: "Eve"}}}))(t).GroupId
	root, at := receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U1", GroupId: g, Body: "Who comes?"})
	reply := func() string {
		id, _ := receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U2", GroupId: g, Body: "I do", ReplyTo: at.ExternalId})
		return id
	}
	last := reply() // The other people talk, so the user does not follow the thread.
	for _, x := range []struct {
		message string
		rule    v1.FollowThreads
		follow  bool
	}{
		{root, v1.FollowThreads_FOLLOW_THREADS_NONE, true},
		{last, v1.FollowThreads_FOLLOW_THREADS_ALL, false}, // A reply also names its thread.
	} {
		changeSettings(t, e, func(s *v1.Settings) { s.FollowThreads = x.rule })
		Must(e.FollowThread(ctx, &v1.FollowThreadRequest{MessageId: x.message, Follow: x.follow}))(t)
		lines := func() int { return len(activity(t, e, v1.ActivityKind_ACTIVITY_KIND_THREAD).Items) }
		before := lines()
		reply()
		if told := lines() > before; told != x.follow {
			t.Errorf("follow %t: the activity has a new line = %t", x.follow, told)
		}
		team := chatOf(t, e, "Office").GetTeamId()
		if m := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t).Messages[0]; m.Thread.Mine != x.follow || m.Thread.Followed != x.follow {
			t.Errorf("follow %t: the card says %v", x.follow, m.Thread)
		}
		if n := len(Must(e.ListThreads(ctx, &v1.ListThreadsRequest{OnlyMine: true}))(t).Threads); n == 1 != x.follow {
			t.Errorf("follow %t: %d threads of the user", x.follow, n)
		}
	}
}

func TestTopEmoji(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	want := func(emoji string) {
		t.Helper()
		if got := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).TopEmoji; got != emoji {
			t.Errorf("the top emoji is %q, want %q", got, emoji)
		}
	}
	want("👍")
	for _, emoji := range []string{"🎉", "❤️", "❤️"} {
		id, _ := receive(t, e, alice("Hi"))
		Must(e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: id, Emoji: emoji}))(t)
	}
	want("❤️")

	// The open pages load the options again.
	id, _ := receive(t, e, alice("Hi"))
	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	Must(e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: id, Emoji: "🎉"}))(t)
	want("🎉")
	for stream.Receive() {
		if stream.Msg().Kind == v1.ChangeKind_CHANGE_KIND_DIRECTORY {
			return
		}
	}
	t.Error(stream.Err())
}

func TestOptionsOfSending(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("Hi"))
	person := personOf(t, e, "Alice")
	if c := chat(t, e, person); !slices.Contains(c.NewNetworks, "whatsapp") {
		t.Errorf("new networks = %v", c.NewNetworks)
	}
	// The place of this photo is a text in its XMP block.
	place := "http://ns.adobe.com/xap/1.0/\x00<x GPSLatitude='48.8566'/>"
	photo := "\xff\xd8\xff\xe1\x00" + string(rune(len(place)+2)) + place + "\xff\xda\x00\x02"
	send := func(body string) *v1.SentMessage {
		file, _ := upload(t, e, "a.jpg", photo)
		Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: body, AttachmentIds: []string{file}}))(t)
		var last *v1.SentMessage
		e.Eventually(body, func() bool {
			all := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages
			if len(all) > 0 {
				last = all[len(all)-1]
			}
			return last != nil && last.Body == body
		})
		return last
	}
	if s := send("one"); s.NewThread || len(s.FileData) != 1 || strings.Contains(string(s.FileData[0]), "48.8566") {
		t.Errorf("sent = %v", s)
	}
	if c := chat(t, e, person); slices.Contains(c.NewNetworks, "whatsapp") {
		t.Errorf("new networks after a message = %v", c.NewNetworks)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.NewEmail, s.KeepPhotoPlace = true, true })
	if s := send("two"); !s.NewThread || string(s.FileData[0]) != photo {
		t.Errorf("sent = %v", s)
	}
}

func TestReplyByTheNetworkUsedLast(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("Hi"))
	person := personOf(t, e, "Alice")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "Hello"}))(t)
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33611112222", FromName: "Alice B", Body: "My new number"})
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: personOf(t, e, "Alice B")}))(t)
	if c := chat(t, e, person); c.DefaultNetwork != "sms" || !slices.Equal(c.NewNetworks, []string{"sms"}) {
		t.Errorf("default = %v, new = %v", c.DefaultNetwork, c.NewNetworks)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.ReplyByLastUsed = true })
	if c := chat(t, e, person); c.DefaultNetwork != "whatsapp" {
		t.Errorf("default = %v", c.DefaultNetwork)
	}
}

func TestReplyByTheNetworkUsedMost(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	changeSettings(t, e, func(s *v1.Settings) { s.ReplyBy = v1.ReplyBy_REPLY_BY_MOST_USED })
	person := e.Receive("whatsapp", "+33600000001", "Sam", "hi")
	other := e.Receive("sms", "+33600000001", "Sam", "hello")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: other}))(t)
	if c := chat(t, e, person); c.DefaultNetwork != "sms" {
		t.Errorf("before the first answer: %v, not the network of the last message", c.DefaultNetwork)
	}
	for _, network := range []string{"whatsapp", "whatsapp", "sms"} {
		Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: network, Body: "x"}))(t)
	}
	if c := chat(t, e, person); c.DefaultNetwork != "whatsapp" {
		t.Errorf("default = %v", c.DefaultNetwork)
	}
	if c := chat(t, e, person, "sms"); c.DefaultNetwork != "sms" {
		t.Errorf("in the filter SMS: %v", c.DefaultNetwork)
	}
}

func TestRepliesOfOthersAreAThread(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "telegram", Title: "Climbing", Members: []*v1.FakeContact{{Address: "@dan", Name: "Dan"}, {Address: "@eve", Name: "Eve"}}}))(t).GroupId
	root, at := receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@dan", GroupId: g, Body: "Who comes?"})
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@eve", GroupId: g, Body: "I do", ReplyTo: at.ExternalId})
	list := func(mine bool) []*v1.GetThreadResponse {
		return Must(e.ListThreads(ctx, &v1.ListThreadsRequest{OnlyMine: mine}))(t).Threads
	}
	if all := list(false); len(all) != 1 || bodies(all[0].Messages) != "Who comes?|I do" || len(list(true)) != 0 {
		t.Errorf("all %v, mine %v", all, list(true))
	}
	team := chatOf(t, e, "Climbing").GetTeamId()
	// Telegram has no threads, so this one comes from the quote.
	if m := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t).Messages; bodies(m) != "Who comes?" || m[0].Thread.GetReplies() != 1 || !m[0].Thread.FromQuotes || m[0].Thread.Mine {
		t.Errorf("chat = %v", m)
	}
	if a := activity(t, e); len(a.Items) != 0 || a.UnreadThreads != 0 {
		t.Errorf("the talk of other people is in the activity: %v", a)
	}
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: "Me too", ReplyTo: root}))(t)
	if len(list(true)) != 1 {
		t.Error("the thread is not mine after my reply")
	}
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@dan", GroupId: g, Body: "@tom_m look", Mentioned: true})
	if a := activity(t, e, v1.ActivityKind_ACTIVITY_KIND_MENTION); len(a.Items) != 1 {
		t.Errorf("mentions = %v", a)
	}
}

// The migration gives the old messages their thread and their activity.
func TestOldMessagesGetThreadsAndActivity(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	_, at := receive(t, e, alice("Dinner?"))
	second := alice("Or lunch?")
	second.ReplyTo = at.ExternalId
	_, at = receive(t, e, second)
	third := alice("Or tea?")
	third.ReplyTo = at.ExternalId
	receive(t, e, third)
	text, err := os.ReadFile("../store/migrations/00006_threads_and_activity.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"UPDATE message SET thread_id = NULL, also_in_chat = false", "DELETE FROM activity", string(text), string(text)} {
		if _, err := e.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if x := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{}))(t).Threads; len(x) != 1 || bodies(x[0].Messages) != "Dinner?|Or lunch?|Or tea?" {
		t.Errorf("threads = %v", x)
	}
	if a := activity(t, e); len(a.Items) != 3 || !a.Items[0].Unread {
		t.Errorf("activity = %v", a)
	}
}

func TestAutoTranslate(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	person := func() string { return personOf(t, e, "Alice") }
	translate := func(id string) (*v1.TranslateMessageResponse, error) {
		return e.TranslateMessage(ctx, &v1.TranslateMessageRequest{MessageId: id, Automatic: true})
	}
	french, _ := receive(t, e, alice("bonjour"))
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	if r := Must(translate(french))(t); r.Body != "" {
		t.Errorf("a translation without the option: %v", r)
	}
	if m := last(t, e, person()); m.TranslateInto != "" {
		t.Errorf("the client asks for %v", m)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.AutoTranslate = true })
	if m := last(t, e, person()); m.Translation != nil || m.TranslateInto != "English" {
		t.Errorf("a translation that nobody asked for: %v", m)
	}
	if r := Must(translate(french))(t); r.Body != "Translation of: bonjour" || r.Language != "English" || r.From != "French" {
		t.Errorf("translation = %v", r)
	}
	if m := last(t, e, person()); m.Translation.GetBody() != "Translation of: bonjour" || m.Translation.From != "French" || m.TranslateInto != "" {
		t.Errorf("stored = %v", m)
	}
	english, _ := receive(t, e, alice("good morning"))
	if r := Must(translate(english))(t); r.Body != "" {
		t.Errorf("a language that the user reads = %v", r)
	}
	if m := last(t, e, person()); m.Translation == nil || m.Translation.Body != "" {
		t.Errorf("stored = %v", m.Translation)
	}
	link, _ := receive(t, e, alice("https://example.com/bonjour"))
	if r := Must(translate(link))(t); r.Body != "" {
		t.Errorf("a link = %v", r)
	}

	// The model gets a message one time only, and no message of a hidden chat.
	setLLM(t, e, "http://127.0.0.1:1", "")
	if r := Must(translate(french))(t); r.Body == "" {
		t.Error("the stored translation is lost")
	}
	new, _ := receive(t, e, alice("bonjour encore"))
	_, err := translate(new)
	wantCode(t, err, connect.CodeUnavailable)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	hide := &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person()}, Flags: &v1.ChatFlags{Hidden: true}}
	Must(e.SetChatFlags(ctx, hide))(t)
	_, err = translate(new)
	wantCode(t, err, connect.CodePermissionDenied)
	token := Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token
	ctx, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", token)
	_, err = e.TranslateMessage(ctx, &v1.TranslateMessageRequest{MessageId: new, Automatic: true})
	wantCode(t, err, connect.CodePermissionDenied)

	// Other languages or an edit make the old translation wrong.
	hide.Flags.Hidden = false
	Must(e.SetChatFlags(ctx, hide))(t)
	changeSettings(t, e, func(s *v1.Settings) { s.Languages = []string{"German", "Italian"} })
	if r := Must(translate(french))(t); r.Language != "German" {
		t.Errorf("translation = %v", r)
	}
}

func TestTranslationLanguages(t *testing.T) {
	t.Parallel()
	e := Start(t)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	id, _ := receive(t, e, alice("bonjour"))
	other, _ := receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000003", FromName: "Bob", Body: "bonjour Bob"})
	alice, bob := personOf(t, e, "Alice"), personOf(t, e, "Bob")
	device := func(language string) context.Context {
		ctx, info := connect.NewClientContext(t.Context())
		info.RequestHeader().Set("Accept-Language", language)
		return ctx
	}
	shown := func(ctx context.Context, person string) *v1.Message {
		m := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person, Limit: 1}))(t).Messages
		return m[len(m)-1]
	}
	choose := func(person, into string) {
		Must(e.SetChatOptions(t.Context(), &v1.SetChatOptionsRequest{
			Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{TranslateInto: into},
		}))(t)
	}
	automatic := func(ctx context.Context, id string) *v1.TranslateMessageResponse {
		return Must(e.TranslateMessage(ctx, &v1.TranslateMessageRequest{MessageId: id, Automatic: true}))(t)
	}

	// One chat has a translation while the option for all the chats is off.
	choose(alice, "German")
	if a, b := shown(t.Context(), alice), shown(t.Context(), bob); a.TranslateInto != "German" || b.TranslateInto != "" {
		t.Errorf("into %q and %q", a.TranslateInto, b.TranslateInto)
	}
	if r := automatic(t.Context(), id); r.Language != "German" || r.Body == "" {
		t.Errorf("translation = %v", r)
	}
	if r := automatic(t.Context(), other); r.Body != "" {
		t.Errorf("the other chat = %v", r)
	}

	// The same as the device, and no translation in one chat.
	changeSettings(t, e, func(s *v1.Settings) { s.AutoTranslate, s.TranslateInto = true, core.DeviceLanguage })
	choose(alice, core.NoTranslation)
	if m := shown(device("it"), alice); m.Translation != nil || m.TranslateInto != "" {
		t.Errorf("a chat without a translation = %v", m)
	}
	for _, x := range [][2]string{{"it-IT,it;q=0.9", "Italian"}, {"es", "Spanish"}} {
		if m := shown(device(x[0]), bob); m.TranslateInto != x[1] {
			t.Errorf("into %q for %s", m.TranslateInto, x[0])
		}
		automatic(device(x[0]), other)
	}
	// The hub keeps both, and the model does not get the message again.
	setLLM(t, e, "http://127.0.0.1:1", "")
	for _, x := range [][2]string{{"it", "Italian"}, {"es", "Spanish"}} {
		if m := shown(device(x[0]), bob); m.Translation.GetLanguage() != x[1] {
			t.Errorf("for %s: %v", x[0], m)
		}
	}
	// A device with an unknown language gets the first language of the user.
	if m := shown(device("sv"), bob); m.TranslateInto != "English" {
		t.Errorf("into %q", m.TranslateInto)
	}
	// The user reads the target language too.
	if m := shown(device("fr"), bob); m.TranslateInto != "French" {
		t.Errorf("into %q", m.TranslateInto)
	}
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	if r := automatic(device("fr"), other); r.Body != "" {
		t.Errorf("from French into French = %v", r)
	}
}

func TestFreeTranslation(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	translate := func(body string, automatic bool) (*v1.TranslateMessageResponse, error) {
		id, _ := receive(t, e, alice(body))
		return e.TranslateMessage(ctx, &v1.TranslateMessageRequest{MessageId: id, Automatic: automatic})
	}
	server := httptest.NewServer(http.HandlerFunc(hub.FakeTranslation))
	t.Cleanup(server.Close)
	e.Translator = server.URL
	e.Restart()
	// The user has a model, and it gets nothing.
	setLLM(t, e, "http://127.0.0.1:1", "")
	changeSettings(t, e, func(s *v1.Settings) { s.AutoTranslate = true })
	if !Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).LocalTranslation {
		t.Error("the client does not know who translates")
	}
	for body, want := range map[string]string{
		"bonjour": "Free translation of: bonjour", "good morning": "", "czesc unknown": "",
	} {
		if r := Must(translate(body, true))(t); r.Body != want || r.Language != "English" {
			t.Errorf("%q = %v", body, r)
		}
	}
	// A later server can know the language.
	if Must(translate("czesc unknown", true))(t); last(t, e, personOf(t, e, "Alice")).Translation != nil {
		t.Error("the hub keeps a translation of an unknown language")
	}
	if r := Must(translate("bonjour", false))(t); r.Body != "Free translation of: bonjour" {
		t.Errorf("translation = %v", r)
	}
	_, err := translate("czesc unknown", false)
	wantCode(t, err, connect.CodeFailedPrecondition)

	server.Close()
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	_, err = translate("bonjour", true)
	wantCode(t, err, connect.CodeUnavailable)
}

func TestTranslateOnDevice(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("a server gets a message at %s", r.URL)
	}))
	t.Cleanup(server.Close)
	e.Translator = server.URL
	e.Restart()
	setLLM(t, e, server.URL, "")
	changeSettings(t, e, func(s *v1.Settings) { s.AutoTranslate, s.TranslateOnDevice = true, true })

	id, _ := receive(t, e, alice("bonjour"))
	for _, automatic := range []bool{true, false} {
		_, err := e.TranslateMessage(ctx, &v1.TranslateMessageRequest{MessageId: id, Automatic: automatic, Language: "English"})
		wantCode(t, err, connect.CodeFailedPrecondition)
	}
	person := personOf(t, e, "Alice")
	into := func(ctx context.Context) string {
		m := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person}))(t).Messages
		return m[len(m)-1].TranslateInto
	}
	if got := into(ctx); got != "English" {
		t.Errorf("the device translates into %q", got)
	}
	recording := alice("")
	recording.Files = []*v1.FakeFile{{Name: "a", MediaType: "audio/ogg", Data: []byte("sound")}}
	receive(t, e, recording)
	if got := into(ctx); got != "English" {
		t.Errorf("the device translates a recording into %q", got)
	}
	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.GetPersonChat, &v1.GetPersonChatRequest{PersonId: person})
	})

	// A hidden chat has no automatic translation, also while it is open.
	open := unlocked(t, e)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if got := into(open); got != "" {
		t.Errorf("the device translates a hidden chat into %q", got)
	}
	setOptions(open, t, e, func(s *v1.Settings) { s.AssistantReadsHidden = true })
	if got := into(open); got != "English" {
		t.Errorf("with the option, the device translates into %q", got)
	}
}
