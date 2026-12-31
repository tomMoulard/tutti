package hub_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const (
	queued = v1.DeliveryStatus_DELIVERY_STATUS_QUEUED
	failed = v1.DeliveryStatus_DELIVERY_STATUS_FAILED
	sent   = v1.DeliveryStatus_DELIVERY_STATUS_SENT
)

func setBehavior(ctx context.Context, t *testing.T, e *Env, r *v1.SetBehaviorRequest) {
	t.Helper()
	Must(e.Fake.SetBehavior(ctx, r))(t)
}

func networkOf(t *testing.T, e *Env, id string) *v1.Network {
	t.Helper()
	all := Must(e.ListNetworks(t.Context(), &v1.ListNetworksRequest{}))(t).Networks
	return all[slices.IndexFunc(all, func(n *v1.Network) bool { return n.Id == id })]
}

// breakNetwork ends the connection of a network until the user of the test
// repairs it.
func breakNetwork(ctx context.Context, t *testing.T, e *Env, network string) {
	t.Helper()
	setBehavior(ctx, t, e, &v1.SetBehaviorRequest{Network: network, LinkError: "no answer"})
	e.Eventually("a network that does not answer", func() bool { return networkOf(t, e, network).Accounts[0].NoAnswer })
}

func repairNetwork(ctx context.Context, t *testing.T, e *Env, network string) {
	t.Helper()
	setBehavior(ctx, t, e, &v1.SetBehaviorRequest{Network: network})
	Must(e.RetryAccount(ctx, &v1.RetryAccountRequest{AccountId: networkOf(t, e, network).Accounts[0].Id}))(t)
}

func sendAll(t *testing.T, e *Env, person, network string, texts ...string) {
	t.Helper()
	for _, text := range texts {
		Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: person, Network: network, Body: text, ClientId: text}))(t)
	}
}

// waits tells if the last message of a chat waits for its network.
func waits(t *testing.T, e *Env, person string) bool {
	t.Helper()
	d := last(t, e, person).Deliveries
	return len(d) == 1 && d[0].Status == queued && d[0].WaitsSince != nil
}

func TestMessageWaitsForItsNetwork(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := mergedFriend(t, e)
	breakNetwork(ctx, t, e, "whatsapp")
	sendAll(t, e, sam, "whatsapp", "one", "two", "three")
	e.Eventually("the wait", func() bool { return waits(t, e, sam) })
	sendAll(t, e, sam, "sms", "by another network")
	e.Eventually("the other network", func() bool { return len(e.Sent()) == 1 })
	e.Restart() // The messages wait in the database.
	repairNetwork(ctx, t, e, "whatsapp")
	want := []string{"sms:by another network", "whatsapp:one", "whatsapp:two", "whatsapp:three"}
	e.Eventually("the messages in their order", func() bool { return slices.Equal(e.Sent(), want) })
	e.Eventually("no wait", func() bool {
		return !slices.ContainsFunc(chat(t, e, sam).Messages, func(m *v1.Message) bool {
			return m.FromMe && (m.Deliveries[0].Status != sent || m.Deliveries[0].WaitsSince != nil)
		})
	})
}

func TestMessageAsksAfterALongWait(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := mergedFriend(t, e)
	breakNetwork(ctx, t, e, "whatsapp")
	sendAll(t, e, sam, "whatsapp", "lunch?")
	e.Eventually("the wait", func() bool { return waits(t, e, sam) })
	if _, err := e.Pool.Exec(ctx, "UPDATE delivery SET waits_since = now() - interval '61 minutes' WHERE waits_since IS NOT NULL"); err != nil {
		t.Fatal(err)
	}
	repairNetwork(ctx, t, e, "whatsapp")
	var d *v1.Delivery
	e.Eventually("the question", func() bool { d = last(t, e, sam).Deliveries[0]; return d.Status == failed })
	if d.WaitsSince == nil || !strings.Contains(d.Error, "WhatsApp did not answer") || len(e.Sent()) != 0 {
		t.Errorf("delivery %v, sent %v", d, e.Sent())
	}
	Must(e.RetryDelivery(ctx, &v1.RetryDeliveryRequest{DeliveryId: d.Id}))(t)
	e.Eventually("the message", func() bool { return slices.Equal(e.Sent(), []string{"whatsapp:lunch?"}) })
}

func TestDropWaiting(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := mergedFriend(t, e)
	breakNetwork(ctx, t, e, "whatsapp")
	file, _ := upload(t, e, "a.txt", "a")
	request := &v1.SendMessageRequest{PersonId: sam, Network: "whatsapp", Body: "no", AttachmentIds: []string{file}}
	Must(e.SendMessage(ctx, request))(t)
	e.Eventually("the wait", func() bool { return waits(t, e, sam) })
	drop := &v1.DropWaitingRequest{MessageId: last(t, e, sam).Id}
	Must(e.DropWaiting(ctx, drop))(t)
	if n := len(chat(t, e, sam).Messages); n != 2 {
		t.Errorf("the chat has %d messages", n)
	}
	_, err := e.DropWaiting(ctx, drop)
	wantCode(t, err, connect.CodeNotFound)
	repairNetwork(ctx, t, e, "whatsapp")
	request.Body = "yes" // The file is free again.
	Must(e.SendMessage(ctx, request))(t)
	e.Eventually("only the second message", func() bool { return slices.Equal(e.Sent(), []string{"whatsapp:yes"}) })
	e.Eventually("sent", func() bool { return last(t, e, sam).Deliveries[0].Status == sent })
	_, err = e.DropWaiting(ctx, &v1.DropWaitingRequest{MessageId: last(t, e, sam).Id})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

// An error that leaves a doubt never starts a second try.
func TestNewTryOnlyWhenNothingLeft(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := mergedFriend(t, e)
	never := int32(0)
	changeSettings(t, e, func(s *v1.Settings) {
		s.SendTries, s.NetworkRules = 1, map[string]*v1.NetworkRules{"sms": {SendTries: &never}}
	})
	state := func() *v1.Delivery { return last(t, e, sam).Deliveries[0] }
	fails := func(text string) {
		t.Helper()
		e.Eventually(text, func() bool { d := state(); return d.Status == failed && d.NextTryAt == nil })
	}

	setBehavior(ctx, t, e, &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "refused"})
	sendAll(t, e, sam, "whatsapp", "doubt")
	fails("a failure with a doubt")

	setBehavior(ctx, t, e, &v1.SetBehaviorRequest{Network: "sms", SendError: "refused", NotSent: true})
	sendAll(t, e, sam, "sms", "never")
	fails("a network that asks")

	setBehavior(ctx, t, e, &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "refused", NotSent: true})
	sendAll(t, e, sam, "whatsapp", "again")
	e.Eventually("the plan of a new try", func() bool { d := state(); return d.Status == queued && d.NextTryAt != nil })
	if err := e.Hub.WorkSend(ctx, state().Id, 1); err != nil {
		t.Fatal(err)
	}
	fails("the end of the tries")

	setBehavior(ctx, t, e, &v1.SetBehaviorRequest{Network: "whatsapp"})
	Must(e.RetryDelivery(ctx, &v1.RetryDeliveryRequest{DeliveryId: state().Id}))(t)
	e.Eventually("the message", func() bool { return slices.Equal(e.Sent(), []string{"whatsapp:again"}) })
}
