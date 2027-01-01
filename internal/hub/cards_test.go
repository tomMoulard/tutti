package hub_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/gifs"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func lunch(several bool) *v1.Card {
	return &v1.Card{Poll: &v1.Poll{Question: "Lunch?", Answers: []string{"Pizza", "Soup"}, Several: several}}
}

const lunchNote = "Lunch?\n1. Pizza\n2. Soup\nAnswer with a number."

func dinner() *v1.Card {
	return &v1.Card{Event: &v1.PlannedEvent{Name: "Dinner", Start: timestamppb.New(time.Date(2030, 1, 9, 19, 0, 0, 0, time.UTC)), Place: "1 Long Road"}}
}

func sendCard(t *testing.T, e *Env, person, network string, card *v1.Card) *v1.Message {
	t.Helper()
	return left(t, e, Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: person, Network: network, Card: card}))(t).MessageId)
}

// answersOf writes the answers of a card, for example "0:me,Alice 1:+2 of 3".
func answersOf(c *v1.Card) string {
	var out []string
	for _, x := range c.Choices {
		var who []string
		if x.Mine {
			who = append(who, "me")
		}
		for _, p := range x.People {
			who = append(who, p.Name)
		}
		if x.Unnamed > 0 {
			who = append(who, fmt.Sprintf("+%d", x.Unnamed))
		}
		if len(who) > 0 {
			out = append(out, fmt.Sprintf("%d:%s", x.Index, strings.Join(who, ",")))
		}
	}
	return strings.Join(append(out, fmt.Sprintf("of %d", c.People)), " ")
}

func wantAnswers(t *testing.T, e *Env, id, want string) {
	t.Helper()
	e.Eventually("the answers "+want, func() bool { return answersOf(byID(t, e, id).Card) == want })
}

func choose(t *testing.T, e *Env, id string, choices ...int32) {
	t.Helper()
	Must(e.AnswerCard(t.Context(), &v1.AnswerCardRequest{MessageId: id, Choices: choices}))(t)
}

func TestPollOnItsNetwork(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("whatsapp", "+33600000002", "Alice", "hungry")
	person := personOf(t, e, "Alice")
	m := sendCard(t, e, person, "whatsapp", lunch(true))
	if s := sentMessages(t, e); len(s) != 1 || s[0].Body != "" || s[0].Card.GetPoll().GetQuestion() != "Lunch?" || m.CanEdit || m.Body != "" {
		t.Fatalf("sent = %v, message = %v", s, m)
	}
	if c := chatOf(t, e, "Alice"); c.LastBody != "Poll: Lunch?" {
		t.Errorf("the chat list says %q", c.LastBody)
	}
	choose(t, e, m.Id, 0, 1)
	wantAnswers(t, e, m.Id, "0:me 1:me of 1")
	if all := signals(t, e); !strings.Contains(all[len(all)-1], "answer [0 1]") {
		t.Errorf("signals = %v", all)
	}
	var conversation, external string
	if err := e.Pool.QueryRow(ctx, "SELECT c.external_id, d.external_id FROM delivery d JOIN conversation c ON c.id = d.conversation_id WHERE d.message_id = $1", m.Id).Scan(&conversation, &external); err != nil {
		t.Fatal(err)
	}
	receiveAnswer := func(r *v1.AnswerReceivedRequest) {
		t.Helper()
		r.Network, r.ConversationId, r.ExternalId = "whatsapp", conversation, external
		Must(e.Fake.AnswerReceived(ctx, r))(t)
	}
	receiveAnswer(&v1.AnswerReceivedRequest{FromAddress: "+33600000002", FromName: "Alice", Choices: []int32{1}})
	wantAnswers(t, e, m.Id, "0:me 1:me,Alice of 2")
	receiveAnswer(&v1.AnswerReceivedRequest{FromAddress: "+33600000002", Choices: []int32{9}}) // No such answer.
	receiveAnswer(&v1.AnswerReceivedRequest{Counts: []int32{1}})                               // The counts of a different poll.
	receiveAnswer(&v1.AnswerReceivedRequest{Counts: []int32{3, 2}})
	wantAnswers(t, e, m.Id, "0:me,+2 1:me,Alice of 5")
	choose(t, e, m.Id)
	wantAnswers(t, e, m.Id, "0:+3 1:Alice,+1 of 5")

	failWith(t, e, "whatsapp", "no network")
	_, err := e.AnswerCard(ctx, &v1.AnswerCardRequest{MessageId: m.Id, Choices: []int32{0}})
	wantCode(t, err, connect.CodeFailedPrecondition)
	wantAnswers(t, e, m.Id, "0:+3 1:Alice,+1 of 5")
	failWith(t, e, "whatsapp", "")
	deleteMessage(t, e, m.Id, false)
	ended(t, e, m.Id)
	if n := count(t, e, "SELECT count(*) FROM card_answer"); n != 0 {
		t.Errorf("%d answers stay after the deletion", n)
	}
}

