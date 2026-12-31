package hub_test

import (
	"fmt"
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

// say sends a message, and waits until it left.
func say(t *testing.T, e *Env, r *v1.SendMessageRequest) *v1.Message {
	t.Helper()
	id := Must(e.SendMessage(t.Context(), r))(t).MessageId
	return left(t, e, id)
}

func left(t *testing.T, e *Env, id string) *v1.Message {
	t.Helper()
	e.Eventually("the message left", func() bool {
		var waits int
		err := e.Pool.QueryRow(t.Context(), "SELECT count(*) FROM delivery WHERE message_id = $1 AND status IN ('queued', 'sending')", id).Scan(&waits)
		return err == nil && waits == 0
	})
	return byID(t, e, id)
}

func byID(t *testing.T, e *Env, id string) *v1.Message {
	t.Helper()
	for _, m := range Must(e.GetThread(t.Context(), &v1.GetThreadRequest{MessageId: id}))(t).Messages {
		if m.Id == id {
			return m
		}
	}
	t.Fatalf("no message %s", id)
	return nil
}

func breaks(t *testing.T, e *Env, network, problem string) {
	t.Helper()
	Must(e.Fake.SetBehavior(t.Context(), &v1.SetBehaviorRequest{Network: network, SendError: problem}))(t)
}

func TestEditMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	edit := func(id, body string) error {
		_, err := e.EditMessage(ctx, &v1.EditMessageRequest{MessageId: id, Body: body})
		return err
	}
	m := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "at nien"})
	if !m.CanEdit || !m.CanDeleteForEveryone {
		t.Fatalf("message = %v", m)
	}
	for _, body := range []string{"at nine", "at nine"} { // The second one changes nothing.
		if err := edit(m.Id, body); err != nil {
			t.Fatal(err)
		}
	}
	if m := byID(t, e, m.Id); m.Body != "at nine" || !m.Edited || m.EditedAt == nil {
		t.Errorf("message = %v", m)
	}
	if got := strings.Join(signals(t, e), "|"); got != "whatsapp edit direct:+33600000002 at nine" {
		t.Errorf("signals = %s", got)
	}

	// The network refuses, so Tutti keeps the old text.
	breaks(t, e, "whatsapp", "no network")
	err := edit(m.Id, "at ten")
	wantCode(t, err, connect.CodeUnavailable)
	if !strings.Contains(err.Error(), "WhatsApp refused: no network") || byID(t, e, m.Id).Body != "at nine" {
		t.Errorf("error = %v", err)
	}
	breaks(t, e, "whatsapp", "")

	// Each network has its own time.
	if _, err := e.Pool.Exec(ctx, "UPDATE message SET sent_at = now() - interval '16 minutes' WHERE id = $1", m.Id); err != nil {
		t.Fatal(err)
	}
	if m := byID(t, e, m.Id); m.CanEdit || !m.CanDeleteForEveryone {
		t.Errorf("an old message = %v", m)
	}
	wantCode(t, edit(m.Id, "at ten"), connect.CodeFailedPrecondition)

	// A file, an SMS, and a message that did not leave have no new text.
	file, _ := upload(t, e, "a.txt", "a")
	if m := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "see", AttachmentIds: []string{file}}); m.CanEdit || !m.CanDeleteForEveryone {
		t.Errorf("a file = %v", m)
	}
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	if m := say(t, e, &v1.SendMessageRequest{PersonId: bob, Network: "sms", Body: "x"}); m.CanEdit || m.CanDeleteForEveryone {
		t.Errorf("an SMS = %v", m)
	}

	// The user wrote this one on the phone.
	peer := &connector.Contact{Address: "+33600000002"}
	if err := e.Hub.Ingest(ctx, "whatsapp", connector.MessageReceived{Conversation: connector.Conversation{ID: "direct:+33600000002", Peer: peer}, ExternalID: "phone", Body: "form my phone", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := edit(last(t, e, person).Id, "from my phone"); err != nil {
		t.Fatal(err)
	}
	if m := last(t, e, person); m.Body != "from my phone" || len(m.Deliveries) != 0 {
		t.Errorf("message = %v", m)
	}
}

// officeTeam is a relay with a person on WhatsApp and a person on Slack.
func officeTeam(t *testing.T, e *Env) *v1.Team {
	t.Helper()
	members := []*v1.TeamMemberInput{{PersonId: e.Receive("whatsapp", "+33600000002", "Alice", "a")}, {PersonId: e.Receive("slack", "U0CAROL", "Carol", "c")}}
	team := Must(e.CreateTeam(t.Context(), &v1.CreateTeamRequest{Name: "Trip", Members: members, AcceptRelay: true}))(t).Team
	e.Eventually("notices", func() bool { return len(e.Sent()) == 2 })
	return team
}

func TestEditInARelay(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team := officeTeam(t, e)
	write := func(body string) *v1.Message {
		return left(t, e, Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: body}))(t).MessageId)
	}
	m := write("at nine")
	Must(e.EditMessage(ctx, &v1.EditMessageRequest{MessageId: m.Id, Body: "at ten"}))(t)
	got := slices.Sorted(slices.Values(signals(t, e)))
	if len(got) != 2 || !strings.HasPrefix(got[0], "slack edit ") || !strings.HasPrefix(got[1], "whatsapp edit ") || !strings.HasSuffix(got[0], " at ten") || !strings.HasSuffix(got[1], " at ten") {
		t.Errorf("signals = %v", got)
	}

	// One network refuses. The error tells who has the new text, and the second
	// try gives it to all.
	places := byID(t, e, m.Id).Deliveries
	breaks(t, e, places[1].Network, "no network")
	_, err := e.EditMessage(ctx, &v1.EditMessageRequest{MessageId: m.Id, Body: "at noon"})
	wantCode(t, err, connect.CodeUnavailable)
	if !strings.Contains(err.Error(), "refused: no network. The change is only on ") || byID(t, e, m.Id).Body != "at ten" {
		t.Errorf("error = %v", err)
	}
	breaks(t, e, places[1].Network, "")
	Must(e.EditMessage(ctx, &v1.EditMessageRequest{MessageId: m.Id, Body: "at noon"}))(t)
	if m := byID(t, e, m.Id); m.Body != "at noon" {
		t.Errorf("message = %v", m)
	}

	// A message that failed on one network leaves there with the new text.
	breaks(t, e, "slack", "no network")
	m = write("one")
	breaks(t, e, "slack", "")
	Must(e.EditMessage(ctx, &v1.EditMessageRequest{MessageId: m.Id, Body: "two"}))(t)
	i := slices.IndexFunc(m.Deliveries, func(d *v1.Delivery) bool { return d.Network == "slack" })
	Must(e.RetryDelivery(ctx, &v1.RetryDeliveryRequest{DeliveryId: m.Deliveries[i].Id}))(t)
	left(t, e, m.Id)
	if s := sentTo(t, e, "slack"); s.Body != "two" {
		t.Errorf("sent = %v", s)
	}
}

