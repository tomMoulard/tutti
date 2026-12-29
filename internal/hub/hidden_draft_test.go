package hub_test

import (
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestDraftForAHiddenChatNeedsTheOption(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("a secret"))
	person := personOf(t, e, "Alice")
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	r := &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: person}, Network: "whatsapp"}
	_, err := e.DraftReply(ctx, r)
	wantCode(t, err, connect.CodePermissionDenied)
	// The user opens the hidden chats. This does not open them for the model.
	open, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token)
	_, err = e.DraftReply(open, r)
	wantCode(t, err, connect.CodeFailedPrecondition)
	s := Must(e.GetSettings(open, &v1.GetSettingsRequest{}))(t).Settings
	s.AssistantReadsHidden = true
	Must(e.UpdateSettings(open, &v1.UpdateSettingsRequest{Settings: s}))(t)
	if d := Must(e.DraftReply(open, r))(t); d.Body != "Fake draft from 1 messages." {
		t.Errorf("draft = %q", d.Body)
	}
	_, err = e.DraftReply(ctx, r)
	wantCode(t, err, connect.CodePermissionDenied)
}

func TestDraftForAMergedPersonOfAHiddenChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	person := e.Receive("whatsapp", "+33600000002", "Alice", "a secret")
	old := e.Receive("sms", "+33600000009", "Al", "an old number")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: old}))(t)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	// A page with an old link asks with the ID of the merged person.
	r := &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: old}, Network: "whatsapp"}
	_, err := e.DraftReply(ctx, r)
	wantCode(t, err, connect.CodePermissionDenied)
	open, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token)
	_, err = e.DraftReply(open, r)
	wantCode(t, err, connect.CodeFailedPrecondition)
	s := Must(e.GetSettings(open, &v1.GetSettingsRequest{}))(t).Settings
	s.AssistantReadsHidden = true
	Must(e.UpdateSettings(open, &v1.UpdateSettingsRequest{Settings: s}))(t)
	if d := Must(e.DraftReply(open, r))(t); d.Body != "Fake draft from 1 messages." {
		t.Errorf("draft = %q", d.Body)
	}
	// The option of the chat of the person that stays counts.
	Must(e.SetChatOptions(open, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}))(t)
	_, err = e.DraftReply(open, r)
	wantCode(t, err, connect.CodeFailedPrecondition)
	r.Target = &v1.DraftReplyRequest_PersonId{PersonId: "nobody"}
	_, err = e.DraftReply(open, r)
	wantCode(t, err, connect.CodeNotFound)
}
