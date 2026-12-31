package hub_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func deleteMessage(t *testing.T, e *Env, id string, forEveryone bool) *v1.DeleteMessageResponse {
	t.Helper()
	return Must(e.DeleteMessage(t.Context(), &v1.DeleteMessageRequest{MessageId: id, ForEveryone: forEveryone}))(t)
}

// ended waits for the end of the wait of a deletion.
func ended(t *testing.T, e *Env, id string) {
	t.Helper()
	e.Eventually("the end of the deletion", func() bool {
		return count(t, e, "SELECT count(*) FROM message WHERE id = $1 AND delete_due IS NOT NULL", id) == 0
	})
}

// takeBack deletes a message as its author does.
func takeBack(t *testing.T, e *Env, network string, at *v1.ReceiveResponse) {
	t.Helper()
	event := connector.MessageDeleted{ConversationID: at.ConversationId, ExternalID: at.ExternalId, At: time.Now()}
	if err := e.Hub.Ingest(t.Context(), network, event); err != nil {
		t.Fatal(err)
	}
}

func keepDeleted(t *testing.T, e *Env, person string, on *bool) {
	t.Helper()
	Must(e.SetChatOptions(t.Context(), &v1.SetChatOptionsRequest{
		Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{KeepDeleted: on},
	}))(t)
}

func TestDeleteForEveryone(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	id, at := receive(t, e, alice("when?"))
	person := personOf(t, e, "Alice")
	file, _ := upload(t, e, "a.txt", "a")
	m := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "at nine", ReplyTo: id, AttachmentIds: []string{file}})
	answer := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "or ten", ReplyTo: m.Id})
	if c := m.Copies; len(c) != 1 || !c[0].CanDelete || c[0].LimitSeconds != 48*3600 || strings.Join(c[0].People, "") != "Alice" {
		t.Errorf("copies = %v", c)
	}

	// Nothing leaves before the end of the wait, but nobody sees the text.
	until := deleteMessage(t, e, m.Id, true).UndoUntil
	if until == nil || len(signals(t, e)) != 0 {
		t.Errorf("undo until %v, signals = %v", until, signals(t, e))
	}
	if m := byID(t, e, m.Id); !m.Deleted || !m.DeletedByMe || m.Body != "" || len(m.Attachments) != 0 || m.CanEdit || m.CanDeleteForEveryone {
		t.Errorf("message = %v", m)
	}
	if _, status, _ := download(t, e, file, ""); status == http.StatusOK {
		t.Error("the file of a deleted message has an address")
	}
	if q := byID(t, e, answer.Id).ReplyTo; !q.Deleted || q.Body != "" {
		t.Errorf("question = %v", q)
	}
	_, err := e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: m.Id})
	wantCode(t, err, connect.CodeFailedPrecondition)

	ended(t, e, m.Id)
	if got := strings.Join(signals(t, e), "|"); got != "whatsapp delete "+at.ConversationId {
		t.Errorf("signals = %s", got)
	}
	if n := count(t, e, "SELECT count(*) FROM attachment WHERE id = $1", file) + count(t, e, "SELECT count(*) FROM blob") + count(t, e, "SELECT count(*) FROM message WHERE body = 'at nine'"); n != 0 {
		t.Errorf("%d parts of the message are still in the database", n)
	}
	_, err = e.UndoDelete(ctx, &v1.UndoDeleteRequest{MessageId: m.Id})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// The empty message can go too.
	if r := deleteMessage(t, e, m.Id, false); r.UndoUntil != nil {
		t.Errorf("undo of an empty message = %v", r)
	}
	if got := bodies(Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: id}))(t).Messages); got != "when?|or ten" {
		t.Errorf("messages = %s", got)
	}

	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp", SendDelay: durationpb.New(time.Minute)}))(t)
	leaves := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "slow"}))(t).MessageId
	_, err = e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: leaves})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestUndoADeletion(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	person := e.Receive("whatsapp", "+33600000002", "Alice", "when?")
	m := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "at nine"})
	for _, everyone := range []bool{true, false} {
		deleteMessage(t, e, m.Id, everyone)
		Must(e.UndoDelete(ctx, &v1.UndoDeleteRequest{MessageId: m.Id}))(t)
		if got := bodies(chat(t, e, person).Messages); got != "when?|at nine" {
			t.Errorf("for everyone %v: messages = %s", everyone, got)
		}
	}
	if err := e.Hub.DeleteDue(ctx); err != nil || len(signals(t, e)) != 0 {
		t.Errorf("signals = %v, %v", signals(t, e), err)
	}
}