func TestDeleteOnlyInTutti(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("first"))
	id, at := receive(t, e, alice("secret"))
	person := personOf(t, e, "Alice")
	Must(e.StarMessage(ctx, &v1.StarMessageRequest{MessageId: id, Starred: true}))(t)
	Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: id}))(t)

	// The network gives the message again, and then changes it.
	peer := &connector.Contact{Address: "+33600000002", Name: "Alice"}
	for _, x := range []connector.Event{
		connector.MessageReceived{Conversation: connector.Conversation{ID: at.ConversationId, Peer: peer}, Sender: peer, ExternalID: at.ExternalId, Body: "secret", At: time.Now()},
		connector.MessageEdited{ConversationID: at.ConversationId, ExternalID: at.ExternalId, Body: "secret 2", At: time.Now()},
		connector.ReactionChanged{ConversationID: at.ConversationId, ExternalID: at.ExternalId, From: peer, Emoji: "👍", At: time.Now()},
	} {
		if err := e.Hub.Ingest(ctx, "whatsapp", x); err != nil {
			t.Fatal(err)
		}
	}
	if got := bodies(chat(t, e, person).Messages); got != "first" {
		t.Errorf("messages = %s", got)
	}
	if c := chatOf(t, e, "Alice"); c.LastBody != "first" || c.Unread != 1 {
		t.Errorf("chat = %v", c)
	}
	for name, got := range map[string]string{
		"search": fmt.Sprint(Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: "secret"}))(t).Messages), "activity": activity(t, e).String(),
		"starred": Must(e.ListStarredMessages(ctx, &v1.ListStarredMessagesRequest{}))(t).String(),
	} {
		if strings.Contains(got, "secret") || strings.Contains(got, id) {
			t.Errorf("%s = %s", name, got)
		}
	}
	if got := signals(t, e); len(got) != 0 {
		t.Errorf("signals = %v", got)
	}
	_, err := e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: id})
	wantCode(t, err, connect.CodeNotFound)

	// A message that did not leave is not a problem of the chat after this.
	breaks(t, e, "whatsapp", "no network")
	failed := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "x"})
	e.Eventually("the problem", func() bool { return chatOf(t, e, "Alice").Failed })
	Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: failed.Id}))(t)
	if chatOf(t, e, "Alice").Failed {
		t.Error("the chat still has a problem")
	}
	_, err = e.RetryDelivery(ctx, &v1.RetryDeliveryRequest{DeliveryId: failed.Deliveries[0].Id})
	wantCode(t, err, connect.CodeNotFound)
}

