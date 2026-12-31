package hub_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func bob(body string) *v1.ReceiveRequest {
	return &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000003", FromName: "Bob", Body: body}
}

func threadsOf(t *testing.T, e *Env, r *v1.ListThreadsRequest) *v1.ListThreadsResponse {
	t.Helper()
	return Must(e.ListThreads(t.Context(), r))(t)
}

func threadTitles(threads []*v1.GetThreadResponse) string {
	out := make([]string, len(threads))
	for i, x := range threads {
		out[i] = x.Title
	}
	return strings.Join(out, "|")
}

func TestThreadFromQuotes(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	root, at := receive(t, e, alice("Is the flat free?"))
	receive(t, e, alice("Good morning"))
	person := personOf(t, e, "Alice")
	yes := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "Yes", ReplyTo: root}))(t).MessageId
	left(t, e, yes)
	// An answer to the answer joins the same thread.
	second := alice("Great")
	second.ReplyTo = at.ExternalId
	secondID, secondAt := receive(t, e, second)
	third := alice("When?")
	third.ReplyTo = secondAt.ExternalId
	receive(t, e, third)

	m := chat(t, e, person).Messages
	if bodies(m) != "Is the flat free?|Good morning" || m[0].Thread.GetReplies() != 3 || !m[0].Thread.FromQuotes || !m[0].Thread.Mine {
		t.Errorf("chat = %v", m)
	}
	if got := bodies(Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: secondID}))(t).Messages); got != "Is the flat free?|Yes|Great|When?" {
		t.Errorf("thread = %s", got)
	}
	if a := activity(t, e, v1.ActivityKind_ACTIVITY_KIND_THREAD); a.UnreadThreads != 1 || len(a.Items) != 2 {
		t.Errorf("activity = %v", a)
	}

	facts := func() *v1.GetChatFactsResponse {
		return Must(e.GetChatFacts(ctx, &v1.GetChatFactsRequest{PersonId: person}))(t)
	}
	if x := facts(); x.Messages != 2 || x.Threads != 1 {
		t.Errorf("facts = %v", x)
	}

	changeSettings(t, e, func(s *v1.Settings) { s.QuotesInChat = true })
	if x := facts(); x.Messages != 5 || x.Threads != 0 {
		t.Errorf("facts with the quotes in the chat = %v", x)
	}
	if got := bodies(chat(t, e, person).Messages); got != "Is the flat free?|Good morning|Yes|Great|When?" {
		t.Errorf("chat with the quotes = %s", got)
	}
	if x := threadsOf(t, e, &v1.ListThreadsRequest{}); len(x.Threads) != 0 || x.Total != 0 || activity(t, e).UnreadThreads != 0 {
		t.Errorf("threads with the quotes in the chat = %v", x)
	}
	receive(t, e, third)
	if a := activity(t, e, v1.ActivityKind_ACTIVITY_KIND_THREAD); len(a.Items) != 2 {
		t.Errorf("a quote in the chat is a thread in the activity: %v", a.Items)
	}
}

// No message is lost: an answer whose question Tutti does not have stays in the
// chat, with the quote of the network.
func TestQuoteWithoutItsMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	answer := alice("I moved")
	answer.ReplyTo, answer.QuoteBody, answer.QuoteAuthor = "unknown", "Are you still in the old flat?", "Inès"
	id, _ := receive(t, e, answer)
	m := chat(t, e, personOf(t, e, "Alice")).Messages
	if len(m) != 1 || m[0].ThreadId != "" || m[0].ReplyTo.GetBody() != answer.QuoteBody || m[0].ReplyTo.SenderName != "Inès" || m[0].ReplyTo.MessageId != "" {
		t.Fatalf("chat = %v", m)
	}
	Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: id}))(t)
	var quote string
	if err := e.Pool.QueryRow(ctx, "SELECT quoted_text FROM message WHERE id = $1", id).Scan(&quote); err != nil || quote != "" {
		t.Errorf("the quote of a deleted message = %q, %v", quote, err)
	}
}

