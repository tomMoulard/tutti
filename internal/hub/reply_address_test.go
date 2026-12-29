package hub_test

import (
	"testing"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestAnswerGoesToTheAddressOfTheQuestion(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	question, at := receive(t, e, alice("To the work number?"))
	person := personOf(t, e, "Alice")
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33611112222", FromName: "Alice B", Body: "My private number"})
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: personOf(t, e, "Alice B")}))(t)

	// A new message goes to the address with the last message, as before.
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "Hello"}))(t)
	if m := lastSent(t, e, 1); m.ConversationId != "direct:+33611112222" {
		t.Errorf("the new message left to %s", m.ConversationId)
	}
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "Yes", ReplyTo: question}))(t)
	if m := lastSent(t, e, 2); m.ConversationId != "direct:+33600000002" || m.ReplyTo != at.ExternalId {
		t.Errorf("the answer left to %s with the question %q", m.ConversationId, m.ReplyTo)
	}
}