// A deleted message takes no place of a page, so the older messages stay in reach.
func TestDeletedMessageAndOlderMessages(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	remove := func(id string) { Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: id}))(t) }
	for _, body := range []string{"one", "two"} {
		receive(t, e, alice(body))
	}
	secret, _ := receive(t, e, alice("secret"))
	receive(t, e, alice("three"))
	remove(secret)
	person := personOf(t, e, "Alice")
	for limit, want := range map[int32]string{2: "two|three", 3: "one|two|three"} {
		c := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person, Limit: limit}))(t)
		if got := bodies(c.Messages); got != want || c.HasMore != (limit == 2) {
			t.Errorf("person, limit %d = %s, more = %t", limit, got, c.HasMore)
		}
	}

	team := officeTeam(t, e)
	var ids []string
	for _, body := range []string{"one", "two", "secret", "three"} {
		ids = append(ids, Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: body}))(t).MessageId)
		left(t, e, ids[len(ids)-1])
	}
	remove(ids[2])
	c := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team.Id, Limit: 2}))(t)
	if got := bodies(c.Messages); got != "two|three" || !c.HasMore {
		t.Errorf("team = %s, more = %t", got, c.HasMore)
	}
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
	remove := func(id string, all bool) error {
		_, err := e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: id, ForEveryone: all})
		return err
	}
	breaks(t, e, "whatsapp", "no network")
	wantCode(t, remove(m.Id, true), connect.CodeUnavailable)
	if m := byID(t, e, m.Id); m.Deleted || m.Body != "at nine" {
		t.Errorf("message = %v", m)
	}
	breaks(t, e, "whatsapp", "")
	if err := remove(m.Id, true); err != nil {
		t.Fatal(err)
	}
	if m := byID(t, e, m.Id); !m.Deleted || m.Body != "" || len(m.Attachments) != 0 || m.CanEdit || m.CanDeleteForEveryone {
		t.Errorf("message = %v", m)
	}
	if q := byID(t, e, answer.Id).ReplyTo; !q.Deleted || q.Body != "" {
		t.Errorf("question = %v", q)
	}
	if got := strings.Join(signals(t, e), "|"); got != "whatsapp delete "+at.ConversationId {
		t.Errorf("signals = %s", got)
	}
	// The empty message can go too.
	if err := remove(m.Id, false); err != nil {
		t.Fatal(err)
	}
	if got := bodies(Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: id}))(t).Messages); got != "when?|or ten" {
		t.Errorf("messages = %s", got)
	}

	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp", SendDelay: durationpb.New(time.Minute)}))(t)
	leaves := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "slow"}))(t).MessageId
	wantCode(t, remove(leaves, false), connect.CodeFailedPrecondition)
}

