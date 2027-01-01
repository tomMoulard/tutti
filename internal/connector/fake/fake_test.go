package fake

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

func TestContract(t *testing.T) {
	networks, _ := Defaults(time.Millisecond)
	for _, n := range networks {
		t.Run(n.Network(), func(t *testing.T) {
			t.Parallel()
			contracttest.Run(t, n, "+33600000001")
		})
	}
}

func TestSimulation(t *testing.T) {
	t.Parallel()
	networks, log := Defaults(time.Millisecond)
	by := map[string]*Network{}
	for _, n := range networks {
		by[n.Network()] = n
	}
	ctx := t.Context()
	n, slack, email := by["whatsapp"], by["slack"], by["email"]
	alice := connector.Contact{Address: "+33600000002", Name: "Alice"}
	next := func() connector.Event {
		t.Helper()
		select {
		case e := <-n.events:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("no event")
			return nil
		}
	}
	m, err := n.ReceiveMessage(alice, "", connector.MessageReceived{Body: "hi", Files: []connector.File{{Name: "a", Data: []byte("data")}}})
	if err != nil || m.Conversation.ID != "direct:+33600000002" || m.Files[0].Data != nil {
		t.Errorf("message = %+v, %v", m, err)
	}
	next()
	if data, err := n.Download(ctx, m.Files[0].Remote); err != nil || string(data) != "data" {
		t.Errorf("file = %q, %v", data, err)
	}
	if _, err := n.Download(ctx, "nothing"); err == nil {
		t.Error("a file from nowhere")
	}
	group, err := n.CreateGroup(ctx, "Trip", []string{alice.Address, "+33600000003"})
	if err != nil {
		t.Fatal(err)
	}
	// The simulation remembers the name.
	if m, err := n.Receive(connector.Contact{Address: alice.Address}, group, "in the group"); err != nil || m.Conversation.Title != "Trip" || m.Sender.Name != "Alice" {
		t.Errorf("message = %+v, %v", m, err)
	}
	next()
	if m, err := n.Receive(connector.Contact{Address: "+33600000009"}, "", "who"); err != nil || m.Sender.Name != "+33600000009" {
		t.Errorf("message = %+v, %v", m, err)
	}
	next()
	if _, err := n.Receive(alice, "nothing", "x"); err == nil {
		t.Error("a message in an unknown group")
	}
	n.ReceiveTyping(alice.Address, "")
	n.ReceiveTyping(alice.Address, group)
	n.Emit(connector.Connected{})
	for _, want := range []string{"direct:+33600000002", group} {
		if e, ok := next().(connector.Typing); !ok || e.ConversationID != want || e.From.Address != alice.Address {
			t.Errorf("typing = %+v", e)
		}
	}
	next()

	if _, err := n.Send(ctx, connector.Outgoing{ConversationID: group, Body: "to all"}); err != nil {
		t.Error(err)
	}
	if sent := log.All(); len(sent) != 1 || len(sent[0].To) != 2 || !sent[0].Group {
		t.Errorf("sent = %+v", sent)
	}
	if err := n.MarkRead(ctx, group, ""); err != nil || len(log.Signals()) != 1 {
		t.Errorf("signals = %v, %v", log.Signals(), err)
	}
	if _, err := n.Send(ctx, connector.Outgoing{ConversationID: "nothing", Body: "x"}); err == nil {
		t.Error("a message to nobody left")
	}

	n.SetBehavior("offline", 0)
	_, errSend := n.Send(ctx, connector.Outgoing{ConversationID: group, Body: "x"})
	for _, err := range []error{errSend, n.React(ctx, connector.Reaction{}), n.PlaceCall(ctx, "1", group), n.Edit(ctx, connector.Edit{}), n.Delete(ctx, group, "")} {
		if err == nil || err.Error() != "offline" {
			t.Errorf("offline = %v", err)
		}
	}
	n.SetBehavior("", time.Minute)
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := n.Send(stopped, connector.Outgoing{ConversationID: group}); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped = %v", err)
	}
	full := errors.New("the hub is full")
	if err := n.Run(ctx, func(context.Context, connector.Event) error { return full }); !errors.Is(err, full) {
		t.Errorf("Run = %v", err)
	}
	n.Emit(connector.CallReceived{})
	short, stop := context.WithTimeout(ctx, 120*time.Millisecond)
	defer stop()
	if err := n.Run(short, func(_ context.Context, e connector.Event) error {
		if _, ok := e.(connector.CallReceived); ok {
			return full
		}
		return nil
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run = %v", err)
	}

	// Calls.
	if _, err := email.ReceiveCall(alice); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("a call by email = %v", err)
	}
	if err := slack.AnswerCall(ctx, "nothing"); err == nil {
		t.Error("an unknown call starts")
	}
	if err := slack.SetCallMedia(ctx, "nothing", true, false); err == nil {
		t.Error("an unknown call has no sound")
	}
	if err := slack.EndCall(ctx, "nothing"); err == nil {
		t.Error("an unknown call ends")
	}
	for len(n.events) > 0 {
		<-n.events
	}
	id, err := n.ReceiveCall(alice)
	if err != nil {
		t.Fatal(err)
	}
	next()
	if err := n.AnswerCall(ctx, id); err != nil {
		t.Error(err)
	}
	if e, ok := next().(connector.CallChanged); !ok || e.CallID != id {
		t.Errorf("call = %+v", e)
	}
}
