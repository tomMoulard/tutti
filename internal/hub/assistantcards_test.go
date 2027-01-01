package hub_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func startAssistant(t *testing.T) *Env {
	t.Helper()
	e := Start(t)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	return e
}

func lastSaid(t *testing.T, e *Env) *v1.AssistantMessage {
	t.Helper()
	list := Must(e.ListAssistantMessages(t.Context(), &v1.ListAssistantMessagesRequest{}))(t).Messages
	return list[len(list)-1]
}

func askFor(t *testing.T, e *Env, r *v1.AskAssistantRequest) *v1.AssistantMessage {
	t.Helper()
	Must(e.AskAssistant(t.Context(), r))(t)
	return lastSaid(t, e)
}

// decision sends all the messages of a batch.
func decision(m *v1.AssistantMessage) *v1.DecideBatchRequest {
	return &v1.DecideBatchRequest{AssistantMessageId: m.Id, State: v1.BatchState_BATCH_STATE_SENT, Messages: m.Batch.Messages}
}

func sendBatch(t *testing.T, e *Env, m *v1.AssistantMessage) {
	t.Helper()
	Must(e.DecideBatch(t.Context(), decision(m)))(t)
}

func retryOf(m *v1.AssistantMessage, x *v1.BatchMessage) *v1.RetryBatchMessageRequest {
	return &v1.RetryBatchMessageRequest{AssistantMessageId: m.Id, BatchMessageId: x.Id}
}

// batchOn returns the message of the last batch on a network.
func batchOn(t *testing.T, e *Env, network string) *v1.BatchMessage {
	t.Helper()
	for _, x := range lastSaid(t, e).Batch.GetMessages() {
		if x.Network == network {
			return x
		}
	}
	t.Fatalf("no message on %s", network)
	return nil
}

func runSQL(t *testing.T, e *Env, sql string, args ...any) {
	t.Helper()
	if _, err := e.Pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// promptOf returns what the model reads for a question.
func promptOf(t *testing.T, e *Env, r *v1.AskAssistantRequest) (prompt string) {
	t.Helper()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		prompt = string(data)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Yes."}}]}`))
	}))
	defer model.Close()
	setLLM(t, e, model.URL, "")
	askFor(t, e, r)
	return prompt
}

func read(t *testing.T, e *Env, person string) {
	t.Helper()
	Must(e.MarkRead(t.Context(), &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: person}, LastMessageId: last(t, e, person).Id}))(t)
}

func TestSummaryOfUnreadChats(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	receive(t, e, alice("Where is the key?"))
	receive(t, e, carol("The van is here"))
	bob := e.Receive("sms", "+33600000003", "Bob", "old news")
	read(t, e, bob)

	m := askFor(t, e, &v1.AskAssistantRequest{Body: "What did I miss?"})
	lines := m.InShort.GetChats()
	if !m.InShort.GetUnread() || len(lines) != 2 || m.Body != "" {
		t.Fatalf("summary = %v", m)
	}
	if c := lines[0]; c.ChatId != personOf(t, e, "Carol") || c.Network != "slack" || c.Waits || c.Text != "Carol: The van is here" {
		t.Errorf("first line = %v", c)
	}
	if c := lines[1]; c.ChatId != personOf(t, e, "Alice") || c.Network != "whatsapp" || !c.Waits {
		t.Errorf("second line = %v", c)
	}

	// The button below the summary writes only to the chats that wait.
	before := len(Must(e.ListAssistantMessages(t.Context(), &v1.ListAssistantMessagesRequest{}))(t).Messages)
	replies := askFor(t, e, &v1.AskAssistantRequest{DraftReplies: true, Chats: &v1.ChatChoice{ChatIds: []string{lines[1].ChatId}}})
	if b := replies.Batch.GetMessages(); len(b) != 1 || b[0].Body != "Fake reply to Alice." || !b[0].Selected || b[0].AccountId == "" {
		t.Errorf("batch = %v", b)
	}
	if n := len(Must(e.ListAssistantMessages(t.Context(), &v1.ListAssistantMessagesRequest{}))(t).Messages); n != before+1 {
		t.Errorf("the button wrote %d messages", n-before)
	}

	read(t, e, lines[0].ChatId)
	read(t, e, lines[1].ChatId)
	if m := askFor(t, e, &v1.AskAssistantRequest{Body: "What did I miss?"}); m.InShort != nil || m.Body != "Nothing new in these chats." {
		t.Errorf("nothing new = %v", m)
	}
	if m := askFor(t, e, &v1.AskAssistantRequest{Body: "Draft replies to all unread messages"}); m.Batch != nil || m.Body != "No unread messages in these chats." {
		t.Errorf("no replies = %v", m)
	}
	if m := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell them hello"}); !m.AsksWho || !strings.HasPrefix(m.Body, "Who should get it?") {
		t.Errorf("without a name = %v", m)
	}
	if m := askFor(t, e, &v1.AskAssistantRequest{Body: "Hello", Chats: &v1.ChatChoice{}}); m.Body != "Choose at least one chat first." {
		t.Errorf("without a chat = %v", m)
	}
	_, err := e.AskAssistant(t.Context(), &v1.AskAssistantRequest{Body: "Hello", Chats: &v1.ChatChoice{ChatIds: []string{"unknown"}}})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestAssistantReadsOnlyTheSelectedChats(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	receive(t, e, alice("lemon"))
	receive(t, e, carol("orange"))
	if m := askFor(t, e, &v1.AskAssistantRequest{Body: "What did I miss?"}); len(m.InShort.GetChats()) != 2 {
		t.Fatalf("summary = %v", m)
	}
	prompt := promptOf(t, e, &v1.AskAssistantRequest{Body: "Who?"})
	if !strings.Contains(prompt, `Alice: Alice: lemon`) {
		t.Errorf("the model does not know its own summary: %s", prompt)
	}
	prompt = promptOf(t, e, &v1.AskAssistantRequest{Body: "Who?", Chats: &v1.ChatChoice{ChatIds: []string{personOf(t, e, "Carol")}}})
	if !strings.Contains(prompt, "orange") || strings.Contains(prompt, "lemon") {
		t.Errorf("the model read a different chat: %s", prompt)
	}
}

