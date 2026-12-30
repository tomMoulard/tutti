package hub_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// topicModel is an LLM that keeps the last question and gives the answer of the test.
type topicModel struct{ prompt, answer atomic.Value }

func newTopicModel(t *testing.T, e *Env) *topicModel {
	t.Helper()
	m := &topicModel{}
	m.prompt.Store("")
	m.answer.Store("{}")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&in)
		m.prompt.Store(in.Messages[1].Content)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": m.answer.Load()}}}})
	}))
	t.Cleanup(s.Close)
	setLLM(t, e, s.URL, "")
	return m
}

// asked returns the last question, and forgets it.
func (m *topicModel) asked() string { return m.prompt.Swap("").(string) }

func topicsNow(t *testing.T, e *Env, person string) *v1.ListPersonTopicsResponse {
	t.Helper()
	return Must(e.ListPersonTopics(t.Context(), &v1.ListPersonTopicsRequest{PersonId: person}))(t)
}

// topicLine writes the topics of a person as one text.
func topicLine(t *testing.T, e *Env, person string) string {
	t.Helper()
	res := topicsNow(t, e, person)
	var out strings.Builder
	for _, x := range res.Topics {
		fmt.Fprintf(&out, "%s %d %d, ", x.Topic.Name, x.Messages, x.Files)
	}
	return out.String() + fmt.Sprintf("other %d %d", res.OtherMessages, res.OtherFiles)
}

func topicID(t *testing.T, e *Env, person, name string) string {
	t.Helper()
	for _, x := range topicsNow(t, e, person).Topics {
		if x.Topic.Name == name {
			return x.Topic.Id
		}
	}
	t.Fatalf("there is no topic %s", name)
	return ""
}

func sortNow(t *testing.T, e *Env, person string) {
	t.Helper()
	Must(e.SortTopics(t.Context(), &v1.SortTopicsRequest{PersonId: person}))(t)
}

// laterSortNow makes the time of the planned sorts come now, and waits for their end.
func laterSortNow(t *testing.T, e *Env) {
	t.Helper()
	tag, err := e.Pool.Exec(t.Context(), `UPDATE river_job SET state = 'available', scheduled_at = now(), unique_key = NULL,
		args = args || jsonb_build_object('at', (args->>'at')::timestamptz - interval '1 day')
		WHERE kind = 'topic_sort' AND state IN ('scheduled', 'available')`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("%d sorts, %v", tag.RowsAffected(), err)
	}
	e.Eventually("the sort", func() bool { return plannedSorts(t, e) == 0 })
}

