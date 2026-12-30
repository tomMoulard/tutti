package hub_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// digestServer is a model that always gives the same answer. It keeps the last
// prompt and counts the questions.
func digestServer(t *testing.T, e *Env, answer string) (prompt func() string, asked *atomic.Int32) {
	t.Helper()
	var last atomic.Value
	last.Store("")
	asked = &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		last.Store(string(data))
		asked.Add(1)
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, answer)
	}))
	t.Cleanup(server.Close)
	setLLM(t, e, server.URL, "")
	return func() string { return last.Load().(string) }, asked
}

func digest(t *testing.T, e *Env, period v1.DigestPeriod) *v1.GetDigestResponse {
	t.Helper()
	return Must(e.GetDigest(t.Context(), &v1.GetDigestRequest{Period: period}))(t)
}

func permitDrafts(t *testing.T, e *Env) {
	t.Helper()
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
}

// ago moves a message to an earlier day.
func ago(t *testing.T, e *Env, id string, days int) {
	t.Helper()
	if _, err := e.Pool.Exec(t.Context(), "UPDATE message SET sent_at = sent_at - make_interval(days => $2) WHERE id = $1", id, days); err != nil {
		t.Fatal(err)
	}
}

func TestDigest(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	Must(e.SetTimeZone(ctx, &v1.SetTimeZoneRequest{TimeZone: "Europe/Paris"}))(t)
	if d := digest(t, e, 0); !d.NoChats {
		t.Errorf("the assistant is off, and the digest = %v", d)
	}
	permitDrafts(t, e)
	sunday, _ := receive(t, e, alice("Can you call me?"))
	ago(t, e, sunday, 3)
	old, _ := receive(t, e, carol("Did you see it?"))
	ago(t, e, old, 20)
	person, other := personOf(t, e, "Alice"), personOf(t, e, "Carol")
	// Nothing is new today, and the open question of three days ago stays.
	d := digest(t, e, 0)
	if d.NoChats || d.Partial || d.Changed != "" || d.MessageCount != 0 || d.ChatCount != 0 || len(d.Networks) != 0 || len(d.Waiting) != 1 || len(d.Promised) != 0 {
		t.Fatalf("digest = %v", d)
	}
	w := d.Waiting[0]
	if w.Text != "Alice asks: Can you call me?" || !w.Call || w.GetPersonId() != person || w.SenderPersonId != person || w.Title != "Alice" ||
		w.Message.Id != sunday || w.Message.Network != "whatsapp" || w.Due != nil {
		t.Errorf("waiting = %v", w)
	}

	conversation := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Office", Members: []*v1.FakeContact{{Address: "U0CAROL", Name: "Carol"}, {Address: "U0ERIN", Name: "Erin"}}}))(t).GroupId
	fromCarol, _ := receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", GroupId: conversation, Body: "Who can call the bank?"})
	receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0ERIN", GroupId: conversation, Body: "in Office"})
	group := chatOf(t, e, "Office").GetTeamId()
	for _, body := range []string{"I will bring the tape 2027-01-31 18:00", "I will pay 2027-02-01", "I will think"} {
		Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: other, Network: "slack", Body: body}))(t)
	}
	d = digest(t, e, 0)
	if d.Changed != "Fake digest of 6 messages." || d.MessageCount != 5 || d.ChatCount != 2 || strings.Join(d.Networks, ",") != "slack" {
		t.Errorf("digest = %v", d)
	}
	var inGroup *v1.DigestItem
	for _, x := range d.Waiting {
		if x.GetTeamId() != "" {
			inGroup = x
		}
	}
	// A group has no call for everyone, so the answer to it is a draft.
	if len(d.Waiting) != 2 || inGroup == nil || inGroup.GetTeamId() != group || inGroup.Title != "Office" || inGroup.Message.Id != fromCarol || inGroup.SenderPersonId != other || inGroup.Call {
		t.Errorf("waiting = %v", d.Waiting)
	}
	paris := Must(time.LoadLocation("Europe/Paris"))(t)
	if p := d.Promised; len(p) != 3 || p[0].Text != "bring the tape" || p[0].Title != "Carol" || p[0].SenderPersonId != "" || p[0].DueAllDay ||
		p[0].Due.AsTime().In(paris).Format("2006-01-02 15:04") != "2027-01-31 18:00" ||
		!p[1].DueAllDay || p[1].Due.AsTime().In(paris).Format("2006-01-02") != "2027-02-01" || p[2].Due != nil {
		t.Errorf("promised = %v", p)
	}
	if d := digest(t, e, v1.DigestPeriod_DIGEST_PERIOD_WEEK); d.MessageCount != 6 || d.ChatCount != 3 || len(d.Networks) != 2 {
		t.Errorf("the week = %v", d)
	}
	if d := digest(t, e, v1.DigestPeriod_DIGEST_PERIOD_MONTH); d.MessageCount != 7 || len(d.Waiting) != 3 {
		t.Errorf("the month = %v", d)
	}
	_, err := e.GetDigest(ctx, &v1.GetDigestRequest{Period: 9})
	wantCode(t, err, connect.CodeInvalidArgument)
	e.Eventually("the messages of the test leave", func() bool { return len(e.Sent()) == 3 })
}

