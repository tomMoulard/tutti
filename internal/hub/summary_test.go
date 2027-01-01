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
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// changeNews changes the options of the notifications. The time zone is fixed,
// because the summaries have a time of the day.
func changeNews(t *testing.T, e *Env, n *v1.NotificationSettings) {
	t.Helper()
	s := Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
	s.Notifications, s.TimeZone = n, "UTC"
	Must(e.UpdateSettings(t.Context(), &v1.UpdateSettingsRequest{Settings: s}))(t)
}

// in returns the minute of the day after some hours.
func in(hours int) int32 {
	now := time.Now().UTC()
	return int32((now.Hour()+hours)%24*60 + now.Minute()) //nolint:gosec // At most 1439.
}

// summaryNow makes the time of the planned summary come now.
func summaryNow(t *testing.T, e *Env) {
	t.Helper()
	tag, err := e.Pool.Exec(t.Context(), `UPDATE river_job SET state = 'available', scheduled_at = now(), unique_key = NULL,
		args = jsonb_build_object('at', (args->>'at')::timestamptz - interval '1 day')
		WHERE kind = 'summary' AND state IN ('scheduled', 'available')`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("%d summaries, %v", tag.RowsAffected(), err)
	}
}

func silent(t *testing.T, e *Env) (n int) {
	t.Helper()
	if err := e.Pool.QueryRow(t.Context(), "SELECT count(*) FROM silent_message").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func mute(t *testing.T, e *Env, name string, f *v1.ChatFlags) {
	t.Helper()
	Must(e.SetChatFlags(t.Context(), &v1.SetChatFlagsRequest{
		Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, name)}, Flags: f,
	}))(t)
}