// The author deletes the message while the user waits, so an undo is too late.
func TestTheAuthorDeletesDuringTheWait(t *testing.T) {
	t.Parallel()
	e := Start(t)
	id, at := receive(t, e, alice("secret"))
	deleteMessage(t, e, id, false)
	takeBack(t, e, "whatsapp", at)
	_, err := e.UndoDelete(t.Context(), &v1.UndoDeleteRequest{MessageId: id})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if n := count(t, e, "SELECT count(*) FROM message WHERE body = 'secret'"); n != 0 {
		t.Error("the text is still in the database")
	}
}

func TestANetworkRefusesADeletion(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	person := e.Receive("whatsapp", "+33600000002", "Alice", "when?")
	sent := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "at nine"})
	// The user wrote this one on the phone, so it has no delivery.
	peer := &connector.Contact{Address: "+33600000002"}
	if err := e.Hub.Ingest(ctx, "whatsapp", connector.MessageReceived{Conversation: connector.Conversation{ID: aliceChat, Peer: peer}, ExternalID: "phone", Body: "or ten", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{sent.Id, last(t, e, person).Id} {
		breaks(t, e, "whatsapp", "no network")
		deleteMessage(t, e, id, true)
		ended(t, e, id)
		m := byID(t, e, id)
		if m.Deleted || m.Body == "" || !m.CanDeleteForEveryone || len(m.Copies) != 1 || m.Copies[0].Error != "WhatsApp refused: no network" || strings.Join(m.Copies[0].People, "") != "Alice" {
			t.Errorf("message = %v", m)
		}
		breaks(t, e, "whatsapp", "")
		deleteMessage(t, e, id, true)
		ended(t, e, id)
		if m := byID(t, e, id); !m.Deleted || !m.Copies[0].Deleted || m.Copies[0].Error != "" {
			t.Errorf("after the second try = %v", m)
		}
	}
	if err := e.Hub.Ingest(ctx, "whatsapp", connector.MessageDeleted{ConversationID: "nowhere", ExternalID: "x"}); err != nil {
		t.Error(err)
	}
}

// An email stays with its reader. The networks of a team have different rules, and the
// second try goes only to the ones that still have the message.
func TestDeleteInATeamOfManyNetworks(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	members := []*v1.TeamMemberInput{
		{PersonId: e.Receive("whatsapp", "+33600000002", "Alice", "a")},
		{PersonId: e.Receive("slack", "U0CAROL", "Carol", "c")},
		{PersonId: e.Receive("email", "ann@example.com", "Ann", "e")},
	}
	team := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Trip", Members: members, AcceptRelay: true}))(t).Team
	e.Eventually("notices", func() bool { return len(e.Sent()) == 3 })
	m := left(t, e, Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "at nine"}))(t).MessageId)
	state := func() string {
		var out []string
		for _, c := range byID(t, e, m.Id).Copies {
			out = append(out, fmt.Sprintf("%s %s %d deleted=%v can=%v %s", c.Network, strings.Join(c.People, "+"), c.LimitSeconds, c.Deleted, c.CanDelete, c.Error))
		}
		slices.Sort(out)
		return strings.Join(out, "\n")
	}
	if got := state(); got != "email Ann 0 deleted=false can=false \nslack Carol -1 deleted=false can=true \nwhatsapp Alice 172800 deleted=false can=true " {
		t.Errorf("before:\n%s", got)
	}
	breaks(t, e, "slack", "no network")
	deleteMessage(t, e, m.Id, true)
	ended(t, e, m.Id)
	if got := state(); byID(t, e, m.Id).Body != "at nine" || got != "email Ann 0 deleted=false can=false \nslack Carol -1 deleted=false can=true Slack refused: no network\nwhatsapp Alice 172800 deleted=true can=false " {
		t.Errorf("after the refusal:\n%s", got)
	}
	breaks(t, e, "slack", "")
	deleteMessage(t, e, m.Id, true)
	ended(t, e, m.Id)
	if got := state(); !byID(t, e, m.Id).Deleted || got != "email Ann 0 deleted=false can=false \nslack Carol -1 deleted=true can=false \nwhatsapp Alice 172800 deleted=true can=false " {
		t.Errorf("after the second try:\n%s", got)
	}
	if got := slices.Sorted(slices.Values(signals(t, e))); len(got) != 2 || !strings.HasPrefix(got[0], "slack delete") || !strings.HasPrefix(got[1], "whatsapp delete") {
		t.Errorf("signals = %v", got)
	}
}