// The replies of a thread have no place without its first message.
func TestDeleteTheFirstMessageOfAThread(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	id, at := receive(t, e, carol("the plan"))
	person := personOf(t, e, "Carol")
	remove := func(id string) { Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: id}))(t) }
	remove(id)
	if got := chat(t, e, person).Messages; len(got) != 0 {
		t.Errorf("messages = %v", got)
	}
	again := carol("a reply")
	again.ReplyTo = at.ExternalId
	reply, _ := receive(t, e, again)
	if got := chat(t, e, person).Messages; len(got) != 1 || !got[0].Deleted || got[0].Thread.GetReplies() != 1 {
		t.Errorf("messages = %v", got)
	}
	if got := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{}))(t).Threads; len(got) != 1 {
		t.Errorf("threads = %v", got)
	}
	remove(reply)
	if got := chat(t, e, person).Messages; len(got) != 0 {
		t.Errorf("messages = %v", got)
	}
	if got := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{}))(t).Threads; len(got) != 0 {
		t.Errorf("threads = %v", got)
	}
}

func TestFailedReplyInAThread(t *testing.T) {
	t.Parallel()
	e := Start(t)
	id, _ := receive(t, e, carol("the plan"))
	person := personOf(t, e, "Carol")
	breaks(t, e, "slack", "no network")
	reply := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "yes", ReplyTo: id})
	if s := byID(t, e, id).Thread; !s.Failed || s.Replies != 1 {
		t.Errorf("thread = %v", s)
	}
	Must(e.DeleteMessage(t.Context(), &v1.DeleteMessageRequest{MessageId: reply.Id}))(t)
	if s := byID(t, e, id).Thread; s != nil {
		t.Errorf("thread = %v", s)
	}
}

func TestStarredMessages(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	first, _ := receive(t, e, carol("one"))
	second, _ := receive(t, e, alice("two"))
	team := officeTeam(t, e)
	third := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "three"}))(t).MessageId
	star := func(id string, on bool) {
		Must(e.StarMessage(ctx, &v1.StarMessageRequest{MessageId: id, Starred: on}))(t)
	}
	starred := func() string {
		var out []string
		for _, f := range Must(e.ListStarredMessages(ctx, &v1.ListStarredMessagesRequest{}))(t).Messages {
			out = append(out, f.Title+": "+f.Message.Body)
			if !f.Message.Starred || (f.GetPersonId() == "") == (f.GetTeamId() == "") {
				t.Errorf("message = %v", f)
			}
		}
		return strings.Join(out, "|")
	}
	for _, id := range []string{first, second, third, first} { // The second star of the first one changes nothing.
		star(id, true)
	}
	if got := starred(); got != "Trip: three|Alice: two|Carol: one" {
		t.Errorf("starred = %s", got)
	}
	star(third, false)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Alice")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if got := starred(); got != "Carol: one" {
		t.Errorf("starred with a hidden chat = %s", got)
	}
}

func TestCodeFromASenderWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	e.Receive("sms", "MyBank", "My Bank", "Your code is 482 913. It works for 10 minutes.")
	person := personOf(t, e, "My Bank")
	c := chat(t, e, person)
	code := c.Messages[0].LoginCode
	if code.GetText() != "482 913" || code.ValidUntil.AsTime().Sub(c.Messages[0].SentAt.AsTime()) != 10*time.Minute {
		t.Errorf("code = %v", code)
	}
	if !c.Person.Identities[0].NoReply || c.DefaultNetwork != "" || len(c.CallOptions) != 0 {
		t.Errorf("chat = %v", c)
	}
	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "sms", Body: "STOP"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	id, _ := receive(t, e, alice("My code is 1234"))
	if m := byID(t, e, id); m.LoginCode.GetText() != "1234" || m.LoginCode.ValidUntil != nil {
		t.Errorf("message = %v", m)
	}
	if m := say(t, e, &v1.SendMessageRequest{PersonId: personOf(t, e, "Alice"), Network: "whatsapp", Body: "My code is 1234"}); m.LoginCode != nil {
		t.Errorf("your message = %v", m)
	}
}
