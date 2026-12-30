package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
)

const day = 24 * time.Hour

func TestTimers(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	timed := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("x"), ContextInfo: &waE2E.ContextInfo{Expiration: proto.Uint32(86400)}}}
	if e := one[connector.MessageReceived](t, w.translate(ctx, message(lid, lid, "A", timed))); e.Timer != day {
		t.Errorf("the timer of a message = %s", e.Timer)
	}
	setting := &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum(), EphemeralExpiration: proto.Uint32(604800)}
	if e := one[connector.TimerChanged](t, w.translate(ctx, message(lid, lid, "B", &waE2E.Message{ProtocolMessage: setting}))); e.ConversationID != alice.String() || e.Timer != 7*day {
		t.Errorf("a new timer = %+v", e)
	}
	for want, change := range map[time.Duration]*types.GroupEphemeral{day: {IsEphemeral: true, DisappearingTimer: 86400}, 0: {}} {
		if e := one[connector.TimerChanged](t, w.translate(ctx, &events.GroupInfo{JID: group, Ephemeral: change})); e.ConversationID != group.String() || e.Timer != want {
			t.Errorf("a new timer of a group = %+v", e)
		}
	}
	if err := w.SetTimer(ctx, alice.String(), 7*day); err != nil || p.timer != 7*day {
		t.Errorf("SetTimer = %s, %v", p.timer, err)
	}
	if _, err := w.Send(ctx, connector.Outgoing{ConversationID: alice.String(), Body: "x", Timer: day}); err != nil {
		t.Fatal(err)
	}
	if got := p.sent[0].GetExtendedTextMessage().GetContextInfo().GetExpiration(); got != 86400 {
		t.Errorf("the timer of a sent message = %d seconds", got)
	}
}

// WhatsApp gives nothing back for a message of this device. The bridge tells the
// hub its timer, so that Tutti deletes its copy too.
func TestTimerOfASentMessage(t *testing.T) {
	t.Parallel()
	w, _ := start(t)
	events := make(chan connector.Event, 8)
	go func() {
		_ = w.Run(t.Context(), func(_ context.Context, e connector.Event) error { events <- e; return nil })
	}()
	if e, ok := (<-events).(connector.Connected); !ok {
		t.Fatalf("the first event = %+v", e)
	}
	for _, chat := range []types.JID{alice, group} {
		id, err := w.Send(t.Context(), connector.Outgoing{Ref: "r", ConversationID: chat.String(), Body: "The code is 4021", Timer: day})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-events:
			if m, ok := e.(connector.MessageReceived); !ok || m.Ref != "r" || m.ExternalID != id || m.Timer != day || m.Sender != nil || m.Conversation.ID != chat.String() || m.At.IsZero() {
				t.Errorf("%s: %+v", chat, e)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the hub does not know the timer", chat)
		}
	}
}

func TestBlock(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	if err := w.SetBlocked(ctx, "+33600000001", true); err != nil || p.blocked[0].PN != alice {
		t.Errorf("block = %v, %v", p.blocked, err)
	}
	p.blocked = append(p.blocked, types.BlocklistItem{LID: carol})
	people, err := w.Blocked(ctx)
	if err != nil || len(people) != 2 || people[0].Address != "+33600000001" || people[0].Name != "Alice" || people[1].Address != carol.String() {
		t.Errorf("blocked = %+v, %v", people, err)
	}
	if err := w.SetBlocked(ctx, carol.String(), false); err != nil || p.blocked != nil {
		t.Errorf("unblock = %v, %v", p.blocked, err)
	}
	one[connector.BlocksChanged](t, w.translate(ctx, &events.Blocklist{}))
}

func TestProfile(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	name, about, photo, none := "Tom", "At sea", []byte("jpeg"), []byte{}
	if err := w.SetProfile(ctx, connector.ProfileChange{Name: &name, Status: &about, Photo: &photo}); err != nil || string(p.picture) != "jpeg" {
		t.Errorf("photo = %q, %v", p.picture, err)
	}
	if x, err := w.Profile(ctx); err != nil || x.Name != name || x.Status != about || x.MaxStatus != maxAbout {
		t.Errorf("profile = %+v, %v", x, err)
	}
	if err := w.SetProfile(ctx, connector.ProfileChange{Photo: &none}); err != nil || p.picture != nil {
		t.Errorf("no photo = %q, %v", p.picture, err)
	}
	p.fail = whatsmeow.ErrInvalidImageFormat
	if err := w.SetProfile(ctx, connector.ProfileChange{Photo: &photo}); err == nil || errors.Is(err, p.fail) {
		t.Errorf("a wrong photo = %v", err)
	}
}

func TestSafetyProblems(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	name := "x"
	offline, _ := startOffline(t)
	calls := func(w *whatsApp) map[string]func(context.Context) error {
		return map[string]func(context.Context) error{
			"timer":    func(ctx context.Context) error { return w.SetTimer(ctx, alice.String(), day) },
			"block":    func(ctx context.Context) error { return w.SetBlocked(ctx, "+33600000001", true) },
			"list":     func(ctx context.Context) error { _, err := w.Blocked(ctx); return err },
			"profile":  func(ctx context.Context) error { _, err := w.Profile(ctx); return err },
			"new name": func(ctx context.Context) error { return w.SetProfile(ctx, connector.ProfileChange{Name: &name}) },
			"status":   func(ctx context.Context) error { return w.SetProfile(ctx, connector.ProfileChange{Status: &name}) },
		}
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	for what, call := range calls(offline) {
		if err := call(stopped); !errors.Is(err, context.Canceled) {
			t.Errorf("%s without a connection = %v", what, err)
		}
	}
	p.fail = errors.New("boom")
	for what, call := range calls(w) {
		if err := call(t.Context()); !errors.Is(err, p.fail) {
			t.Errorf("%s = %v", what, err)
		}
	}
	if err := w.SetTimer(t.Context(), "a@b@c", day); err == nil {
		t.Error("the timer of a wrong chat works")
	}
	if err := w.SetBlocked(t.Context(), "a@b@c", true); err == nil {
		t.Error("the block of a wrong address works")
	}
}