// A network without polls gets a list, and a number is the answer.
func TestPollAsText(t *testing.T) {
	t.Parallel()
	e := Start(t)
	person := e.Receive("sms", "+33600000003", "Bob", "1")
	m := sendCard(t, e, person, "sms", lunch(false))
	if sent := e.Sent(); len(sent) != 1 || sent[0] != "sms:"+lunchNote {
		t.Fatalf("sent = %q", sent)
	}
	choose(t, e, m.Id, 0)
	if all := signals(t, e); len(all) != 0 {
		t.Errorf("an answer left: %v", all)
	}
	e.Receive("sms", "+33600000003", "Bob", "2")
	wantAnswers(t, e, m.Id, "0:me 1:Bob of 2")
	for _, text := range []string{"3", "2 is too late"} {
		e.Receive("sms", "+33600000003", "Bob", text)
	}
	wantAnswers(t, e, m.Id, "0:me 1:Bob of 2")
	if last(t, e, person).Body != "2 is too late" {
		t.Error("the text of the answer is not in the chat")
	}
	_, err := e.AnswerCard(t.Context(), &v1.AnswerCardRequest{MessageId: m.Id, Choices: []int32{0, 1}})
	wantCode(t, err, connect.CodeInvalidArgument)
}

// Signal has no poll that answers a message, so the list leaves with the quote.
func TestPollThatAnswers(t *testing.T) {
	t.Parallel()
	e := Start(t)
	for network, wantCard := range map[string]bool{"whatsapp": true, "signal": false} {
		person := e.Receive(network, "+33600000002", "Alice", "What do we eat?")
		question := last(t, e, person)
		before := len(sentMessages(t, e))
		left(t, e, Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: person, Network: network, Card: lunch(false), ReplyTo: question.Id}))(t).MessageId)
		s := sentMessages(t, e)[before]
		if s.ReplyTo == "" || (s.Card != nil) != wantCard || !wantCard && s.Body != lunchNote {
			t.Errorf("%s got %v", network, s)
		}
	}
}

func TestEventOnEachNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	changeSettings(t, e, func(s *v1.Settings) { s.TimeZone = "Europe/Paris" })
	sam := mergedFriend(t, e)
	gina := e.Receive("telegram", "@gina", "Gina", "hi")
	const note = "Dinner\nWednesday 9 January 2030, 20:00 CET\n1 Long Road"
	native := sendCard(t, e, sam, "whatsapp", dinner())
	sendCard(t, e, sam, "sms", dinner())
	sendCard(t, e, gina, "telegram", dinner())
	s := sentMessages(t, e)
	if s[0].Card.GetEvent().GetName() != "Dinner" || s[0].Body != "" || s[1].Body != note || len(s[1].FileNames) != 0 || s[2].Body != note || strings.Join(s[2].FileNames, "") != "event.ics" {
		t.Errorf("sent = %v", s)
	}
	wantAnswers(t, e, native.Id, "0:me of 1") // A person who invites comes too.

	allDay := dinner()
	allDay.Event.AllDay, allDay.Event.Place = true, ""
	sendCard(t, e, sam, "whatsapp", allDay)
	if last := sentMessages(t, e)[3]; last.Card != nil || last.Body != "Dinner\nWednesday 9 January 2030" || len(last.FileNames) != 1 {
		t.Errorf("an event for a day = %v", last)
	}
	for _, n := range Must(e.ListNetworks(t.Context(), &v1.ListNetworksRequest{}))(t).Networks {
		want, known := map[string]v1.EventWay{"whatsapp": v1.EventWay_EVENT_WAY_NETWORK, "telegram": v1.EventWay_EVENT_WAY_FILE, "sms": v1.EventWay_EVENT_WAY_UNSPECIFIED}[n.Id]
		if known && (n.EventWay != want || n.FileLinkDays != 0 || (n.PollAnswers > 0) != (n.Id != "sms")) {
			t.Errorf("%s = %v", n.Id, n)
		}
	}
}