// A network without replies sends the question as text.
func TestQuoteAsText(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	old, _ := receive(t, e, bob("Lunch?"))
	question, _ := receive(t, e, bob("Lunch?"))
	person := personOf(t, e, "Bob")
	receive(t, e, bob("> Lunch?\nor dinner"))
	long := "The table is at eight\nBring your sister"
	mine := left(t, e, Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "sms", Body: long}))(t).MessageId)
	receive(t, e, bob("> The table is at eight...\nshe comes"))
	receive(t, e, bob("> Nobody wrote this\nor did they"))
	receive(t, e, bob("> only a quote"))

	// The newest message with this text is the question.
	if byID(t, e, old).Thread != nil {
		t.Error("the older message has the answer")
	}
	for id, want := range map[string]string{question: "Lunch?|or dinner", mine.Id: long + "|she comes"} {
		if got := bodies(Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: id}))(t).Messages); got != want {
			t.Errorf("thread = %q, want %q", got, want)
		}
	}
	m := chat(t, e, person).Messages
	if bodies(m) != "Lunch?|Lunch?|"+long+"|or did they|> only a quote" || m[3].ReplyTo.GetBody() != "Nobody wrote this" {
		t.Errorf("chat = %v", m)
	}
}

// A question of a private chat never goes to the other people of a relay, also
// when Tutti does not have it.
func TestRelayDoesNotTellAQuoteOfAPrivateChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	team, _, _ := relayTeam(t, e)
	_, secret := receive(t, e, bob("my secret"))
	before := len(e.Sent())
	for _, question := range []string{secret.ExternalId, "unknown"} {
		answer := bob("#trip hello")
		answer.ReplyTo, answer.QuoteBody, answer.QuoteAuthor = question, "my secret", "Bob"
		receive(t, e, answer)
	}
	e.Eventually("the relay", func() bool { return len(e.Sent()) == before+4 })
	if sent := strings.Join(e.Sent()[before:], "|"); strings.Contains(sent, "secret") {
		t.Errorf("the relay sent %s", sent)
	}
	for _, m := range Must(e.GetTeamChat(t.Context(), &v1.GetTeamChatRequest{TeamId: team.Id}))(t).Messages {
		if m.ReplyTo != nil || m.ThreadId != "" {
			t.Errorf("a private question is in the team: %v", m)
		}
	}
}

// The chat with the question can be hidden, so its text stays there.
func TestQuoteOfADifferentChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	team, _, person := relayTeam(t, e)
	before := len(e.Sent())
	Must(e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "at 8"}))(t)
	e.Eventually("the relay", func() bool { return len(e.Sent()) == before+3 })
	sent := Must(e.Fake.ListSent(t.Context(), &v1.ListSentRequest{}))(t).Messages
	inTeam := sent[slices.IndexFunc(sent, func(m *v1.SentMessage) bool { return m.Network == "sms" && strings.Contains(m.Body, "at 8") })]
	answer := bob("I am late")
	answer.ReplyTo, answer.QuoteBody = inTeam.ExternalId, "at 8"
	receive(t, e, answer)
	if m := last(t, e, person); m.Body != "I am late" || m.ReplyTo != nil {
		t.Errorf("message = %v", m)
	}
}

