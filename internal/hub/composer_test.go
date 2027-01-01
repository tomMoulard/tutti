package hub_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestLaterMessageAsksAgain(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := mergedFriend(t, e)
	send := func(network, body string, in time.Duration) string {
		r := &v1.SendMessageRequest{PersonId: sam, Network: network, Body: body}
		if in > 0 {
			r.SendAt = timestamppb.New(time.Now().Add(in))
		}
		return Must(e.SendMessage(ctx, r))(t).MessageId
	}
	stays := send("whatsapp", "Happy birthday!", 2*time.Second)
	seen := send("whatsapp", "See you there", 2*time.Second)
	send("sms", "Happy birthday, I could not wait", 0)
	// A change after the new message is an answer to the question.
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: seen, Body: "See you tonight"}))(t)

	var failed *v1.Delivery
	e.Eventually("the message stays here", func() bool {
		m := chat(t, e, sam).Messages
		i := slices.IndexFunc(m, func(m *v1.Message) bool { return m.Id == stays })
		if i < 0 {
			return false
		}
		failed = m[i].Deliveries[0]
		return failed.Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED
	})
	if !strings.Contains(failed.Error, "You wrote in this chat after you planned this message") {
		t.Errorf("error = %q", failed.Error)
	}
	e.Eventually("the message that the user changed", func() bool { return slices.Contains(e.Sent(), "whatsapp:See you tonight") })
	if slices.Contains(e.Sent(), "whatsapp:Happy birthday!") {
		t.Errorf("sent = %v", e.Sent())
	}
	Must(e.RetryDelivery(ctx, &v1.RetryDeliveryRequest{DeliveryId: failed.Id}))(t)
	e.Eventually("the message after the answer of the user", func() bool { return slices.Contains(e.Sent(), "whatsapp:Happy birthday!") })
}

func TestLaterMessageKnowsWhenTheUserWrote(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	undo := func(seconds int32) { changeSettings(t, e, func(s *v1.Settings) { s.UndoSendSeconds = seconds }) }
	send := func(person, body string, in time.Duration) string {
		r := &v1.SendMessageRequest{PersonId: person, Network: "sms", Body: body}
		if in > 0 {
			r.SendAt = timestamppb.New(time.Now().Add(in))
		}
		return Must(e.SendMessage(ctx, r))(t).MessageId
	}
	bob, dan, eve := e.Receive("sms", "+33600000003", "Bob", "b"), e.Receive("sms", "+33600000004", "Dan", "d"), e.Receive("sms", "+33600000005", "Eve", "e")

	// The new message still waits for its undo time when the planned one is due.
	afterNew := send(bob, "Happy birthday!", 2*time.Second)
	undo(60)
	send(bob, "Happy birthday, I could not wait", 0)

	// The user planned a message after the new one, which leaves later.
	undo(2)
	send(dan, "The first one", 0)
	send(dan, "The second one", 4*time.Second)

	// The user sends a planned message at once.
	early := send(eve, "See you there", time.Hour)
	afterEarly := send(eve, "Are you there?", 2*time.Second)
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: early, SendNow: true}))(t)

	for person, id := range map[string]string{bob: afterNew, eve: afterEarly} {
		e.Eventually("the planned message asks", func() bool {
			return slices.ContainsFunc(chat(t, e, person).Messages, func(m *v1.Message) bool {
				return m.Id == id && strings.HasPrefix(m.Deliveries[0].Error, "You wrote in this chat")
			})
		})
	}
	e.Eventually("the message that is newer than the answer", func() bool { return slices.Contains(e.Sent(), "sms:The second one") })
}