func TestCardThatDidNotLeave(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := mergedFriend(t, e)
	failWith(t, e, "whatsapp", "no network")
	m := sendCard(t, e, sam, "whatsapp", lunch(false))
	again := Must(e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: m.Deliveries[0].Id, Network: "sms"}))(t).MessageId
	if left(t, e, again).Card.GetPoll() == nil || e.Sent()[0] != "sms:"+lunchNote {
		t.Errorf("the second try = %v", e.Sent())
	}
	later := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Card: lunch(false), SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	_, err := e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: later, Body: "x"})
	wantCode(t, err, connect.CodeInvalidArgument)
	_, err = e.AnswerCard(ctx, &v1.AnswerCardRequest{MessageId: later, Choices: []int32{0}})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestForwardACard(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := mergedFriend(t, e)
	poll, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Card: lunch(false)})
	shared, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Card: &v1.Card{Contacts: []*v1.SharedContact{{Name: "Zoe", Phones: []string{"+33600000009"}, Emails: []string{"zoe@example.org"}}}}})
	if c := byID(t, e, shared).Card.Contacts; len(c) != 1 || c[0].Phones[0] != "+33600000009" {
		t.Errorf("contacts = %v", c)
	}
	_, err := e.AnswerCard(ctx, &v1.AnswerCardRequest{MessageId: shared})
	wantCode(t, err, connect.CodeInvalidArgument)
	for _, id := range []string{poll, shared} {
		Must(e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: id, Targets: []*v1.ForwardTarget{{PersonId: sam, Network: "sms"}}}))(t)
	}
	e.Eventually("the copies", func() bool { return len(e.Sent()) == 2 })
	if all := strings.Join(e.Sent(), "|"); !strings.Contains(all, lunchNote) || !strings.Contains(all, "Zoe\n+33600000009\nzoe@example.org") {
		t.Errorf("sent = %q", all)
	}
}

// A received poll can be longer than the ones that the user writes.
func TestForwardALongPoll(t *testing.T) {
	t.Parallel()
	e := Start(t)
	sam := mergedFriend(t, e)
	long := lunch(false)
	long.Poll.Question = strings.Repeat("x", 250)
	poll, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Card: long})
	Must(e.ForwardMessage(t.Context(), &v1.ForwardMessageRequest{MessageId: poll, Targets: []*v1.ForwardTarget{{PersonId: sam, Network: "whatsapp"}}}))(t)
	e.Eventually("the copy", func() bool { return len(e.Sent()) == 1 })
	if s := sentMessages(t, e)[0]; s.Card != nil || !strings.HasPrefix(s.Body, long.Poll.Question+"\n1. Pizza") {
		t.Errorf("the copy = %v", s)
	}
}

// A poll in a team reaches each network in its own form.
func TestPollInATeam(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	team, _, _ := relayTeam(t, e)
	before := len(sentMessages(t, e))
	id := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Card: lunch(false)}))(t).MessageId
	e.Eventually("the poll", func() bool { return len(sentMessages(t, e)) == before+3 })
	forms := map[string]bool{}
	for _, s := range sentMessages(t, e)[before:] {
		forms[s.Network] = s.Card != nil
		if s.Card == nil && !strings.Contains(s.Body, "1. Pizza") {
			t.Errorf("%s got %q", s.Network, s.Body)
		}
	}
	if !forms["whatsapp"] || forms["sms"] || forms["slack"] {
		t.Errorf("the poll left as %v", forms)
	}
	e.Eventually("the end of the send", func() bool {
		_, err := e.AnswerCard(ctx, &v1.AnswerCardRequest{MessageId: id, Choices: []int32{1}})
		return err == nil
	})
}