func plannedSorts(t *testing.T, e *Env) (n int) {
	t.Helper()
	if err := e.Pool.QueryRow(t.Context(), "SELECT count(*) FROM river_job WHERE kind = 'topic_sort' AND state <> 'completed'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAssistantSortsMessagesByTopic(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	m := newTopicModel(t, e)
	receive(t, e, alice("Is the flat free?"))
	plan := alice("The plan of the flat")
	plan.Files = []*v1.FakeFile{{Name: "plan.pdf", MediaType: "application/pdf", Data: []byte("x")}}
	receive(t, e, plan)
	receive(t, e, alice("Good night"))
	person := personOf(t, e, "Alice")
	if plannedSorts(t, e) != 0 {
		t.Error("the assistant is off, and plans a sort")
	}
	if _, err := e.SortTopics(ctx, &v1.SortTopicsRequest{PersonId: person}); connect.CodeOf(err) != connect.CodeFailedPrecondition || m.asked() != "" {
		t.Errorf("the assistant is off: %v", err)
	}
	if topicsNow(t, e, person).AssistantSorts {
		t.Error("the assistant is off, and sorts")
	}
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	if !topicsNow(t, e, person).AssistantSorts {
		t.Error("the assistant does not sort")
	}

	m.answer.Store(`{"Flat visit": [1, 2]}`)
	sortNow(t, e, person)
	if p := m.asked(); !strings.Contains(p, "#1 [") || !strings.Contains(p, "The plan of the flat [File: plan.pdf]") {
		t.Errorf("question = %s", p)
	}
	if got := topicLine(t, e, person); got != "Flat visit 2 1, other 1 0" {
		t.Errorf("topics = %s", got)
	}
	// The topic is only in this chat.
	if all := Must(e.ListTopics(ctx, &v1.ListTopicsRequest{}))(t).Topics; len(all) != 0 {
		t.Errorf("topics of all the chats = %v", all)
	}
	flat := topicID(t, e, person, "Flat visit")
	chat := func(r *v1.GetPersonChatRequest) *v1.GetPersonChatResponse {
		t.Helper()
		r.PersonId = person
		return Must(e.GetPersonChat(ctx, r))(t)
	}
	if got := chat(&v1.GetPersonChatRequest{TopicId: flat}); bodies(got.Messages) != "Is the flat free?|The plan of the flat" || len(got.Topics) != 1 {
		t.Errorf("chat of the topic = %v", got)
	}
	if got := chat(&v1.GetPersonChatRequest{WithoutTopic: true}); bodies(got.Messages) != "Good night" {
		t.Errorf("chat without the topic = %v", got.Messages)
	}
	// The assistant reads only the messages of the filter.
	Must(e.AnalyzeChat(ctx, &v1.AnalyzeChatRequest{Target: &v1.AnalyzeChatRequest_PersonId{PersonId: person}, WithoutTopic: true}))(t)
	if p := m.asked(); strings.Contains(p, "flat") || !strings.Contains(p, "Good night") {
		t.Errorf("analysis = %s", p)
	}

	// Without a new message, there is no question to the model.
	sortNow(t, e, person)
	if p := m.asked(); p != "" {
		t.Errorf("a second question = %s", p)
	}
	// Some new messages start one sort. An old message can still get a topic.
	receive(t, e, alice("Shall I bring a cake?"))
	receive(t, e, alice("Which floor?"))
	m.answer.Store(`Sure! {"flat visit": [5], "Cake": [3, 4]}`)
	laterSortNow(t, e)
	if p := m.asked(); !strings.Contains(p, `["Flat visit"]`) || !strings.Contains(p, "(Flat visit) [") || !strings.Contains(p, "#3 [") {
		t.Errorf("question = %s", p)
	}
	if got := topicLine(t, e, person); got != "Flat visit 3 1, Cake 2 0, other 0 0" {
		t.Errorf("topics = %s", got)
	}
	// A wrong answer changes nothing, and the messages wait for the next sort.
	receive(t, e, alice("Hello?"))
	m.answer.Store("I cannot do that.")
	if _, err := e.SortTopics(ctx, &v1.SortTopicsRequest{PersonId: person}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("error = %v", err)
	}
	laterSortNow(t, e)
	if m.asked() == "" {
		t.Error("the message does not wait")
	}

	// The user can stop it.
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT, NoTopicSort: true})
	receive(t, e, alice("Anybody?"))
	if plannedSorts(t, e) != 0 || topicsNow(t, e, person).AssistantSorts {
		t.Error("the assistant sorts against the option")
	}
}

func TestSortReadsOnlyWhatTheAssistantCanRead(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	m := newTopicModel(t, e)
	sam := mergedFriend(t, e) // "beer?" by SMS, "contract?" by WhatsApp.
	off := v1.AssistantLevel_ASSISTANT_LEVEL_OFF
	level := func(s *v1.Settings) {
		s.Assistant = &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT}
	}
	changeSettings(t, e, func(s *v1.Settings) {
		level(s)
		s.NetworkRules = map[string]*v1.NetworkRules{"sms": {Assistant: off}}
	})
	sortNow(t, e, sam)
	if p := m.asked(); strings.Contains(p, "beer") || !strings.Contains(p, "contract") {
		t.Errorf("question = %s", p)
	}
	// The rule of a network gives a topic, so the model does not get its messages.
	work := Must(e.CreateTopic(ctx, &v1.CreateTopicRequest{Name: "Work"}))(t).Topic.Id
	Must(e.SetTopicRule(ctx, &v1.SetTopicRuleRequest{PersonId: sam, Network: "sms", TopicId: work}))(t)
	changeSettings(t, e, func(s *v1.Settings) { s.NetworkRules = nil })
	sortNow(t, e, sam)
	if p := m.asked(); p != "" {
		t.Errorf("question = %s", p)
	}

	// The sort of a merged person is a sort of the person that stays.
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "signed?"})
	laterSortNow(t, e)
	if p := m.asked(); !strings.Contains(p, "signed") {
		t.Errorf("question = %s", p)
	}
	setChat := func(l v1.AssistantLevel) {
		t.Helper()
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: sam}, Options: &v1.ChatOptions{Assistant: l}}))(t)
	}
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "secret one"})
	setChat(off) // After the plan of the sort.
	laterSortNow(t, e)
	if p := m.asked(); p != "" {
		t.Errorf("the chat is off: %s", p)
	}
	setChat(v1.AssistantLevel_ASSISTANT_LEVEL_UNSPECIFIED)

	// A hidden chat: the job never reads it, and a request only with the option.
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "secret two"})
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: sam}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	laterSortNow(t, e)
	token := Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token
	opened, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", token)
	sortOpen := func() error {
		_, err := e.SortTopics(opened, &v1.SortTopicsRequest{PersonId: sam})
		return err
	}
	if err := sortOpen(); connect.CodeOf(err) != connect.CodeFailedPrecondition || m.asked() != "" {
		t.Errorf("the hidden chat: %v", err)
	}
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "secret three"})
	if plannedSorts(t, e) != 0 {
		t.Error("a hidden chat plans a sort")
	}
	s := Must(e.GetSettings(opened, &v1.GetSettingsRequest{}))(t).Settings
	s.AssistantReadsHidden = true
	Must(e.UpdateSettings(opened, &v1.UpdateSettingsRequest{Settings: s}))(t)
	if err := sortOpen(); err != nil || !strings.Contains(m.asked(), "secret three") {
		t.Errorf("with the option: %v", err)
	}
}