// A network that cannot answer still has the message, so the message stays.
func TestTheNetworkDisconnectsDuringTheWait(t *testing.T) {
	t.Parallel()
	e := Start(t)
	person := e.Receive("whatsapp", "+33600000002", "Alice", "when?")
	m := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "at nine"})
	deleteMessage(t, e, m.Id, true)
	e.Hub.Unlink("whatsapp")
	ended(t, e, m.Id)
	m = byID(t, e, m.Id)
	if c := m.Copies[0]; m.Deleted || m.Body != "at nine" || c.Deleted || c.CanDelete || !c.NotConnected || !strings.HasPrefix(c.Error, "WhatsApp is not connected") {
		t.Errorf("message = %v", m)
	}
}

// Slack answers too late, so its event tells that the last copy is gone.
func TestTheLastNetworkDeletesAMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	members := []*v1.TeamMemberInput{
		{PersonId: e.Receive("whatsapp", "+33600000002", "Alice", "a")},
		{PersonId: e.Receive("slack", "U0CAROL", "Carol", "c")},
	}
	team := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Trip", Members: members, AcceptRelay: true}))(t).Team
	e.Eventually("notices", func() bool { return len(e.Sent()) == 2 })
	m := left(t, e, Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "at nine"}))(t).MessageId)
	breaks(t, e, "slack", "no network")
	deleteMessage(t, e, m.Id, true)
	ended(t, e, m.Id)
	if m := byID(t, e, m.Id); m.Deleted {
		t.Errorf("after the refusal = %v", m)
	}
	at := &v1.ReceiveResponse{}
	if err := e.Pool.QueryRow(ctx, `SELECT c.external_id, d.external_id FROM delivery d JOIN conversation c ON c.id = d.conversation_id
		WHERE d.message_id = $1 AND c.network = 'slack'`, m.Id).Scan(&at.ConversationId, &at.ExternalId); err != nil {
		t.Fatal(err)
	}
	takeBack(t, e, "slack", at)
	if m := byID(t, e, m.Id); !m.Deleted || m.Body != "" {
		t.Errorf("after the event of Slack = %v", m)
	}
}

func TestDeleteTooLateForTheNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	person := e.Receive("whatsapp", "+33600000002", "Alice", "when?")
	m := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "at nine"})
	if _, err := e.Pool.Exec(t.Context(), "UPDATE message SET sent_at = now() - interval '49 hours' WHERE id = $1", m.Id); err != nil {
		t.Fatal(err)
	}
	_, err := e.DeleteMessage(t.Context(), &v1.DeleteMessageRequest{MessageId: m.Id, ForEveryone: true})
	wantCode(t, err, connect.CodeFailedPrecondition)
	deleteMessage(t, e, m.Id, false)
	ended(t, e, m.Id)
	if got := bodies(chat(t, e, person).Messages); got != "when?" || len(signals(t, e)) != 0 {
		t.Errorf("messages = %s, signals = %v", got, signals(t, e))
	}
}