func TestGIF(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", FromName: "Alice", Files: []*v1.FakeFile{{Name: "x.mp4", MediaType: "video/mp4", Data: []byte("film"), Gif: true}}})
	if c, m := chatOf(t, e, "Alice"), last(t, e, personOf(t, e, "Alice")); !c.LastIsGif || !m.Attachments[0].Gif {
		t.Errorf("chat = %v, message = %v", c, m)
	}
	found := Must(e.FindGifs(ctx, &v1.FindGifsRequest{Query: " train "}))(t).Gifs
	if len(found) != 1 || !Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).HasGifs {
		t.Fatalf("found = %v", found)
	}
	address := func() string { return e.URL + "/gifs/" + found[0].Id }
	for _, a := range []string{address(), address() + "?full"} {
		if got := status(t, e.HTTP, a, ""); got != http.StatusOK {
			t.Errorf("%s = %d", a, got)
		}
	}
	if got := status(t, e.HTTP, e.URL+"/gifs/none", ""); got != http.StatusNotFound {
		t.Errorf("an unknown GIF = %d", got)
	}
	if got := status(t, http.DefaultClient, address(), ""); got != http.StatusUnauthorized {
		t.Errorf("a GIF without a login = %d", got)
	}
	_, err := e.FindGifs(ctx, &v1.FindGifsRequest{Query: strings.Repeat("x", 300)})
	wantCode(t, err, connect.CodeInvalidArgument)

	e.Gifs = gifs.Broken()
	e.Restart()
	_, err = e.FindGifs(ctx, &v1.FindGifsRequest{})
	wantCode(t, err, connect.CodeUnavailable)
	if got := status(t, e.HTTP, address(), ""); got != http.StatusBadGateway {
		t.Errorf("a service with a problem = %d", got)
	}
	e.Gifs = nil
	e.Restart()
	_, err = e.FindGifs(ctx, &v1.FindGifsRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if got := status(t, e.HTTP, address(), ""); got == http.StatusOK || Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).HasGifs {
		t.Errorf("a hub without a key gives GIFs: %d", got)
	}
}

// The assistant learns what a card says, but no place and no number.
func TestAssistantReadsACard(t *testing.T) {
	t.Parallel()
	e := Start(t)
	prompt, _ := digestServer(t, e, "ok")
	sam := mergedFriend(t, e)
	for _, c := range []*v1.Card{dinner(), lunch(false), {Contacts: []*v1.SharedContact{{Name: "Zoe", Phones: []string{"+33600000009"}}}}} {
		receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Card: c})
	}
	Must(e.DraftReply(t.Context(), &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: sam}, Network: "whatsapp"}))(t)
	got := prompt()
	if !strings.Contains(got, "[Event: Dinner, ") || !strings.Contains(got, "[Poll: Lunch? (Pizza / Soup)]") || !strings.Contains(got, "[Contact: Zoe]") || strings.Contains(got, "Long Road") || strings.Contains(got, "0009") {
		t.Errorf("prompt = %q", got)
	}
}

// Your own message in a team has no network, but a group has only one.
func TestOwnCardInAGroupNamesItsNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	group := Must(e.Fake.CreateGroup(t.Context(), &v1.CreateGroupRequest{Network: "slack", Title: "Office", Members: []*v1.FakeContact{{Address: "U0CAROL", Name: "Carol"}}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "slack", GroupId: group, FromAddress: "U0CAROL", Body: "hungry"})
	card := &v1.Card{Poll: &v1.Poll{Question: "Lunch?", Answers: []string{"Soup", "Pizza"}}}
	left(t, e, Must(e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: chatOf(t, e, "Office").GetTeamId(), Card: card}))(t).MessageId)
	if c := chatOf(t, e, "Office"); c.LastNetwork != "slack" || c.LastSender != "You" {
		t.Errorf("chat = %v", c)
	}
}