func TestRenameAndMergeTopics(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	m := newTopicModel(t, e)
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	for _, body := range []string{"a1", "a2", "b1", "b2"} {
		receive(t, e, alice(body))
	}
	receive(t, e, carol("c1"))
	receive(t, e, carol("c2"))
	person, other := personOf(t, e, "Alice"), personOf(t, e, "Carol")
	m.answer.Store(`{"A": [1, 2], "B": [3, 4]}`)
	sortNow(t, e, person)
	sortNow(t, e, other)
	a, b := topicID(t, e, person, "A"), topicID(t, e, person, "B")
	rename := func(id, name string) error {
		_, err := e.RenameTopic(ctx, &v1.RenameTopicRequest{TopicId: id, Name: name})
		return err
	}
	merge := func(from, into string) {
		t.Helper()
		Must(e.MergeTopics(ctx, &v1.MergeTopicsRequest{PersonId: person, TopicId: from, IntoTopicId: into}))(t)
	}
	if err := rename(a, " Flat visit "); err != nil {
		t.Error(err)
	}
	if got := topicLine(t, e, person); got != "B 2 0, Flat visit 2 0, other 0 0" {
		t.Errorf("topics = %s", got)
	}
	if got := topicLine(t, e, other); got != "A 2 0, other 0 0" {
		t.Errorf("topics of the other chat = %s", got)
	}
	work := Must(e.CreateTopic(ctx, &v1.CreateTopicRequest{Name: "Work"}))(t).Topic.Id
	for _, name := range []string{"b", "WORK"} {
		if err := rename(a, name); connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("rename to %s: %v", name, err)
		}
	}
	// A topic for all the chats has one name.
	if err := rename(work, "Job"); err != nil || Must(e.ListTopics(ctx, &v1.ListTopicsRequest{}))(t).Topics[0].Name != "Job" {
		t.Errorf("rename for all: %v", err)
	}

	merge(b, a)
	if got := topicLine(t, e, person); got != "Flat visit 4 0, other 0 0" {
		t.Errorf("after the merge = %s", got)
	}
	if err := rename(b, "x"); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("the merged topic is still here: %v", err)
	}
	// The rule moves too, and the topic of the other chats stays.
	Must(e.SetTopicRule(ctx, &v1.SetTopicRuleRequest{PersonId: person, Network: "whatsapp", TopicId: work}))(t)
	if got := topicLine(t, e, person); got != "Job 4 0, other 0 0" {
		t.Errorf("with a rule = %s", got)
	}
	merge(work, a)
	if got := topicLine(t, e, person); got != "Flat visit 4 0, other 0 0" {
		t.Errorf("after the merge of the rule = %s", got)
	}
	if len(Must(e.ListTopics(ctx, &v1.ListTopicsRequest{}))(t).Topics) != 1 {
		t.Error("the topic of all the chats is gone")
	}
	// Without a topic: the assistant does not give it back.
	merge(a, "")
	m.asked()
	receive(t, e, alice("new"))
	m.answer.Store(`{"A": [1, 2, 3, 4, 5]}`)
	sortNow(t, e, person)
	if p := m.asked(); !strings.Contains(p, "(-) [") {
		t.Errorf("question = %s", p)
	}
	if got := topicLine(t, e, person); got != "other 5 0" {
		t.Errorf("without a topic = %s", got)
	}
	// "Use the rule" gives the message to the assistant again.
	for _, x := range Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person}))(t).Messages[:2] {
		Must(e.SetMessageTopic(ctx, &v1.SetMessageTopicRequest{MessageId: x.Id, UseRule: true}))(t)
	}
	sortNow(t, e, person)
	if got := topicLine(t, e, person); got != "A 3 0, other 2 0" {
		t.Errorf("sorted again = %s", got)
	}

	// The topics of two persons stay after a merge of the persons, and a hidden
	// chat keeps the names of its topics.
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: other}))(t)
	if got := topicLine(t, e, person); got != "A 3 0, A 2 0, other 2 0" {
		t.Errorf("one person = %s", got)
	}
	theirs := topicsNow(t, e, person).Topics[1].Topic.Id
	if err := rename(theirs, "C"); err != nil {
		t.Error(err)
	}
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if err := rename(theirs, "D"); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("rename in a hidden chat: %v", err)
	}
}