func TestMailContinuesTheSelectedDiscussion(t *testing.T) {
	t.Parallel()
	e, ctx := startMail(t), t.Context()
	plans := mail(t, e, &v1.ReceiveRequest{Subject: "Floor plans", Body: "Here they are."}, ines)
	mail(t, e, &v1.ReceiveRequest{Subject: "Moving day", Body: "Friday?"}, ines)
	person := personOf(t, e, ines.Name)
	threads := func() []*v1.MailThread { return chat(t, e, person).MailThreads }
	subjects := func() string {
		var out []string
		for _, x := range threads() {
			out = append(out, x.Subject)
		}
		return strings.Join(out, "|")
	}
	if got := subjects(); got != "Moving day|Floor plans" {
		t.Fatalf("discussions = %s", got)
	}
	request := func(change func(*v1.SendMessageRequest)) *v1.SendMessageRequest {
		r := &v1.SendMessageRequest{PersonId: person, Network: "email", Body: "The second one"}
		change(r)
		return r
	}
	older := threads()[1]
	id := Must(e.SendMessage(ctx, request(func(r *v1.SendMessageRequest) { r.ThreadId = older.Id })))(t).MessageId
	if s := lastSent(t, e, 1); s.ReplyTo != plans || s.NewThread || s.Subject != "Floor plans" {
		t.Errorf("sent = %v", s)
	}
	if m := byID(t, e, id); m.ThreadId != older.Id || m.ReplyTo != nil || !strings.Contains(bodies(chat(t, e, person).Messages), m.Body) {
		t.Errorf("message = %v", m)
	}
	if got := subjects(); got != "Floor plans|Moving day" {
		t.Errorf("discussions after the answer = %s", got)
	}

	Must(e.SendMessage(ctx, request(func(r *v1.SendMessageRequest) { r.NewEmail, r.Subject = true, " The \n keys " })))(t)
	if s := lastSent(t, e, 2); s.ReplyTo != "" || !s.NewThread || s.Subject != "The keys" || s.Body != "The second one" {
		t.Errorf("sent = %v", s)
	}
	Must(e.SendMessage(ctx, request(func(r *v1.SendMessageRequest) { r.NewEmail = true })))(t)
	if s := lastSent(t, e, 3); s.Subject != "The second one" {
		t.Errorf("sent = %v", s)
	}
	if got := subjects(); got != "The second one|The keys|Floor plans|Moving day" {
		t.Errorf("discussions after the new emails = %s", got)
	}

	for name, change := range map[string]func(*v1.SendMessageRequest){
		"a subject on a different network": func(r *v1.SendMessageRequest) { r.Network, r.NewEmail = "sms", true },
		"a new email that answers":         func(r *v1.SendMessageRequest) { r.NewEmail, r.ThreadId = true, older.Id },
		"no text":                          func(r *v1.SendMessageRequest) { r.NewEmail, r.Body = true, " " },
		"no subject": func(r *v1.SendMessageRequest) {
			r.NewEmail, r.Body, r.Place = true, "", &v1.Place{Latitude: 48.8, Longitude: 2.3}
		},
		"a long subject": func(r *v1.SendMessageRequest) { r.NewEmail, r.Subject = true, strings.Repeat("a", 301) },
	} {
		if _, err := e.SendMessage(ctx, request(change)); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	e.Receive("slack", "U0CAROL", "Carol", "c")
	_, err := e.SendMessage(ctx, request(func(r *v1.SendMessageRequest) { r.ThreadId = "nothing" }))
	wantCode(t, err, connect.CodeNotFound)
}

func TestNewMailWithOnlyAFile(t *testing.T) {
	t.Parallel()
	e, ctx := startMail(t), t.Context()
	mail(t, e, &v1.ReceiveRequest{Subject: "Floor plans", Body: "Here they are."}, ines)
	lease, _ := upload(t, e, "lease.pdf", "a lease")
	r := &v1.SendMessageRequest{PersonId: personOf(t, e, ines.Name), Network: "email", NewEmail: true, AttachmentIds: []string{lease}}
	id := Must(e.SendMessage(ctx, r))(t).MessageId
	if s := lastSent(t, e, 1); !s.NewThread || s.Subject != "lease.pdf" {
		t.Errorf("sent = %v", s)
	}
	if m := byID(t, e, id); m.Subject != "lease.pdf" || m.ThreadId != "" {
		t.Errorf("message = %v", m)
	}
}

// An answer to the sender only has no other mark. A different person alone is
// one of some people. The app tells who the sender is, because the same people
// can have many discussions.
func TestMailToOnePerson(t *testing.T) {
	t.Parallel()
	e, ctx := startMail(t), t.Context()
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", Copy: []*v1.FakeContact{camille, paul}}, ines)
	team := mailChats(t, e)[0].GetTeamId()
	check := func(name, replyTo string, sender *string, to *v1.FakeContact, onlySome bool) {
		t.Helper()
		r := &v1.SendTeamMessageRequest{
			TeamId: team, Body: "Is it true?", ReplyTo: replyTo, OnlyAddress: sender, Receivers: []*v1.Receiver{{Address: to.Address}},
		}
		m := byID(t, e, Must(e.SendTeamMessage(ctx, r))(t).MessageId)
		if m.OnlyPersonId == "" || m.OnlySome != onlySome {
			t.Errorf("%s: %v", name, m)
		}
	}
	nobody := ""
	check("to the sender", "", nil, ines, false)
	check("to a different person", "", nil, camille, true)
	check("without a sender", "", &nobody, ines, true)
	lastSent(t, e, 3)

	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", ReplyTo: lastSent(t, e, 3).ExternalId, Body: "Yes.", To: []*v1.FakeContact{ines, paul}}, camille)
	messages := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t).Messages
	yes := messages[len(messages)-1]
	check("to the author of a quoted answer", yes.Id, &camille.Address, camille, false)
	check("to the sender, and not to the author", yes.Id, &camille.Address, ines, true)
	check("to the author of the last answer", yes.Id, &ines.Address, camille, true)
	check("to the sender of the discussion", yes.Id, &ines.Address, ines, false)
}