func TestSummary(t *testing.T) {
	t.Parallel()
	e := Start(t)
	next := notifications(t, e)
	receive(t, e, alice("first"))
	receive(t, e, carol("first"))
	for len(next()) > 0 { // These come at once.
	}
	mute(t, e, "Alice", &v1.ChatFlags{Muted: true})
	mute(t, e, "Carol", &v1.ChatFlags{Muted: true})
	changeNews(t, e, &v1.NotificationSettings{NoSummary: true})
	receive(t, e, alice("nobody asked for a summary"))
	if silent(t, e) != 0 {
		t.Error("a message waits for no summary")
	}

	changeNews(t, e, &v1.NotificationSettings{SummaryMinutes: []int32{in(2), in(5)}})
	receive(t, e, alice("one"))
	receive(t, e, alice("two"))
	receive(t, e, carol("three"))
	e.Eventually("three silent messages", func() bool { return silent(t, e) == 3 })
	summaryNow(t, e)
	e.Eventually("the summary", func() bool { return silent(t, e) == 0 })
	n := next(1)
	if len(n) != 1 || n[0].Notification.Title != "3 quiet messages" || n[0].Notification.Body != "Alice (2), Carol" || !n[0].Notification.Summary {
		t.Fatalf("notifications = %v", n)
	}

	// A pause and new times wait for the next time. Nothing is lost.
	receive(t, e, alice("four"))
	e.Eventually("a silent message", func() bool { return silent(t, e) == 1 })
	changeNews(t, e, &v1.NotificationSettings{SummaryMinutes: []int32{in(3)}})
	summaryNow(t, e)
	planned := func() bool {
		var n int
		err := e.Pool.QueryRow(t.Context(), "SELECT count(*) FROM river_job WHERE kind = 'summary' AND state = 'scheduled'").Scan(&n)
		return err == nil && n == 1
	}
	e.Eventually("a new time", planned)
	if len(next()) != 0 || silent(t, e) != 1 {
		t.Error("the summary came at the old time")
	}

	// A hidden chat is not in a summary.
	Must(e.SetPassphrase(t.Context(), &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	mute(t, e, "Alice", &v1.ChatFlags{Muted: true, Hidden: true})
	summaryNow(t, e)
	e.Eventually("no silent message", func() bool { return silent(t, e) == 0 })
	if n := next(); len(n) != 0 {
		t.Errorf("a hidden chat is in %v", n)
	}
}

func TestSummaryOfANewUser(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, alice("first"))
	mute(t, e, "Alice", &v1.ChatFlags{Muted: true})
	receive(t, e, alice("for 8:00 or 18:00"))
	e.Eventually("a silent message", func() bool { return silent(t, e) == 1 })
	var at time.Time
	if err := e.Pool.QueryRow(t.Context(), "SELECT (args->>'at')::timestamptz FROM river_job WHERE kind = 'summary'").Scan(&at); err != nil {
		t.Fatal(err)
	}
	if hour := at.Local().Hour(); hour != 8 && hour != 18 {
		t.Errorf("the summary comes at %s", at)
	}
}

// A user from before the update has no summary and no buttons, unless they chose some.
func TestTheUpdateKeepsTheNotifications(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	news := func() *v1.NotificationSettings {
		return Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings.Notifications
	}
	setOptions(ctx, t, e, func(s *v1.Settings) { s.Notifications = nil })
	Must(e.SaveProfile(ctx, &v1.SaveProfileRequest{Profile: &v1.Profile{Name: "Old"}}))(t)
	migrateAgain(t, e, "new_starts")
	if n := news(); !n.GetNoSummary() || !n.GetNoButtons() || !n.GetSummaryByNames() {
		t.Errorf("a user who chose nothing: %v", n)
	}
	for _, table := range []string{"settings", "settings_version", "profile"} {
		if count(t, e, "SELECT count(*) FROM "+table+" WHERE NOT options @> '{\"notifications\": {\"noSummary\": true}}'") > 0 {
			t.Errorf("the table %s has the new start", table)
		}
	}

	button := v1.BannerButton_BANNER_BUTTON_READ
	old := &v1.NotificationSettings{
		SummaryMinutes: []int32{600}, SummaryByAssistant: true, Buttons: []v1.BannerButton{button},
		Ways: map[string]*v1.NotifyWay{"workflow": {Banner: true}},
	}
	changeNews(t, e, old)
	migrateAgain(t, e, "new_starts")
	n := news()
	if n.NoSummary || n.NoButtons || n.SummaryByNames || !slices.Equal(n.SummaryMinutes, []int32{600}) || !slices.Equal(n.Buttons, []v1.BannerButton{button}) {
		t.Errorf("a user with choices: %v", n)
	}
	if !n.Ways["workflow"].GetBadge() {
		t.Error("the badge does not count a failed workflow")
	}
	old.Ways["workflow"].Banner = false
	changeNews(t, e, old)
	migrateAgain(t, e, "new_starts")
	if w := news().Ways["workflow"]; w.Badge == nil || *w.Badge {
		t.Errorf("a user who wants nothing of a failed workflow: %v", w)
	}
}

func TestSummaryByTheAssistant(t *testing.T) {
	t.Parallel()
	e := Start(t)
	var prompt atomic.Value
	prompt.Store("")
	broken := atomic.Bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(data)
		prompt.Store(string(data))
		if broken.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Alice asks for a lemon."}}]}`))
	}))
	defer server.Close()
	next := notifications(t, e)
	receive(t, e, alice("first"))
	receive(t, e, carol("first"))
	for len(next()) > 0 {
	}
	mute(t, e, "Alice", &v1.ChatFlags{Muted: true})
	mute(t, e, "Carol", &v1.ChatFlags{Muted: true})
	setLLM(t, e, server.URL, "")
	news := &v1.NotificationSettings{SummaryMinutes: []int32{in(2)}}
	changeNews(t, e, news)
	summary := func() string {
		t.Helper()
		receive(t, e, alice("bring a lemon"))
		receive(t, e, carol("the code is orange"))
		e.Eventually("two silent messages", func() bool { return silent(t, e) == 2 })
		summaryNow(t, e)
		e.Eventually("the summary", func() bool { return silent(t, e) == 0 })
		n := next(1)
		if len(n) != 1 {
			t.Fatalf("notifications = %v", n)
		}
		return n[0].Notification.Body
	}
	if got := summary(); got != "Alice, Carol" || prompt.Load() != "" {
		t.Errorf("the assistant is off, and wrote %q", got)
	}

	s := Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
	s.Assistant = &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT}
	s.NetworkRules = map[string]*v1.NetworkRules{"slack": {Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}
	Must(e.UpdateSettings(t.Context(), &v1.UpdateSettingsRequest{Settings: s}))(t)
	if got := summary(); got != "Alice asks for a lemon.\nAlso: Carol" {
		t.Errorf("summary = %q", got)
	}
	if p := prompt.Load().(string); !strings.Contains(p, "lemon") || strings.Contains(p, "orange") {
		t.Errorf("prompt = %s", p)
	}
	broken.Store(true)
	if got := summary(); got != "Alice, Carol" {
		t.Errorf("without the model: %q", got)
	}
	broken.Store(false)
	prompt.Store("")
	news.SummaryByNames = true
	changeNews(t, e, news)
	if got := summary(); got != "Alice, Carol" || prompt.Load() != "" {
		t.Errorf("the user wants names, and got %q", got)
	}
}

