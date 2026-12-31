package hub_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func saveWebhook(t *testing.T, e *Env, address string) *v1.SaveWebhookResponse {
	t.Helper()
	return Must(e.SaveWebhook(t.Context(), &v1.SaveWebhookRequest{Webhook: &v1.Webhook{Url: address}}))(t)
}

// receiver is the program of the user on the internet.
type receiver struct {
	*httptest.Server

	mu     sync.Mutex
	status int
	got    []received
}

type received struct {
	body, signature string
	Event           string `json:"event"`
	Network         string `json:"network"`
	MessageID       string `json:"message_id"`
	PersonID        string `json:"person_id"`
}

func newReceiver(t *testing.T) *receiver {
	t.Helper()
	x := &receiver{status: http.StatusNoContent}
	x.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		one := received{body: string(body), signature: r.Header.Get("Tutti-Signature")}
		_ = json.Unmarshal(body, &one)
		x.mu.Lock()
		defer x.mu.Unlock()
		x.got = append(x.got, one)
		w.Header().Set("Location", "/again")
		w.WriteHeader(x.status)
	}))
	t.Cleanup(x.Close)
	return x
}

func (x *receiver) all() []received {
	x.mu.Lock()
	defer x.mu.Unlock()
	return slices.Clone(x.got)
}

func (x *receiver) answer(status int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.status = status
}

func webhooks(t *testing.T, e *Env) []*v1.Webhook {
	t.Helper()
	return Must(e.ListWebhooks(t.Context(), &v1.ListWebhooksRequest{}))(t).Webhooks
}

func TestWebhookTellsAMessage(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	x := newReceiver(t)
	saved := saveWebhook(t, e, x.URL+"/hook")
	id, _ := receive(t, e, alice("a secret text"))
	e.Eventually("the event arrives", func() bool { return len(x.all()) == 1 })
	got := x.all()[0]
	if got.Event != "message.received" || got.Network != "whatsapp" || got.MessageID != id || got.PersonID != personOf(t, e, "Alice") {
		t.Errorf("event = %+v", got)
	}
	if strings.Contains(got.body, "secret") || strings.Contains(got.body, "Alice") || strings.Contains(got.body, "33600000002") {
		t.Errorf("the event has private data: %s", got.body)
	}
	seconds, _, _ := strings.Cut(strings.TrimPrefix(got.signature, "t="), ",")
	at := time.Unix(int64(Must(strconv.Atoi(seconds))(t)), 0)
	if want := core.SignWebhook(saved.Secret, at, []byte(got.body)); got.signature != want || time.Since(at) > time.Minute {
		t.Errorf("signature = %s, want %s", got.signature, want)
	}
	e.Eventually("the webhook has its time", func() bool { return webhooks(t, e)[0].LastAt != nil })
	if w := webhooks(t, e)[0]; w.LastError != "" {
		t.Errorf("webhook = %v", w)
	}

	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "no network"}))(t)
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: got.PersonID, Network: "whatsapp", Body: "it fails"}))(t)
	e.Eventually("the failure arrives", func() bool { return len(x.all()) == 2 })
	if got := x.all()[1]; got.Event != "message.not_sent" || strings.Contains(got.body, "fails") {
		t.Errorf("event = %+v", got)
	}
}

func TestWebhookIsSilent(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	x := newReceiver(t)
	receive(t, e, alice("before the webhook"))
	receive(t, e, carol("before the webhook"))
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Alice")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	saveSpace(ctx, t, e, &v1.Space{Name: "Work", AccountIds: accountsOn(t, e, "slack"), AskPasskey: true})
	saveWebhook(t, e, x.URL)
	off := saveWebhook(t, e, x.URL+"/off").Webhook
	off.Off = true
	Must(e.SaveWebhook(ctx, &v1.SaveWebhookRequest{Webhook: off}))(t)
	receive(t, e, alice("in a hidden chat"))
	receive(t, e, carol("in a space with a passkey"))
	e.Receive("sms", "+33600000009", "Ed", "for the webhook")
	e.Eventually("the event arrives", func() bool { return len(x.all()) == 1 })
	if got := x.all()[0]; got.Network != "sms" {
		t.Errorf("event = %+v", got)
	}
}

func TestWebhookOfAProblem(t *testing.T) {
	t.Parallel()
	e := Start(t)
	x := newReceiver(t)
	x.answer(http.StatusFound)
	w := saveWebhook(t, e, x.URL).Webhook
	problem := func(want string) {
		t.Helper()
		e.Eventually(want, func() bool {
			all := webhooks(t, e)
			return len(all) > 0 && all[len(all)-1].LastError == want
		})
	}
	e.Receive("sms", "+33600000009", "Ed", "one")
	problem("the address answers 302")
	if n := len(x.all()); n != 1 {
		t.Errorf("the webhook followed the other address: %d requests", n)
	}
	Must(e.DeleteWebhook(t.Context(), &v1.DeleteWebhookRequest{WebhookId: w.Id}))(t)
	saveWebhook(t, e, "http://10.0.0.1/hook")
	e.Receive("sms", "+33600000009", "Ed", "two")
	problem("this Tutti server connects to public addresses only")
	x.Close()
	saveWebhook(t, e, x.URL)
	e.Receive("sms", "+33600000009", "Ed", "three")
	problem("the address does not answer")
}

func TestWebhookLimits(t *testing.T) {
	t.Parallel()
	e := StartReal(t)
	_, err := e.SaveWebhook(t.Context(), &v1.SaveWebhookRequest{Webhook: &v1.Webhook{Url: "http://example.com"}})
	wantCode(t, err, connect.CodeInvalidArgument)
	for range 10 {
		saveWebhook(t, e, "https://example.com")
	}
	_, err = e.SaveWebhook(t.Context(), &v1.SaveWebhookRequest{Webhook: &v1.Webhook{Url: "https://example.com"}})
	wantCode(t, err, connect.CodeFailedPrecondition)
}