// An edit has the question as text again.
func TestEditOfAQuoteAsText(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, bob("Lunch?"))
	answer, at := receive(t, e, bob("> Lunch?\nor dinner"))
	unknown, unknownAt := receive(t, e, bob("> Nobody wrote this\nor did they"))
	plain, plainAt := receive(t, e, bob("Hello"))
	for _, x := range []struct {
		id, body, want string
		at             *v1.ReceiveResponse
	}{
		{answer, "> Lunch?\nor dinner at 8", "or dinner at 8", at},
		{unknown, "> Nobody wrote this\nor you", "or you", unknownAt},
		// This message shows no question, so the edit keeps it in the text.
		{plain, "> Bring this\nHello", "> Bring this\nHello", plainAt},
	} {
		if err := e.Hub.Ingest(t.Context(), "sms", connector.MessageEdited{ConversationID: x.at.ConversationId, ExternalID: x.at.ExternalId, Body: x.body, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if m := byID(t, e, x.id); m.Body != x.want || !m.Edited {
			t.Errorf("after the edit to %q: %v", x.body, m)
		}
	}
}

func TestThreadFilters(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	slackThread(t, e, "Carol")
	slackThread(t, e, "Dan")
	_, at := receive(t, e, alice("Dinner?"))
	answer := alice("At eight")
	answer.ReplyTo = at.ExternalId
	receive(t, e, answer)
	lease := mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "The lease", Copy: []*v1.FakeContact{camille}}, ines)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "And the keys", Copy: []*v1.FakeContact{camille}, ReplyTo: lease}, ines)
	team := mailChats(t, e)[0].GetTeamId()
	Must(e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: team, Body: "Thank you"}))(t)

	all := threadsOf(t, e, &v1.ListThreadsRequest{})
	if all.Total != 4 || all.Unread != 4 || all.FromQuotes != 1 || len(all.Networks) != 2 || all.Networks["slack"] != 2 || all.Networks["email"] != 1 {
		t.Errorf("counts = %v", all)
	}
	// An email that the user writes in its chat continues the discussion.
	x := all.Threads[0]
	if x.Title != "Inès Carrel, Camille Roy" || x.Subject != "Lease" || !slices.Equal(x.People, []string{"Inès Carrel", "Camille Roy"}) || len(x.PeopleIds) != 2 || bodies(x.Messages) != "Lease\n\nThe lease|And the keys|Thank you" {
		t.Errorf("mail = %v", x)
	}
	for want, r := range map[string]*v1.ListThreadsRequest{
		"Dan|Carol":                {Network: "slack"},
		"Inès Carrel, Camille Roy": {Network: "email"},
		"Alice":                    {OnlyFromQuotes: true},
		"":                         {Network: "whatsapp"},
	} {
		if got := threadsOf(t, e, r); threadTitles(got.Threads) != want || got.Total != 4 {
			t.Errorf("%v = %s of %d, want %s", r, threadTitles(got.Threads), got.Total, want)
		}
	}
	thread := x.Messages[0].Id
	Must(e.MarkRead(t.Context(), &v1.MarkReadRequest{Target: &v1.MarkReadRequest_ThreadId{ThreadId: thread}, LastMessageId: x.Messages[2].Id}))(t)
	if got := threadsOf(t, e, &v1.ListThreadsRequest{OnlyUnread: true}); got.Unread != 3 || threadTitles(got.Threads) != "Alice|Dan|Carol" {
		t.Errorf("new threads = %v", got)
	}
	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.ListThreads, &v1.ListThreadsRequest{})
	})
}

// A new email, and an email to one person only, are in no discussion.
func TestMailOutsideItsDiscussion(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "The lease", Copy: []*v1.FakeContact{camille}}, ines)
	team := mailChats(t, e)[0].GetTeamId()
	send := func(r *v1.SendTeamMessageRequest) *v1.Message {
		r.TeamId = team
		return byID(t, e, Must(e.SendTeamMessage(t.Context(), r))(t).MessageId)
	}
	if m := send(&v1.SendTeamMessageRequest{Body: "Only you", Receivers: []*v1.Receiver{{Address: ines.Address}}}); m.ThreadId != "" {
		t.Errorf("the private email = %v", m)
	}
	if m := send(&v1.SendTeamMessageRequest{Body: "Thank you"}); m.ThreadId == "" || m.ReplyTo != nil {
		t.Errorf("the answer = %v", m)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.NewEmail = true })
	if m := send(&v1.SendTeamMessageRequest{Body: "Something new"}); m.ThreadId != "" {
		t.Errorf("the new email = %v", m)
	}
}