func TestBatchLeavesOneTime(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	ctx := t.Context()
	receive(t, e, alice("a"))
	receive(t, e, carol("c"))
	e.Receive("sms", "+33600000003", "Bob", "b")
	m := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice, Bob and Carol I am late"})
	if len(m.Batch.GetMessages()) != 3 || len(e.Sent()) != 0 {
		t.Fatalf("batch = %v, sent %v", m, e.Sent())
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", SendError: "no signal", NotSent: true}))(t)
	choice := m.Batch.Messages
	for _, x := range choice {
		if x.Network == "slack" {
			x.Selected = false
		}
		if x.Network == "whatsapp" {
			x.Body = "I come at nine."
		}
	}
	send := &v1.DecideBatchRequest{AssistantMessageId: m.Id, State: v1.BatchState_BATCH_STATE_SENT, Messages: choice}
	Must(e.DecideBatch(ctx, send))(t)
	_, err := e.DecideBatch(ctx, send)
	wantCode(t, err, connect.CodeFailedPrecondition)

	e.Eventually("one left and one failed", func() bool {
		return batchOn(t, e, "whatsapp").Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT && batchOn(t, e, "sms").Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED
	})
	if x := batchOn(t, e, "sms"); x.Error != "your phone has no signal" {
		t.Errorf("reason = %q", x.Error)
	}
	if x := batchOn(t, e, "slack"); x.Selected || x.Status != v1.DeliveryStatus_DELIVERY_STATUS_UNSPECIFIED {
		t.Errorf("not selected = %v", x)
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms"}))(t)
	retry := retryOf(m, batchOn(t, e, "sms"))
	Must(e.RetryBatchMessage(ctx, retry))(t)
	e.Eventually("the second try", func() bool { return batchOn(t, e, "sms").Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT })
	_, err = e.RetryBatchMessage(ctx, retry) // It left.
	wantCode(t, err, connect.CodeNotFound)
	if sent := e.Sent(); !slices.Equal(sent, []string{"whatsapp:I come at nine.", "sms:Hi Bob. I am late."}) {
		t.Errorf("sent = %v", sent)
	}
	_, err = e.RetryBatchMessage(ctx, retryOf(m, batchOn(t, e, "slack")))
	wantCode(t, err, connect.CodeNotFound)
}

func TestBatchThatNeverBecameAMessage(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	receive(t, e, alice("a"))
	m := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice I am late"})
	// As after a stop of Tutti just after the decision.
	runSQL(t, e, `UPDATE assistant_message SET card = jsonb_set(card, '{batch}', card->'batch' ||
		'{"state": "BATCH_STATE_SENT", "decidedAt": "2026-01-01T00:00:00Z"}') WHERE id = $1`, m.Id)
	x := lastSaid(t, e).Batch.Messages[0]
	if x.Status != v1.DeliveryStatus_DELIVERY_STATUS_FAILED || x.Error != "This message did not leave Tutti." {
		t.Errorf("state = %v", x)
	}
	Must(e.RetryBatchMessage(t.Context(), retryOf(m, x)))(t)
	e.Eventually("the message leaves", func() bool { return len(e.Sent()) == 1 })
}

// The deletion of a message does not make the card forget that it left.
func TestBatchKeepsItsStateAfterTheDeletion(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	ctx := t.Context()
	receive(t, e, alice("a"))
	e.Receive("sms", "+33600000003", "Bob", "b")
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", SendError: "no signal", NotSent: true}))(t)
	m := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice and Bob I am late"})
	sendBatch(t, e, m)
	e.Eventually("one left and one failed", func() bool {
		return batchOn(t, e, "whatsapp").Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT && batchOn(t, e, "sms").Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED
	})
	setOptions(ctx, t, e, func(s *v1.Settings) { s.KeepDays = 90 })
	runSQL(t, e, "UPDATE message SET sent_at = now() - interval '100 days' WHERE client_id LIKE 'batch:%'")
	if err := e.Hub.DeleteOld(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, "SELECT count(*) FROM message WHERE client_id LIKE 'batch:%'"); n != 0 {
		t.Fatalf("%d messages stay", n)
	}
	left, failed := batchOn(t, e, "whatsapp"), batchOn(t, e, "sms")
	if left.Status != v1.DeliveryStatus_DELIVERY_STATUS_SENT || left.Error != "" {
		t.Errorf("the message that left = %v", left)
	}
	if failed.Status != v1.DeliveryStatus_DELIVERY_STATUS_FAILED || failed.Error != "your phone has no signal" {
		t.Errorf("the message that failed = %v", failed)
	}
	_, err := e.RetryBatchMessage(ctx, retryOf(m, left))
	wantCode(t, err, connect.CodeNotFound)
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms"}))(t)
	Must(e.RetryBatchMessage(ctx, retryOf(m, failed)))(t)
	e.Eventually("the second try", func() bool { return batchOn(t, e, "sms").Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT })
	if sent := e.Sent(); !slices.Equal(sent, []string{"whatsapp:Hi Alice. I am late.", "sms:Hi Bob. I am late."}) {
		t.Errorf("sent = %v", sent)
	}
}

// After a merge, two messages of a batch have the same chat.
func TestRetryOfAMergedPerson(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	ctx := t.Context()
	receive(t, e, alice("a"))
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", SendError: "no signal", NotSent: true}))(t)
	m := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice and Bob I am late"})
	sendBatch(t, e, m)
	e.Eventually("one failed", func() bool { return batchOn(t, e, "sms").Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED })
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: personOf(t, e, "Alice"), MergePersonId: bob}))(t)
	if batchOn(t, e, "sms").ChatId != batchOn(t, e, "whatsapp").ChatId {
		t.Fatal("the merge has nothing to test")
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms"}))(t)
	Must(e.RetryBatchMessage(ctx, retryOf(m, batchOn(t, e, "sms"))))(t)
	e.Eventually("the second try", func() bool { return batchOn(t, e, "sms").Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT })
	if n := len(e.Sent()); n != 2 {
		t.Errorf("%d messages left", n)
	}
}