// The network of this question has no replies, so the answer has its text.
func TestTheAuthorDeletesAMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	id, at := receive(t, e, &v1.ReceiveRequest{
		Network: "sms", FromAddress: "+33600000003", FromName: "Bob", Body: "the secret", Files: []*v1.FakeFile{{Name: "secret.txt", MediaType: "text/plain", Data: []byte("x")}},
	})
	person := personOf(t, e, "Bob")
	file := byID(t, e, id).Attachments[0].Id
	download(t, e, file, "")
	answer := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "sms", Body: "I see", ReplyTo: id})
	if _, err := e.Pool.Exec(ctx, "UPDATE attachment SET transcript = 'secret words' WHERE id = $1", file); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pool.Exec(ctx, "INSERT INTO message_translation (message_id, owner_id, languages, source, body) SELECT id, owner_id, 'fr', '', 'le secret' FROM message WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, "SELECT count(*) FROM delivery WHERE body LIKE '%the secret%'"); n != 1 {
		t.Fatalf("%d answers with the question", n)
	}

	takeBack(t, e, "sms", at)
	m := byID(t, e, id)
	if !m.Deleted || m.DeletedByMe || m.AuthorDeleted || m.SenderName != "Bob" || m.Body != "" || len(m.Attachments) != 0 {
		t.Errorf("message = %v", m)
	}
	if q := byID(t, e, answer.Id); !q.ReplyTo.Deleted || q.ReplyTo.Body != "" || q.Body != "I see" {
		t.Errorf("answer = %v", q)
	}
	if got := Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: "secret"}))(t).Messages; len(got) != 0 {
		t.Errorf("search = %v", got)
	}
	for table, where := range map[string]string{"attachment": "", "blob": "", "message_translation": "", "delivery": "WHERE body LIKE '%secret%'"} {
		if n := count(t, e, "SELECT count(*) FROM "+table+" "+where); n != 0 {
			t.Errorf("%s still has %d parts of the message", table, n)
		}
	}
}

func TestKeepAMessageThatItsAuthorDeletes(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	before, beforeAt := receive(t, e, alice("before"))
	person := personOf(t, e, "Alice")
	takeBack(t, e, "whatsapp", beforeAt)
	yes, no := true, false
	changeSettings(t, e, func(s *v1.Settings) { s.KeepDeleted = true })

	r := alice("the plan")
	r.Files = []*v1.FakeFile{{Name: "plan.txt", MediaType: "text/plain", Data: []byte("the words of the file")}}
	id, at := receive(t, e, r)
	download(t, e, byID(t, e, id).Attachments[0].Id, "") // Tutti has the file only after somebody opened it.
	answer := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "good", ReplyTo: id})
	takeBack(t, e, "whatsapp", at)
	takeBack(t, e, "whatsapp", at) // A network can tell it again.
	m := byID(t, e, id)
	if m.Deleted || !m.AuthorDeleted || m.Body != "the plan" || len(m.Attachments) != 1 {
		t.Fatalf("message = %v", m)
	}
	if text, status, _ := download(t, e, m.Attachments[0].Id, ""); status != http.StatusOK || text != "the words of the file" {
		t.Errorf("file = %d %q", status, text)
	}
	if q := byID(t, e, answer.Id).ReplyTo; !q.Deleted || q.Body != "" {
		t.Errorf("question = %v", q)
	}
	if m := byID(t, e, before); !m.Deleted {
		t.Errorf("a message from before the option = %v", m)
	}

	// A forward asks first, and the author does not learn that it is here.
	forward := func(sure bool) error {
		_, err := e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: id, AuthorDeleted: sure, Targets: []*v1.ForwardTarget{{PersonId: person, Network: "whatsapp"}}})
		return err
	}
	wantCode(t, forward(false), connect.CodeFailedPrecondition)
	if err := forward(true); err != nil {
		t.Error(err)
	}
	_, err := e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: id, Emoji: "👍"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "why?", ReplyTo: id}))(t)

	// The value of the chat wins.
	keepDeleted(t, e, person, &no)
	id, at = receive(t, e, alice("goes"))
	takeBack(t, e, "whatsapp", at)
	if m := byID(t, e, id); !m.Deleted {
		t.Errorf("message = %v", m)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.KeepDeleted = false })
	keepDeleted(t, e, person, &yes)
	id, at = receive(t, e, alice("stays"))
	takeBack(t, e, "whatsapp", at)
	if m := byID(t, e, id); !m.AuthorDeleted {
		t.Errorf("message = %v", m)
	}

	// The user can still delete it, and the line of the author stays.
	deleteMessage(t, e, id, false)
	ended(t, e, id)
	if m := byID(t, e, id); !m.Deleted || m.DeletedByMe || m.AuthorDeleted {
		t.Errorf("message = %v", m)
	}
	if n := count(t, e, "SELECT count(*) FROM message WHERE body = 'stays'"); n != 0 {
		t.Error("the text is still in the database")
	}
}

