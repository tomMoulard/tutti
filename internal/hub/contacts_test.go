package hub_test

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/contacts"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func reasons(t *testing.T, e *Env) []string {
	t.Helper()
	var out []string
	for _, s := range Must(e.ListMergeSuggestions(t.Context(), &v1.ListMergeSuggestionsRequest{}))(t).Suggestions {
		out = append(out, s.Reason)
	}
	return out
}

func TestContactsImproveSuggestions(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "by sms")
	mail := e.Receive("email", "bob@chen.example", "R. C.", "by email")
	e.Receive("email", "emma@example.com", "Emma", "alone in her contact")
	if got := reasons(t, e); len(got) != 0 {
		t.Fatalf("suggestions without contacts = %v", got)
	}
	if n := Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t).Count; n != 2 {
		t.Errorf("%d contacts", n)
	}
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t) // It replaces, and adds nothing.
	if c := Must(e.GetContacts(ctx, &v1.GetContactsRequest{}))(t); !c.Available || c.Count != 2 || c.ImportedAt == nil {
		t.Errorf("contacts = %v", c)
	}
	if got := reasons(t, e); len(got) != 1 || got[0] != "one person in your contacts: Robert Chen" {
		t.Fatalf("suggestions = %v", got)
	}
	// Contacts never merge persons alone.
	if n := len(chat(t, e, bob).Messages); n != 1 {
		t.Errorf("the chat has %d messages before the merge", n)
	}

	// A hidden chat stays hidden here too.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "correct horse"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: mail}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if got := reasons(t, e); len(got) != 0 {
		t.Errorf("a hidden person is visible: %v", got)
	}
}

func TestDeletedContactsSuggestNothing(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000003", "Bob", "by sms")
	e.Receive("email", "bob@chen.example", "R. C.", "by email")
	Must(e.ImportContacts(ctx, &v1.ImportContactsRequest{}))(t)
	Must(e.DeleteContacts(ctx, &v1.DeleteContactsRequest{}))(t)
	if got := reasons(t, e); len(got) != 0 {
		t.Errorf("suggestions = %v", got)
	}
}

func TestContactsRefused(t *testing.T) {
	t.Parallel()
	e := StartReal(t)
	_, err := e.ImportContacts(t.Context(), &v1.ImportContactsRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if Must(e.GetContacts(t.Context(), &v1.GetContactsRequest{}))(t).Available {
		t.Error("contacts are available without an address book")
	}
	e.Contacts = func(context.Context) (contacts.Book, error) { return contacts.Book{}, contacts.ErrDenied }
	e.Restart()
	_, err = e.ImportContacts(t.Context(), &v1.ImportContactsRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
}
