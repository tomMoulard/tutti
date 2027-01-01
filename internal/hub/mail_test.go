package hub_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const northlight = "email:me@northlight.example"

var (
	ines    = &v1.FakeContact{Address: "ines@northlight.example", Name: "Inès Carrel"}
	camille = &v1.FakeContact{Address: "camille@roy.example", Name: "Camille Roy"}
	paul    = &v1.FakeContact{Address: "paul@girard.example", Name: "Paul Girard"}
)

// mail simulates an email to the owner, and returns its external ID.
func mail(t *testing.T, e *Env, r *v1.ReceiveRequest, from *v1.FakeContact) string {
	t.Helper()
	r.Network, r.FromAddress, r.FromName = northlight, from.Address, from.Name
	id := Must(e.Fake.Receive(t.Context(), r))(t).ExternalId
	e.Eventually("the mail "+r.Body, func() bool {
		var n int
		return e.Pool.QueryRow(t.Context(), "SELECT count(*) FROM message WHERE external_id = $1", id).Scan(&n) == nil && n == 1
	})
	return id
}

func mailChats(t *testing.T, e *Env) []*v1.Chat {
	t.Helper()
	var out []*v1.Chat
	for _, c := range Must(e.ListChats(t.Context(), &v1.ListChatsRequest{}))(t).Chats {
		if len(c.People) > 0 {
			out = append(out, c)
		}
	}
	return out
}

func people(list []*v1.Receiver) string {
	out := make([]string, len(list))
	for i, r := range list {
		if out[i] = r.Name; r.Address == "" {
			out[i] = "me"
		}
		if r.Copy {
			out[i] += " (copy)"
		}
	}
	return strings.Join(out, ", ")
}

func lastSent(t *testing.T, e *Env, count int) *v1.SentMessage {
	t.Helper()
	var all []*v1.SentMessage
	e.Eventually("a mail leaves", func() bool {
		all = Must(e.Fake.ListSent(t.Context(), &v1.ListSentRequest{}))(t).Messages
		return len(all) == count
	})
	return all[count-1]
}

func startMail(t *testing.T) *Env {
	t.Helper()
	e := Start(t)
	Must(e.Fake.AddAccount(t.Context(), &v1.AddAccountRequest{Network: "email", Address: "me@northlight.example"}))(t)
	return e
}

func TestMailWithManyPeople(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	ctx := t.Context()
	lease := mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", Copy: []*v1.FakeContact{camille}}, ines)
	chats := mailChats(t, e)
	if len(chats) != 1 || chats[0].Title != "Inès Carrel, Camille Roy" || chats[0].Subject != "Lease" {
		t.Fatalf("chats = %v", chats)
	}
	id := chats[0].GetTeamId()
	get := func() *v1.GetTeamChatResponse { return Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: id}))(t) }
	c := get()
	if m := c.Messages[0]; m.Subject != "Lease" || people(m.Receivers) != "me, Camille Roy (copy)" || m.SenderAddress != ines.Address {
		t.Errorf("mail = %v", m)
	}
	if m := c.Teams[0].Mail; people(m.Everyone) != "Inès Carrel, Camille Roy (copy)" || m.Company != "Northlight" || m.SenderAddress != ines.Address {
		t.Errorf("mail team = %v", m)
	}
	for _, m := range c.Teams[0].Members {
		if m.Outside != (m.Address == camille.Address) || m.New || m.JoinedAt != nil {
			t.Errorf("member = %v", m)
		}
	}

	// Everyone gets an answer when the user selects nobody.
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: id, Body: "Thank you"}))(t)
	s := lastSent(t, e, 1)
	if strings.Join(s.To, ",") != ines.Address+","+camille.Address || strings.Join(s.Copy, ",") != camille.Address || s.ReplyTo != lease || s.Subject != "Lease" {
		t.Errorf("sent = %v", s)
	}

	// An answer to one person is in this chat, and in the chat with the person.
	private := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: id, Body: "Is this normal?", Receivers: []*v1.Receiver{{Address: ines.Address}}}))(t).MessageId
	if s = lastSent(t, e, 2); strings.Join(s.To, ",") != ines.Address {
		t.Errorf("sent = %v", s)
	}
	person := personOf(t, e, ines.Name)
	c = get()
	if m := c.Messages[2]; m.OnlyPersonId != person || people(m.Receivers) != ines.Name {
		t.Errorf("private = %v", m)
	}
	if m := chat(t, e, person).Messages; len(m) != 1 || m[0].Id != private || m[0].TeamId != id || m[0].Subject != "Lease" {
		t.Errorf("chat with the person = %v", m)
	}
	if m := chat(t, e, personOf(t, e, camille.Name)).Messages; len(m) != 0 {
		t.Errorf("the other person has %v", m)
	}
	if m := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person, Networks: []string{"sms"}}))(t).Messages; len(m) != 0 {
		t.Errorf("the filter of a different network shows %v", m)
	}
	// The next answer goes to everyone again, and it does not name the private one.
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: id, Body: "I agree"}))(t)
	sent := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages
	if s = lastSent(t, e, 3); len(s.To) != 2 || s.ReplyTo != sent[0].ExternalId {
		t.Errorf("sent = %v", s)
	}

	// A hidden chat keeps its private answer also in the chat with the person.
	hide(t, e, id)
	if m := chat(t, e, person).Messages; len(m) != 0 {
		t.Errorf("the hidden answer shows: %v", m)
	}
}

