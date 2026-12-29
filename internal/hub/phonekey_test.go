package hub_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// phoneSigns does what the Android app does with a question of the hub.
func phoneSigns(t *testing.T, k *ecdsa.PrivateKey, options string) string {
	t.Helper()
	var q struct {
		Keys []string
		Text string
	}
	if err := json.Unmarshal([]byte(options), &q); err != nil || len(q.Keys) == 0 {
		t.Fatalf("question %q: %v", options, err)
	}
	sum := sha256.Sum256([]byte(q.Text))
	return string(Must(json.Marshal(map[string][]byte{
		"publicKey": Must(x509.MarshalPKIXPublicKey(&k.PublicKey))(t),
		"signature": Must(ecdsa.SignASN1(rand.Reader, k, sum[:]))(t),
	}))(t))
}

func TestPhoneKeyOpensTheHiddenChats(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	phone := Must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))(t)
	other := Must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))(t)

	_, err := e.StartPasskey(ctx, &v1.StartPasskeyRequest{Phone: true})
	wantCode(t, err, connect.CodePermissionDenied)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	open, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token)

	add := func(c context.Context, answer func(string) string) error {
		q := Must(e.StartPasskey(open, &v1.StartPasskeyRequest{Phone: true}))(t)
		_, err := e.FinishPasskey(c, &v1.FinishPasskeyRequest{SessionId: q.SessionId, Name: "my phone", AnswerJson: answer(q.OptionsJson)})
		return err
	}
	unlock := func(answer func(string) string) (string, error) {
		q := Must(e.StartPasskeyUnlock(ctx, &v1.StartPasskeyUnlockRequest{Phone: true}))(t)
		r, err := e.FinishPasskeyUnlock(ctx, &v1.FinishPasskeyUnlockRequest{SessionId: q.SessionId, AnswerJson: answer(q.OptionsJson)})
		if err != nil {
			return "", err
		}
		return r.Token, nil
	}
	good := func(q string) string { return phoneSigns(t, phone, q) }

	for _, bad := range []string{"", "{}", `{"publicKey":"YQ==","signature":"YQ=="}`} {
		wantCode(t, add(open, func(string) string { return bad }), connect.CodeInvalidArgument)
	}
	_, err = e.StartPasskeyUnlock(ctx, &v1.StartPasskeyUnlockRequest{Phone: true})
	wantCode(t, err, connect.CodeFailedPrecondition) // The hub does not know the key.
	if err := add(open, good); err != nil {
		t.Fatal(err)
	}
	if l := Must(e.ListPasskeys(ctx, &v1.ListPasskeysRequest{}))(t).Passkeys; len(l) != 1 || !l[0].Phone || l[0].UsedAt != nil {
		t.Fatalf("keys %v", l)
	}
	// A second question to add the phone has a new name. It leaves the first key.
	name := func(q string) string { return strings.Split(q, `"`)[3] }
	first := name(Must(e.StartPasskeyUnlock(ctx, &v1.StartPasskeyUnlockRequest{Phone: true}))(t).OptionsJson)
	if again := name(Must(e.StartPasskey(open, &v1.StartPasskeyRequest{Phone: true}))(t).OptionsJson); again == first {
		t.Errorf("the new key takes the name %q of the old one", first)
	}
	for _, bad := range []func(string) string{
		func(string) string { return "" },
		func(q string) string { return phoneSigns(t, other, q) },
		func(string) string { return good(`{"keys":["k"],"text":"a different text"}`) },
	} {
		_, err := unlock(bad)
		wantCode(t, err, connect.CodePermissionDenied)
	}
	token := Must(unlock(good))(t)
	withPhone, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", token)
	Must(e.StartPasskey(withPhone, &v1.StartPasskeyRequest{Phone: true}))(t)
	if l := Must(e.ListPasskeys(ctx, &v1.ListPasskeysRequest{}))(t).Passkeys; time.Since(l[0].UsedAt.AsTime()) > time.Minute {
		t.Errorf("the last use = %v", l[0].UsedAt)
	}
	q := Must(e.StartPasskeyUnlock(ctx, &v1.StartPasskeyUnlockRequest{Phone: true}))(t)
	if _, err := e.Hub.FinishPasskeyUnlock(WithFault(ctx, 2), &v1.FinishPasskeyUnlockRequest{SessionId: q.SessionId, AnswerJson: good(q.OptionsJson)}); err == nil {
		t.Error("a database problem opens the hidden chats")
	}

	// One answer opens one time.
	q = Must(e.StartPasskeyUnlock(ctx, &v1.StartPasskeyUnlockRequest{Phone: true}))(t)
	r := &v1.FinishPasskeyUnlockRequest{SessionId: q.SessionId, AnswerJson: good(q.OptionsJson)}
	Must(e.FinishPasskeyUnlock(ctx, r))(t)
	_, err = e.FinishPasskeyUnlock(ctx, r)
	wantCode(t, err, connect.CodeFailedPrecondition)
}