// A chat with an open account stays in the list, but not what a closed account
// said there.
func TestCardsHideTheClosedAccounts(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	ctx := t.Context()
	person := e.Receive("whatsapp", "+33600000002", "Noor", "hello")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: e.Receive("slack", "U0NOOR", "Noor", "the plum plan")}))(t)
	work, _ := newSpaces(t, e)
	askFor(t, e, &v1.AskAssistantRequest{Body: "What did I miss?"})
	batch := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Noor I am late"})
	cards := func(ctx context.Context) (n int) {
		for _, m := range Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages {
			n += len(m.InShort.GetChats()) + len(m.Batch.GetMessages())
		}
		return n
	}
	if n := cards(ctx); n != 2 {
		t.Fatalf("%d lines before the lock", n)
	}
	askPasskey(t, e, work)
	if chats := Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats; len(chats) != 1 {
		t.Fatalf("the open chats = %v", chats)
	}
	if locked, open := cards(ctx), cards(unlock(t, e)); locked != 0 || open != 2 {
		t.Errorf("%d lines without the passkey, and %d with it", locked, open)
	}
	_, err := e.DecideBatch(ctx, decision(batch))
	wantCode(t, err, connect.CodeFailedPrecondition)
	prompt := promptOf(t, e, &v1.AskAssistantRequest{Body: "Who?"})
	if !strings.Contains(prompt, "hello") || strings.Contains(prompt, "plum") {
		t.Errorf("the model reads an old card about a closed account: %s", prompt)
	}
}