// The people of an email have the order of its first email, also when Tutti met
// them in a different order, and the person who started it stays its sender.
func TestPeopleOfAMailHaveItsOrder(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	priya := &v1.FakeContact{Address: "priya@northlight.example", Name: "Priya Raman"}
	theo := &v1.FakeContact{Address: "theo@northlight.example", Name: "Theo Okafor"}
	for _, known := range []*v1.FakeContact{camille, ines, theo} {
		mail(t, e, &v1.ReceiveRequest{Subject: "Hello", Body: "Hi"}, known)
	}
	start := mail(t, e, &v1.ReceiveRequest{Subject: "Moving day", Body: "Friday?", To: []*v1.FakeContact{theo}, Copy: []*v1.FakeContact{ines, camille}}, priya)
	check := func(step, title, from, only, everyone string) string {
		t.Helper()
		c := mailChats(t, e)[0]
		m := Must(e.GetTeamChat(t.Context(), &v1.GetTeamChatRequest{TeamId: c.GetTeamId()}))(t).Teams[0].Mail
		if c.Title != title || m.SenderAddress != from || m.OnlyAddress != only || people(m.Everyone) != everyone || m.You == nil || m.You.Copy {
			t.Errorf("%s: %s, %v", step, c.Title, m)
		}
		return c.GetTeamId()
	}
	everyone := "Priya Raman, Theo Okafor, Inès Carrel (copy), Camille Roy (copy)"
	check("the first email", "Priya Raman, Theo Okafor +2", priya.Address, priya.Address, everyone)
	mail(t, e, &v1.ReceiveRequest{Subject: "Moving day", ReplyTo: start, Body: "I come.", To: []*v1.FakeContact{priya}, Copy: []*v1.FakeContact{camille, theo}}, ines)
	id := check("an answer", "Priya Raman, Theo Okafor +2", priya.Address, priya.Address, everyone)

	mail(t, e, &v1.ReceiveRequest{Subject: "Moving day", ReplyTo: start, Body: "I have a van.", To: []*v1.FakeContact{priya, theo, ines, camille}}, paul)
	check("a new person", "Priya Raman, Theo Okafor +3", paul.Address, paul.Address, "Paul Girard, "+everyone)
	Must(e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: id, Body: "Thank you all"}))(t)
	lastSent(t, e, 1)
	check("after an answer to the new person", "Priya Raman, Theo Okafor +3", priya.Address, priya.Address, everyone+", Paul Girard")
}

func TestHiddenCopyOfAMailNamesNoOwner(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", Copy: []*v1.FakeContact{camille}, HiddenCopy: true}, ines)
	id := mailChats(t, e)[0].GetTeamId()
	m := Must(e.GetTeamChat(t.Context(), &v1.GetTeamChatRequest{TeamId: id}))(t).Teams[0].Mail
	if m.You != nil || people(m.Everyone) != "Inès Carrel, Camille Roy (copy)" {
		t.Errorf("mail = %v", m)
	}
}

func TestOwnerStartsAMail(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", Copy: []*v1.FakeContact{camille}}, ines)
	id := mailChats(t, e)[0].GetTeamId()
	changeSettings(t, e, func(s *v1.Settings) { s.NewEmail = true })
	Must(e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: id, Body: "The keys"}))(t)
	keys := lastSent(t, e, 1).ExternalId
	mail(t, e, &v1.ReceiveRequest{Subject: "The keys", ReplyTo: keys, Body: "I have them.", To: []*v1.FakeContact{ines}}, camille)
	m := Must(e.GetTeamChat(t.Context(), &v1.GetTeamChatRequest{TeamId: id}))(t).Teams[0].Mail
	if m.SenderAddress != "" || m.OnlyAddress != camille.Address || people(m.Everyone) != "Inès Carrel, Camille Roy (copy)" {
		t.Errorf("mail = %v", m)
	}
}