func TestWaysOnAPhone(t *testing.T) {
	t.Parallel()
	e := Start(t)
	no := false
	next := notifications(t, e)
	changeNews(t, e, &v1.NotificationSettings{Ways: map[string]*v1.NotifyWay{"person": {Phone: &no, Watch: &no, Banner: true}}})
	receive(t, e, alice("hello"))
	n := next(1)
	if len(n) != 1 || n[0].Notification.Phone || n[0].Notification.Watch || !n[0].Notification.Banner || n[0].Notification.Network == "" {
		t.Errorf("notifications = %v", n)
	}
	// The words from before the rules still work, and the hub moves them.
	changeNews(t, e, &v1.NotificationSettings{Words: []string{"urgent"}})
	s := Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings.Notifications
	if len(s.Words) != 0 || len(s.WordRules) != 1 || s.WordRules[0].Words[0] != "urgent" {
		t.Errorf("settings = %v", s)
	}
	for name, n := range map[string]*v1.NotificationSettings{
		"an empty word":   {WordRules: []*v1.WordRule{{Words: []string{" "}}}},
		"a wrong network": {WordRules: []*v1.WordRule{{Words: []string{"a"}, Networks: []string{"pigeon"}}}},
		"a wrong end":     {WordRules: []*v1.WordRule{{Words: []string{"a"}, Until: &timestamppb.Timestamp{Seconds: -1 << 60}}}},
		"a wrong time":    {SummaryMinutes: []int32{24 * 60}},
		"many summaries":  {SummaryMinutes: make([]int32, 7)},
		"a wrong button":  {Buttons: []v1.BannerButton{0}},
		"a wrong sound":   {Sound: 99},
	} {
		s := Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
		s.Notifications = n
		_, err := e.UpdateSettings(t.Context(), &v1.UpdateSettingsRequest{Settings: s})
		t.Run(name, func(t *testing.T) { wantCode(t, err, connect.CodeInvalidArgument) })
	}
}

func TestDotOfTheActivity(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, alice("hello"))
	list := func() *v1.ListActivityResponse {
		return Must(e.ListActivity(t.Context(), &v1.ListActivityRequest{}))(t)
	}
	if l := list(); l.Dot != 1 || l.Unread != 1 {
		t.Errorf("dot %d, unread %d", l.Dot, l.Unread)
	}
	Must(e.MarkActivityRead(t.Context(), &v1.MarkActivityReadRequest{OnlyDot: true}))(t)
	if l := list(); l.Dot != 0 || l.Unread != 1 {
		t.Errorf("after a look: dot %d, unread %d", l.Dot, l.Unread)
	}
	s := Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
	s.ActivityDotByLine = true
	Must(e.UpdateSettings(t.Context(), &v1.UpdateSettingsRequest{Settings: s}))(t)
	if l := list(); l.Dot != 1 {
		t.Errorf("by line: dot %d", l.Dot)
	}
	s.ActivityHidden = []v1.ActivityKind{99}
	_, err := e.UpdateSettings(t.Context(), &v1.UpdateSettingsRequest{Settings: s})
	wantCode(t, err, connect.CodeInvalidArgument)
	s.ActivityHidden = []v1.ActivityKind{v1.ActivityKind_ACTIVITY_KIND_MESSAGE}
	Must(e.UpdateSettings(t.Context(), &v1.UpdateSettingsRequest{Settings: s}))(t)
	if l := list(); l.Dot != 0 || l.Unread != 0 || len(l.Items) != 0 {
		t.Errorf("the activity shows %v", l)
	}
}

func TestDotStaysUntilAnAnswer(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	changeSettings(t, e, func(s *v1.Settings) { s.ActivityDotByAnswer = true })
	sam := e.Receive("whatsapp", "+33600000001", "Sam", "hi")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "whatsapp", Body: "hi"}))(t)
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: sam, MergePersonId: e.Receive("sms", "+33600000001", "Sam", "are you there?")}))(t)
	dot := func() int32 { return Must(e.ListActivity(ctx, &v1.ListActivityRequest{}))(t).Dot }
	Must(e.MarkActivityRead(ctx, &v1.MarkActivityReadRequest{}))(t)
	if n := dot(); n != 1 {
		t.Errorf("after a look: %d", n)
	}
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "whatsapp", Body: "yes"}))(t)
	if n := dot(); n != 0 {
		t.Errorf("after an answer on another network: %d", n)
	}
	e.Receive("sms", "+33600000001", "Sam", "good")
	if n := dot(); n != 1 {
		t.Errorf("after the next message: %d", n)
	}
}

func TestFailedWorkflowTells(t *testing.T) {
	t.Parallel()
	e := Start(t)
	next := notifications(t, e)
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	for len(next()) > 0 {
	}
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	setLLM(t, e, server.URL, "")
	w := Must(e.SaveWorkflow(t.Context(), &v1.SaveWorkflowRequest{Workflow: workflow(bob, false, "say hi")}))(t).Workflow
	Must(e.RunWorkflow(t.Context(), &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t)
	n := next(1)
	if len(n) != 1 || n[0].Notification.Title != "Check in failed" || !n[0].Notification.Banner || n[0].Notification.Phone || n[0].PersonId != bob {
		t.Errorf("notifications = %v", n)
	}
}