func TestBatchKeptOrDropped(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	ctx := t.Context()
	receive(t, e, alice("a"))
	for _, state := range []v1.BatchState{v1.BatchState_BATCH_STATE_KEPT, v1.BatchState_BATCH_STATE_DROPPED} {
		m := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice I am late"})
		for _, x := range m.Batch.Messages {
			x.Body = " "
		}
		_, err := e.DecideBatch(ctx, &v1.DecideBatchRequest{AssistantMessageId: m.Id, State: state, Messages: m.Batch.Messages})
		wantCode(t, err, connect.CodeInvalidArgument)
		Must(e.DecideBatch(ctx, &v1.DecideBatchRequest{AssistantMessageId: m.Id, State: state}))(t)
		if b := lastSaid(t, e).Batch; b.State != state || b.Messages[0].Selected {
			t.Errorf("batch = %v", b)
		}
	}
	if len(e.Sent()) != 0 {
		t.Errorf("sent = %v", e.Sent())
	}
	_, err := e.DecideBatch(ctx, &v1.DecideBatchRequest{AssistantMessageId: lastSaid(t, e).Id})
	wantCode(t, err, connect.CodeInvalidArgument)
	m := askFor(t, e, &v1.AskAssistantRequest{Body: "Hello"})
	_, err = e.DecideBatch(ctx, &v1.DecideBatchRequest{AssistantMessageId: m.Id, State: v1.BatchState_BATCH_STATE_DROPPED})
	wantCode(t, err, connect.CodeInvalidArgument)
	_, err = e.DecideBatch(ctx, &v1.DecideBatchRequest{AssistantMessageId: "unknown", State: v1.BatchState_BATCH_STATE_DROPPED})
	wantCode(t, err, connect.CodeNotFound)
}

// The name of the address book is private, and the network knows a different one.
func TestBatchHasNoPrivateName(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	person := e.Receive("whatsapp", "+33600000002", "Anne Dupont", "a")
	Must(e.SaveContact(t.Context(), &v1.SaveContactRequest{Contact: contact("Mum", ""), PersonId: person}))(t)
	m := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Mum I am late"})
	if b := m.Batch.GetMessages(); len(b) != 1 || b[0].Body != "Hi Anne. I am late." {
		t.Errorf("batch = %v", b)
	}
}

func TestBatchToATeam(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	relayTeam(t, e)
	before := len(e.Sent())
	m := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Trip I am late"})
	if b := m.Batch.GetMessages(); len(b) != 1 || b[0].AccountId != "" {
		t.Fatalf("batch = %v", b)
	}
	sendBatch(t, e, m)
	e.Eventually("each member got it", func() bool { return len(e.Sent()) == before+3 })
}

func TestCardsHideTheClosedChats(t *testing.T) {
	t.Parallel()
	e := startAssistant(t)
	ctx := t.Context()
	person := e.Receive("whatsapp", "+33600000002", "Alice", "Lunch?")
	receive(t, e, carol("c"))
	summary := askFor(t, e, &v1.AskAssistantRequest{Body: "What did I miss?"})
	batch := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice and Carol I am late"})
	alone := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice I am late"})
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	for _, m := range Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages {
		switch m.Id {
		case summary.Id:
			if len(m.InShort.Chats) != 1 || strings.Contains(m.InShort.String(), "Lunch") {
				t.Errorf("summary = %v", m)
			}
		case batch.Id:
			if len(m.Batch.Messages) != 1 || strings.Contains(m.Batch.String(), "Alice") {
				t.Errorf("batch = %v", m)
			}
		case alone.Id:
			t.Errorf("a card about a hidden chat = %v", m)
		}
	}
	send := decision(batch)
	_, err := e.DecideBatch(ctx, send)
	wantCode(t, err, connect.CodePermissionDenied)
	send.Messages = slices.DeleteFunc(send.Messages, func(x *v1.BatchMessage) bool { return x.ChatId == person })
	Must(e.DecideBatch(ctx, send))(t)
	e.Eventually("only the open chat got it", func() bool { return slices.Equal(e.Sent(), []string{"slack:Hi Carol. I am late."}) })
}

// A batch can have a message for each chat, so its messages load together.
func TestBatchLoadsItsMessagesOneTime(t *testing.T) {
	t.Parallel()
	e, ctx := startAssistant(t), t.Context()
	for _, address := range []string{"+33600000011", "+33600000012", "+33600000013"} {
		receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: address, FromName: "Alice " + address, Body: "hello"})
	}
	m := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice I am late"})
	if n := len(m.Batch.Messages); n != 3 {
		t.Fatalf("%d messages in the batch", n)
	}
	sendBatch(t, e, m)
	e.Eventually("all left", func() bool { return len(e.Sent()) == 3 })
	counted, ran := QueryNames(ctx)
	if _, err := e.Hub.ListAssistantMessages(counted, &v1.ListAssistantMessagesRequest{}); err != nil {
		t.Fatal(err)
	}
	if n := ran("FindMessagesByClientIDs"); n != 1 {
		t.Errorf("the search for the sent messages ran %d times", n)
	}
	if n := ran("GetMessages"); n != 1 {
		t.Errorf("the load of the messages ran %d times", n)
	}
}
