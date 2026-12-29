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