func TestAnswersOfAMailAreInItsChat(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	ctx := t.Context()
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", Copy: []*v1.FakeContact{camille}}, ines)
	id := mailChats(t, e)[0].GetTeamId()
	get := func() []*v1.Message {
		return Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: id}))(t).Messages
	}
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: id, Body: "One month is enough", ReplyTo: get()[0].Id}))(t)
	if got := bodies(get()); got != "Lease\n\nHere is the lease.|One month is enough" {
		t.Errorf("the chat has %s", got)
	}

	// The answers from before this version were only in the thread.
	if _, err := e.Pool.Exec(ctx, "UPDATE message SET also_in_chat = false"); err != nil {
		t.Fatal(err)
	}
	migrateAgain(t, e, "mail_answers")
	if got := bodies(get()); got != "Lease\n\nHere is the lease.|One month is enough" {
		t.Errorf("after the update, the chat has %s", got)
	}
}

func hide(t *testing.T, e *Env, team string) {
	t.Helper()
	ctx := t.Context()
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "correct horse"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_TeamId{TeamId: team}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	Must(e.Lock(ctx, &v1.LockRequest{}))(t)
}

func TestPeopleJoinAndLeaveAMail(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	ctx := t.Context()
	lease := mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", To: []*v1.FakeContact{camille}}, ines)
	id := mailChats(t, e)[0].GetTeamId()
	team := func() *v1.Team { return Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: id}))(t).Teams[0] }

	added := mail(t, e, &v1.ReceiveRequest{Subject: "Lease of the flat", ReplyTo: lease, Body: "I add Paul.", To: []*v1.FakeContact{ines}, Copy: []*v1.FakeContact{paul}}, camille)
	chats := mailChats(t, e)
	if len(chats) != 1 || chats[0].GetTeamId() != id || chats[0].Subject != "Lease of the flat" || len(chats[0].People) != 3 {
		t.Fatalf("chats = %v", chats)
	}
	c := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: id}))(t)
	if got := bodies(c.Messages); got != "Lease\n\nHere is the lease.|Camille Roy added Paul Girard|I add Paul." {
		t.Errorf("messages = %q", got)
	}
	if n := c.Messages[1]; !n.Notice || n.Unread || n.SenderName != camille.Name {
		t.Errorf("notice = %v", n)
	}
	if m := c.Messages[2]; m.ReplyTo.GetMessageId() != c.Messages[0].Id {
		t.Errorf("the answer has no question: %v", m)
	}
	last := func() *v1.TeamMember { m := team().Members; return m[len(m)-1] }
	if m := last(); m.Name != paul.Name || !m.New || !m.Outside || m.AddedBy != camille.Name || m.JoinedAt == nil {
		t.Errorf("new member = %v", m)
	}

	// Without Paul, the mail is still in this chat, and the next answer is not for Paul.
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", ReplyTo: added, Body: "Without Paul.", To: []*v1.FakeContact{camille}}, ines)
	if chats = mailChats(t, e); len(chats) != 1 {
		t.Fatalf("chats = %v", chats)
	}
	if got := people(team().Mail.Everyone); got != "Inès Carrel, Camille Roy" {
		t.Errorf("everyone = %s", got)
	}

	// The user can add a person who is not in Tutti yet.
	r := &v1.SendTeamMessageRequest{TeamId: id, Body: "Hello all", Receivers: []*v1.Receiver{{Address: ines.Address}, {Address: "New@Person.example", Name: "New Person", Copy: true}}}
	Must(e.SendTeamMessage(ctx, r))(t)
	if s := lastSent(t, e, 1); strings.Join(s.To, ",") != ines.Address+",new@person.example" || len(s.Copy) != 1 {
		t.Errorf("sent = %v", s)
	}
	personOf(t, e, "new@person.example")
	if !last().New {
		t.Error("Paul is not new after an answer that he did not get")
	}
	if got := people(team().Mail.Everyone); got != "Inès Carrel, Camille Roy" {
		t.Errorf("everyone after an answer to others = %s", got)
	}

	// Other people, and an answer to the user only, are different chats.
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", ReplyTo: lease, Body: "With a friend.", To: []*v1.FakeContact{{Address: "z@z.example", Name: "Zoe"}}}, ines)
	if chats = mailChats(t, e); len(chats) != 2 {
		t.Errorf("chats = %v", chats)
	}
	mail(t, e, &v1.ReceiveRequest{ReplyTo: lease, Body: "Only for you."}, ines)
	if m := chat(t, e, personOf(t, e, ines.Name)).Messages; len(m) != 1 || m[0].Body != "Only for you." || m[0].ReplyTo != nil {
		t.Errorf("chat with the person = %v", m)
	}
}

