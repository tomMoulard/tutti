package hub_test

import (
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// WhatsApp hides the numbers of the strangers in a group.
func TestHiddenNumbersAreNoNames(t *testing.T) {
	t.Parallel()
	e := Start(t)
	one := e.Receive("whatsapp", "39@lid", "+33∙∙∙∙∙∙∙40", "x")
	e.Receive("whatsapp", "11@lid", "+33∙∙∙∙∙∙∙40", "x")
	e.Receive("whatsapp", "12@lid", "WhatsApp user", "x")
	e.Receive("whatsapp", "13@lid", "WhatsApp user", "x")
	if got := reasons(t, e); len(got) != 0 {
		t.Errorf("suggestions = %v", got)
	}
	e.Receive("whatsapp", "39@lid", "Zoé", "it is me")
	if got := chat(t, e, one).Person.Name; got != "Zoé" {
		t.Errorf("name = %q", got)
	}
}

func TestStartChat(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	start := func(phone, network, region string) string {
		t.Helper()
		r := Must(e.StartChat(ctx, &v1.StartChatRequest{Phone: phone, Network: network, Region: region}))(t)
		if r.AccountId == "" {
			t.Error("the answer has no account")
		}
		return r.PersonId
	}
	title := func(id string) string {
		t.Helper()
		return chat(t, e, id).Person.Name
	}

	id := start("06 00 00 00 77", "whatsapp", "FR")
	if got := title(id); got != "+33600000077" {
		t.Errorf("name = %q", got)
	}
	if start("+33 6 00 00 00 77", "whatsapp", "") != id || start("+33600000077", "sms", "") != id {
		t.Error("one number has two chats")
	}
	if c := chat(t, e, id); len(c.Person.Identities) != 2 || len(c.Messages) != 0 || len(e.Sent()) != 0 {
		t.Errorf("chat = %v, sent %v", c, e.Sent())
	}
	// The first message goes to the number, and the answer comes to this chat.
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: id, Network: "whatsapp", Body: "hello"}))(t)
	e.Eventually("the message", func() bool { return len(e.Sent()) == 1 })
	if got := e.Receive("whatsapp", "+33600000077", "Zoé", "hi"); got != id || title(id) != "Zoé" {
		t.Errorf("the answer is in %q with the name %q", got, title(id))
	}

	// A person that wrote before keeps the chat and the name.
	bob := e.Receive("sms", "+33600000005", "Bob", "x")
	if start("+33600000005", "signal", "") != bob || title(bob) != "Bob" {
		t.Error("Bob has two chats")
	}
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t)
	robert := start("+33600000003", "telegram", "")
	if title(robert) != "Robert Chen" {
		t.Errorf("the name of the address book = %q", title(robert))
	}
	if e.Receive("telegram", "+33600000003", "bobby", "yo"); title(robert) != "Robert Chen" {
		t.Errorf("the name is now %q", title(robert))
	}

	account := accountOf(t, e, "sms", "")
	_, err := e.StartChat(ctx, &v1.StartChatRequest{Phone: "+33600000005", Network: "whatsapp", AccountId: account})
	wantCode(t, err, connect.CodeInvalidArgument)

	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: bob}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	for _, network := range []string{"sms", "imessage"} {
		_, err := e.StartChat(ctx, &v1.StartChatRequest{Phone: "+33600000005", Network: network})
		wantCode(t, err, connect.CodePermissionDenied)
	}

	_, _, other := setUp(t, e)
	ana := e.As(other)
	if person := Must(ana.StartChat(ctx, &v1.StartChatRequest{Phone: "+33600000003", Network: "sms"}))(t).PersonId; person == robert {
		t.Error("two users share a person")
	}
}
