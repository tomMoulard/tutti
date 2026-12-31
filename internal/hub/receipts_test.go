package hub_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// externalID returns the conversation and the ID of a sent message on its network.
func externalID(t *testing.T, e *Env, body string) (conversation, id string) {
	t.Helper()
	e.Eventually("sent", func() bool {
		return e.Pool.QueryRow(t.Context(), `SELECT c.external_id, d.external_id FROM delivery d JOIN conversation c ON c.id = d.conversation_id
			JOIN message m ON m.id = d.message_id WHERE m.body = $1 AND d.status = 'sent'`, body).Scan(&conversation, &id) == nil
	})
	return conversation, id
}

func TestReceivedIsNotRead(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	for _, body := range []string{"one", "two"} {
		Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "whatsapp", Body: body}))(t)
	}
	externalID(t, e, "one")
	conversation, two := externalID(t, e, "two")
	if err := e.Hub.Ingest(ctx, "whatsapp", connector.MessagesArrived{ConversationID: conversation, ExternalID: two, Only: true, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	messages := chat(t, e, sam).Messages
	one, last := messages[len(messages)-2].Deliveries[0], messages[len(messages)-1]
	if one.SentAt == nil || one.ReceivedAt != nil {
		t.Errorf("the receipt is only about the second message, but the first one = %v", one)
	}
	if d := last.Deliveries[0]; d.ReceivedAt == nil || d.ReadAt != nil || last.ReadAt != nil {
		t.Errorf("the second message = %v", last)
	}
	Must(e.Fake.ReadReceived(ctx, &v1.ReadReceivedRequest{Network: "whatsapp", ConversationId: conversation, ExternalId: two, OnlyReceived: true}))(t)
	e.Eventually("the first message arrived", func() bool {
		messages := chat(t, e, sam).Messages
		return messages[len(messages)-2].Deliveries[0].ReceivedAt != nil
	})
	receipts := Must(e.ListReceipts(ctx, &v1.ListReceiptsRequest{MessageId: last.Id}))(t).Receipts
	if len(receipts) != 1 || receipts[0].ReceivedAt == nil || receipts[0].ReadAt != nil {
		t.Errorf("receipts = %v", receipts)
	}
}

// A network that tells the arrival "up to a message" does not know the time of
// the older ones.
func TestReadMessageGetsNoLaterArrival(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	for _, body := range []string{"one", "two"} {
		Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "whatsapp", Body: body}))(t)
		conversation, id := externalID(t, e, body)
		var event connector.Event = connector.MessagesRead{ConversationID: conversation, ExternalID: id, From: &connector.Contact{}, At: time.Now()}
		if body == "two" {
			event = connector.MessagesArrived{ConversationID: conversation, ExternalID: id, At: time.Now()}
		}
		if err := e.Hub.Ingest(ctx, "whatsapp", event); err != nil {
			t.Fatal(err)
		}
	}
	messages := chat(t, e, sam).Messages
	one, two := messages[len(messages)-2].Deliveries[0], messages[len(messages)-1].Deliveries[0]
	if one.ReadAt == nil || one.ReceivedAt != nil || two.ReceivedAt == nil {
		t.Errorf("one = %v, two = %v", one, two)
	}
}

// Google Chat tells the time until which a person read, and no message.
func TestGroupIsReadUntilATime(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	bob := &v1.FakeContact{Address: "bob", Name: "Bob"}
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "googlechat", Title: "Trip", Members: []*v1.FakeContact{bob}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "googlechat", FromAddress: bob.Address, GroupId: group, Body: "Who comes?"})
	team := chatOf(t, e, "Trip").GetTeamId()
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: "I do"}))(t)
	conversation, _ := externalID(t, e, "I do")
	read := connector.MessagesRead{ConversationID: conversation, SentAt: time.Now(), From: &connector.Contact{Address: bob.Address}, At: time.Now()}
	if err := e.Hub.Ingest(ctx, "googlechat", read); err != nil {
		t.Fatal(err)
	}
	messages := teamMessages(t, e, team)
	if m := messages[len(messages)-1]; m.Body != "I do" || m.ReadAt == nil {
		t.Errorf("the last message = %v", m)
	}
}