func TestMailToSomeOfThePeople(t *testing.T) {
	t.Parallel()
	e, ctx := startMail(t), t.Context()
	lease := mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", Copy: []*v1.FakeContact{camille, paul}}, ines)
	team := mailChats(t, e)[0].GetTeamId()
	send := func(body string, to ...*v1.Receiver) *v1.Message {
		id := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: body, Receivers: to}))(t).MessageId
		return byID(t, e, id)
	}
	two := []*v1.Receiver{{Address: ines.Address}, {Address: paul.Address}}
	if m := send("Camille asks too much", two...); !m.OnlySome || m.OnlyPersonId != "" || len(m.Receivers) != 2 {
		t.Errorf("the answer to two people = %v", m)
	}
	lastSent(t, e, 1)
	if m := send("Thank you"); m.OnlySome {
		t.Errorf("the answer to everyone = %v", m)
	}
	if s := lastSent(t, e, 2); s.ReplyTo != lease {
		t.Errorf("the answer to everyone names the one to two people: %v", s)
	}

	// The assistant writes for everyone, so it does not read it.
	permitDrafts(t, e)
	prompt, _ := digestServer(t, e, "Yes.")
	target := &v1.DraftReplyRequest_TeamId{TeamId: team}
	root := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t).Messages[0].Id
	for _, thread := range []string{"", root} {
		Must(e.DraftReply(ctx, &v1.DraftReplyRequest{Target: target, ThreadId: thread}))(t)
		if p := prompt(); !strings.Contains(p, "Thank you") || strings.Contains(p, "too much") {
			t.Errorf("prompt = %s", p)
		}
	}
}

func TestMailToSomeIsNotForTheOthers(t *testing.T) {
	t.Parallel()
	e, ctx := startMail(t), t.Context()
	lease := mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", To: []*v1.FakeContact{camille}}, ines)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", ReplyTo: lease, Body: "I add Paul.", To: []*v1.FakeContact{ines, paul}}, camille)
	team := mailChats(t, e)[0].GetTeamId()
	get := func() *v1.GetTeamChatResponse {
		return Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t)
	}
	send := func(body string, to ...*v1.FakeContact) *v1.Message {
		r := &v1.SendTeamMessageRequest{TeamId: team, Body: body}
		for _, c := range to {
			r.Receivers = append(r.Receivers, &v1.Receiver{Address: c.Address})
		}
		return byID(t, e, Must(e.SendTeamMessage(ctx, r))(t).MessageId)
	}
	isNew := func() bool {
		return slices.ContainsFunc(get().Teams[0].Members, func(m *v1.TeamMember) bool { return m.Name == paul.Name && m.New })
	}
	newEmail := func(on bool) { changeSettings(t, e, func(s *v1.Settings) { s.NewEmail = on }) }

	newEmail(true)
	aside := send("Who is Paul?", ines, camille)
	if !isNew() {
		t.Error("Paul is not new after an answer that he did not get")
	}
	newEmail(false)
	if m := send("Hello Paul", ines, paul); m.ThreadId == aside.Id || m.ThreadId == "" {
		t.Errorf("the next email continues the one to some of the people: %v", m)
	}
	if isNew() {
		t.Error("Paul is still new after an answer that he got")
	}
}

func TestDraftReplyReadsOneThread(t *testing.T) {
	t.Parallel()
	e, ctx := startMail(t), t.Context()
	plans := mail(t, e, &v1.ReceiveRequest{Subject: "Floor plans", Body: "Here they are."}, ines)
	mail(t, e, &v1.ReceiveRequest{Subject: "Moving day", Body: "Friday?"}, ines)
	mail(t, e, &v1.ReceiveRequest{Subject: "Floor plans", Body: "Which one?", ReplyTo: plans}, ines)
	person := personOf(t, e, ines.Name)
	permitDrafts(t, e)
	prompt, _ := digestServer(t, e, "The second one.")
	r := &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: person}, Network: "email", ThreadId: chat(t, e, person).MailThreads[0].Id}
	Must(e.DraftReply(ctx, r))(t)
	if p := prompt(); !strings.Contains(p, "Here they are.") || !strings.Contains(p, "Which one?") || strings.Contains(p, "Friday?") {
		t.Errorf("prompt = %s", p)
	}
	Must(e.Pool.Exec(ctx, "UPDATE message SET author_deleted_at = now() WHERE body LIKE '%Here they are.'"))(t)
	Must(e.DraftReply(ctx, r))(t)
	if p := prompt(); strings.Contains(p, "Here they are.") {
		t.Errorf("a model got a message that its author deleted: %s", p)
	}
	r.ThreadId = "nothing"
	_, err := e.DraftReply(ctx, r)
	wantCode(t, err, connect.CodeNotFound)
	r.ThreadId, _ = receive(t, e, carol("On a different network"))
	_, err = e.DraftReply(ctx, r)
	wantCode(t, err, connect.CodeInvalidArgument)
}