// A picture for one time and a message with a timer never stay because of the option.
func TestOtherRulesWinOverKeepDeleted(t *testing.T) {
	t.Parallel()
	e := Start(t)
	changeSettings(t, e, func(s *v1.Settings) { s.KeepDeleted = true })
	for name, r := range map[string]*v1.ReceiveRequest{
		"once": oncePicture("the secret picture"), "timer": timed("whatsapp", "soon gone", 3600),
	} {
		id, at := receive(t, e, r)
		takeBack(t, e, r.Network, at)
		if m := byID(t, e, id); !m.Deleted || m.AuthorDeleted {
			t.Errorf("%s = %v", name, m)
		}
	}
}

// A message that Tutti keeps goes with the old messages.
func TestKeepMessagesWinsOverKeepDeleted(t *testing.T) {
	t.Parallel()
	e := Start(t)
	changeSettings(t, e, func(s *v1.Settings) { s.KeepDeleted, s.KeepDays = true, 30 })
	id, at := receive(t, e, alice("old"))
	takeBack(t, e, "whatsapp", at)
	ago(t, e, id, 31)
	if err := e.Hub.DeleteOld(t.Context()); err != nil {
		t.Fatal(err)
	}
	gone(t, e, id)
}

func TestNoModelReadsWhatItsAuthorDeleted(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	var prompts []string
	script(t, e, func(system, prompt string) string {
		prompts = append(prompts, system+prompt)
		return "Yes"
	})
	changeSettings(t, e, func(s *v1.Settings) { s.KeepDeleted = true })
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	hi := workflow(person, false, "say hi")
	hi.Network = "whatsapp"
	w := allDay(t, e, hi, &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_NO_ANSWER, NoAnswerAfter: durationpb.New(time.Hour), About: "lunch"})
	r := alice("cherry")
	r.Files = []*v1.FakeFile{{Name: "cherry.txt", MediaType: "text/plain", Data: []byte("cherry")}}
	id, at := receive(t, e, r)
	download(t, e, byID(t, e, id).Attachments[0].Id, "")
	takeBack(t, e, "whatsapp", at)

	Must(e.AnalyzeChat(ctx, &v1.AnalyzeChatRequest{Target: &v1.AnalyzeChatRequest_PersonId{PersonId: person}}))(t)
	_, err := e.TranslateMessage(ctx, &v1.TranslateMessageRequest{MessageId: id, Language: "fr"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.AskAboutFile(ctx, &v1.AskAboutFileRequest{Files: []*v1.FileToRead{{FileId: byID(t, e, id).Attachments[0].Id}}, Question: "What is it?"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if err := e.Hub.WorkTrigger(ctx, w.Id, id); err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 1 || strings.Contains(prompts[0], "cherry") {
		t.Errorf("the model got %q", prompts)
	}
}

// A merge never deletes a message that one of the chats keeps.
func TestKeepDeletedAfterAMerge(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	kept := e.Receive("whatsapp", "+33600000002", "Alice", "one")
	moved := e.Receive("slack", "U0ALICE", "Alice at work", "two")
	yes, no := true, false
	keepDeleted(t, e, kept, &no)
	keepDeleted(t, e, moved, &yes)
	keeps := func(person string) bool { return Must(e.Hub.ChatOptions(ctx, person))(t).GetKeepDeleted() }
	merge := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: moved}))(t).MergeId
	if !keeps(kept) {
		t.Error("the merged chat does not keep the messages")
	}
	Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: merge}))(t)
	if !keeps(moved) {
		t.Error("the separate chat does not keep the messages")
	}
}