func TestGroupIsReadWhenEachMemberReadIt(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	members := []*v1.FakeContact{{Address: "+33600000071", Name: "Ines"}, {Address: "+33600000072", Name: "Theo"}}
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "Trip", Members: members}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: members[0].Address, GroupId: group, Body: "Who comes?"})
	team := chatOf(t, e, "Trip").GetTeamId()
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: "I do"}))(t)
	conversation, id := externalID(t, e, "I do")
	mine := func() *v1.Message {
		messages := teamMessages(t, e, team)
		return messages[len(messages)-1]
	}
	states := func() string {
		var out []string
		for _, r := range Must(e.ListReceipts(ctx, &v1.ListReceiptsRequest{MessageId: mine().Id}))(t).Receipts {
			out = append(out, fmt.Sprint(r.Name, " ", r.ReceivedAt != nil, " ", r.ReadAt != nil))
		}
		return strings.Join(out, ", ")
	}
	ingest := func(event connector.Event) {
		if err := e.Hub.Ingest(ctx, "whatsapp", event); err != nil {
			t.Fatal(err)
		}
	}
	arrives := func(who int) {
		ingest(connector.MessagesArrived{ConversationID: conversation, ExternalID: id, Only: true, From: &connector.Contact{Address: members[who].Address}, At: time.Now()})
	}
	reads := func(address string) {
		ingest(connector.MessagesRead{ConversationID: conversation, ExternalID: id, From: &connector.Contact{Address: address}, At: time.Now()})
	}
	events := listen(t, e)
	told := func() bool {
		return slices.ContainsFunc(events.take(), func(x *v1.SubscribeResponse) bool {
			return x.Kind == v1.ChangeKind_CHANGE_KIND_CHAT && x.TeamId == team
		})
	}
	if got := states(); got != "Ines false false, Theo false false" {
		t.Errorf("at the start: %s", got)
	}
	arrives(0)
	events.take()
	reads(members[0].Address)
	if !told() {
		t.Error("the clients do not hear that one member read it")
	}
	reads(members[0].Address)
	if told() {
		t.Error("a receipt that changes nothing makes the clients load the chat")
	}
	reads("+33600000099") // Tutti does not know this person.
	if m := mine(); states() != "Ines true true, Theo false false" || m.Deliveries[0].ReceivedAt != nil || m.ReadAt != nil {
		t.Errorf("one member read it: %s, %v", states(), m)
	}
	arrives(1)
	if m := mine(); m.Deliveries[0].ReceivedAt == nil || m.ReadAt != nil {
		t.Errorf("both members received it: %v", m)
	}
	reads(members[1].Address)
	if m := mine(); states() != "Ines true true, Theo true true" || m.ReadAt == nil {
		t.Errorf("both members read it: %s, %v", states(), m)
	}

	// The order of the receipts does not matter, and some networks tell no arrival before "read".
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: "At nine"}))(t)
	_, id = externalID(t, e, "At nine")
	arrives(1)
	reads(members[0].Address)
	if m := mine(); m.Deliveries[0].ReceivedAt == nil || m.ReadAt != nil {
		t.Errorf("one member received it, and the other one read it: %v", m)
	}
	arrives(0)
	if got := states(); got != "Ines false true, Theo true false" {
		t.Errorf("an arrival after the read: %s", got)
	}
}

func TestGroupThatDoesNotTellWhoRead(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "telegram", Title: "Chess", Members: []*v1.FakeContact{{Address: "@zoe", Name: "Zoe"}, {Address: "@max", Name: "Max"}}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@zoe", GroupId: group, Body: "Tonight?"})
	team := chatOf(t, e, "Chess").GetTeamId()
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: "At eight"}))(t)
	conversation, id := externalID(t, e, "At eight")
	Must(e.Fake.ReadReceived(ctx, &v1.ReadReceivedRequest{Network: "telegram", ConversationId: conversation, ExternalId: id}))(t)
	var mine *v1.Message
	e.Eventually("read", func() bool {
		messages := teamMessages(t, e, team)
		mine = messages[len(messages)-1]
		return mine.ReadAt != nil
	})
	if got := Must(e.ListReceipts(ctx, &v1.ListReceiptsRequest{MessageId: mine.Id}))(t).Receipts; len(got) != 0 {
		t.Errorf("Tutti guesses who read it: %v", got)
	}
}