func TestDigestReadsOnlyWhatTheAssistantCanRead(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	receive(t, e, alice("a lemon"))
	receive(t, e, carol("an orange"))
	secret := e.Receive("telegram", "@dan", "Dan", "a cherry")
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: secret}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	changeSettings(t, e, func(s *v1.Settings) {
		s.Assistant = &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT}
		s.NetworkRules = map[string]*v1.NetworkRules{"slack": {Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}
	})
	prompt, asked := digestServer(t, e, `{"changed": "New fruit."}`)
	reads := func(what string, d *v1.GetDigestResponse, cherry bool, chats int32) {
		t.Helper()
		p := prompt()
		if d.Changed != "New fruit." || d.ChatCount != chats || !strings.Contains(p, "lemon") || strings.Contains(p, "orange") || strings.Contains(p, "cherry") != cherry {
			t.Errorf("%s: %v, prompt %s", what, d, p)
		}
	}
	reads("closed", digest(t, e, 0), false, 1)
	open, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token)
	today := &v1.GetDigestRequest{}
	// An unlock opens the chat for the user, and not for the assistant.
	reads("open without the option", Must(e.GetDigest(open, today))(t), false, 1)
	// The messages are the same, so the model gets no new question.
	if n := asked.Load(); n != 1 {
		t.Errorf("the model got %d questions", n)
	}
	setOptions(open, t, e, func(s *v1.Settings) { s.AssistantReadsHidden = true })
	reads("open", Must(e.GetDigest(open, today))(t), true, 2)
	// The answer about the hidden chat does not stay after the lock.
	reads("closed again", digest(t, e, 0), false, 1)
	if n := asked.Load(); n != 3 {
		t.Errorf("the model got %d questions", n)
	}
	receive(t, e, alice("a pear"))
	reads("a new message", digest(t, e, 0), false, 1)
	if n := asked.Load(); n != 4 {
		t.Errorf("the model got %d questions", n)
	}
	if len(e.Sent()) != 0 {
		t.Errorf("sent %v", e.Sent())
	}
}

func TestDigestIsShort(t *testing.T) {
	t.Parallel()
	e := Start(t)
	permitDrafts(t, e)
	prompt, asked := digestServer(t, e, `{"changed": "Many."}`)
	// Without a message, the model gets no question.
	groupOf(t, e, "Empty", "U0CAROL")
	if _, err := e.Pool.Exec(t.Context(), "UPDATE message SET sent_at = sent_at - interval '40 days'"); err != nil {
		t.Fatal(err)
	}
	if d := digest(t, e, v1.DigestPeriod_DIGEST_PERIOD_MONTH); d.NoChats || d.Changed != "" || asked.Load() != 0 {
		t.Errorf("digest = %v", d)
	}
	for i := range 45 {
		receive(t, e, alice(fmt.Sprintf("n%02d", i)))
	}
	receive(t, e, carol(strings.Repeat("x", 5000)))
	d := digest(t, e, 0)
	if p := prompt(); d.MessageCount != 41 || !d.Partial || strings.Contains(p, "n04") || !strings.Contains(p, "n05") || strings.Count(p, "x") > 1600 {
		t.Errorf("%v from a prompt with %d characters", d, len(p))
	}
}

// One busy chat, or a network that the assistant cannot read, hides no other chat.
func TestDigestReadsEachChatOfThePeriod(t *testing.T) {
	t.Parallel()
	e := Start(t)
	question, _ := receive(t, e, alice("Did you see it?"))
	ago(t, e, question, 3)
	busy, _ := receive(t, e, carol("busy"))
	if _, err := e.Pool.Exec(t.Context(), `INSERT INTO message (id, owner_id, conversation_id, sender_identity_id, body, sent_at)
		SELECT 'busy' || n, owner_id, conversation_id, sender_identity_id, body, sent_at FROM message, generate_series(1, 700) n WHERE id = $1`, busy); err != nil {
		t.Fatal(err)
	}
	for _, slack := range []v1.AssistantLevel{v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT, v1.AssistantLevel_ASSISTANT_LEVEL_OFF} {
		changeSettings(t, e, func(s *v1.Settings) {
			s.Assistant = &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT}
			s.NetworkRules = map[string]*v1.NetworkRules{"slack": {Assistant: slack}}
		})
		setLLM(t, e, e.URL+"/fake/llm/v1", "")
		d := digest(t, e, v1.DigestPeriod_DIGEST_PERIOD_MONTH)
		if len(d.Waiting) != 1 || d.Waiting[0].Message.Id != question {
			t.Errorf("slack at %s: waiting = %v", slack, d.Waiting)
		}
	}
}

func TestDigestTellsAProblemOfTheModel(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, err := e.GetDigest(ctx, &v1.GetDigestRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition) // There is no model.
	receive(t, e, alice("Hello"))
	permitDrafts(t, e)
	_, asked := digestServer(t, e, "I have no time.")
	for range 2 { // A bad answer does not stay.
		_, err = e.GetDigest(ctx, &v1.GetDigestRequest{})
		wantCode(t, err, connect.CodeUnavailable)
	}
	if asked.Load() != 2 {
		t.Errorf("the model got %d questions", asked.Load())
	}
	setLLM(t, e, "http://127.0.0.1:1", "")
	_, err = e.GetDigest(ctx, &v1.GetDigestRequest{})
	wantCode(t, err, connect.CodeUnavailable)
}

// Two groups with the same people are one chat, and the assistant reads both.
func TestAssistantReadsEachGroupOfAChat(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	members := []*v1.FakeContact{{Address: "U0CAROL", Name: "Carol"}, {Address: "U0ERIN", Name: "Erin"}}
	for _, title := range []string{"First", "Second"} {
		id := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: title, Members: members}))(t).GroupId
		receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", GroupId: id, Body: "in " + title})
	}
	permitDrafts(t, e)
	prompt, _ := digestServer(t, e, `{"changed": "New."}`)
	if d := digest(t, e, 0); d.MessageCount != 2 || d.ChatCount != 1 {
		t.Errorf("digest = %v", d)
	}
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "What is new?"}))(t)
	if p := prompt(); !strings.Contains(p, "in First") || !strings.Contains(p, "in Second") {
		t.Errorf("prompt = %s", p)
	}
}