func TestActivityHasThePeopleAndTheSubjectOfAnEmail(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	lease := mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", Copy: []*v1.FakeContact{camille}}, ines)
	Must(e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: mailChats(t, e)[0].GetTeamId(), Body: "Thank you"}))(t)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", ReplyTo: lease, Body: "And the keys", Copy: []*v1.FakeContact{camille}}, ines)
	if a := activity(t, e, v1.ActivityKind_ACTIVITY_KIND_THREAD).Items; len(a) != 1 || a[0].Title != "Inès Carrel, Camille Roy" || a[0].Subject != "Lease" {
		t.Errorf("activity = %v", a)
	}
}

// The names of the contacts are private, and each receiver sees the header.
func TestMailHasNoNameOfTheContacts(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	ctx := t.Context()
	plain := &v1.FakeContact{Address: "zed@quiet.example"}
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here", To: []*v1.FakeContact{plain}}, ines)
	for address, name := range map[string]string{ines.Address: "Difficult Landlord", plain.Address: "Secret Friend"} {
		Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: &v1.Contact{FirstName: name, Emails: []string{address}}}))(t)
	}
	id := mailChats(t, e)[0].GetTeamId()
	everyone := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: id}))(t).Teams[0].Mail.Everyone
	if got := people(everyone); got != "Difficult Landlord, Secret Friend" {
		t.Errorf("everyone = %s", got)
	}
	for i := range 2 { // The first answer must not store the name for the second one.
		Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: id, Body: "Fine", Receivers: everyone}))(t)
		if s := lastSent(t, e, i+1); strings.Join(s.Names, ",") != ines.Name+","+plain.Address {
			t.Errorf("names in the mail = %v", s.Names)
		}
	}
}

func TestMailReceiversThatAreNotValid(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here", To: []*v1.FakeContact{camille}}, ines)
	id := mailChats(t, e)[0].GetTeamId()
	many := make([]*v1.Receiver, 26)
	for name, list := range map[string][]*v1.Receiver{
		"no address": {{Name: "Ann"}}, "two times": {{Address: "a@b.example"}, {Address: "A@b.example"}}, "too many": many,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: id, Body: "x", Receivers: list})
			wantCode(t, err, connect.CodeInvalidArgument)
		})
	}
	g := Must(e.Fake.CreateGroup(t.Context(), &v1.CreateGroupRequest{Network: "slack", Title: "Office", Members: []*v1.FakeContact{{Address: "U1", Name: "Dan"}}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U1", GroupId: g, Body: "Hello"})
	var slack string
	if err := e.Pool.QueryRow(t.Context(), "SELECT id FROM team WHERE name = 'Office'").Scan(&slack); err != nil {
		t.Fatal(err)
	}
	_, err := e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: slack, Body: "x", Receivers: []*v1.Receiver{{Address: "a@b.example"}}})
	wantCode(t, err, connect.CodeInvalidArgument)
}

// An email from before Tutti kept the receivers goes to all its members.
func TestOldMailGoesToItsMembers(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here", To: []*v1.FakeContact{camille}}, ines)
	if _, err := e.Pool.Exec(t.Context(), "DELETE FROM message_receiver"); err != nil {
		t.Fatal(err)
	}
	id := mailChats(t, e)[0].GetTeamId()
	Must(e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: id, Body: "Fine"}))(t)
	if s := lastSent(t, e, 1); len(s.To) != 2 {
		t.Errorf("sent = %v", s)
	}
}

func TestMailTellsADatabaseProblem(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here", To: []*v1.FakeContact{camille}}, ines)
	id := mailChats(t, e)[0].GetTeamId()
	EachFault(t, func() func(context.Context) error { return run1(e.Hub.ListChats, &v1.ListChatsRequest{}) })
	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.GetTeamChat, &v1.GetTeamChatRequest{TeamId: id})
	})
	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.SendTeamMessage, &v1.SendTeamMessageRequest{TeamId: id, Body: "x", Receivers: []*v1.Receiver{{Address: ines.Address}}})
	}, "GetMessageTarget")
}
