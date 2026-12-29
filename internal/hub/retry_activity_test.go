package hub_test

import (
	"slices"
	"strings"
	"testing"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestRetryKeepsTheLineOfTheOtherFailedNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, _, _ := relayTeam(t, e)
	for _, n := range []string{"whatsapp", "sms"} {
		Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: n, SendError: "offline"}))(t)
	}
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "great"}))(t)
	failed := func() map[string]string {
		out := map[string]string{}
		m := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team.Id}))(t).Messages
		for _, d := range m[len(m)-1].Deliveries {
			if d.Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED {
				out[d.Network] = d.Id
			}
		}
		return out
	}
	lines := func() int { return len(activity(t, e, v1.ActivityKind_ACTIVITY_KIND_FAILED).Items) }
	e.Eventually("two networks fail", func() bool { return len(failed()) == 2 && lines() > 0 })
	retry := func(network string) {
		t.Helper()
		Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: network}))(t)
		Must(e.RetryDelivery(ctx, &v1.RetryDeliveryRequest{DeliveryId: failed()[network]}))(t)
		e.Eventually("the message leaves on "+network, func() bool {
			return slices.ContainsFunc(e.Sent(), func(s string) bool { return strings.HasPrefix(s, network+":") && strings.HasSuffix(s, "great") })
		})
	}
	retry("whatsapp")
	if n := lines(); n == 0 || len(failed()) != 1 {
		t.Errorf("%d lines in the activity while SMS is failed: %v", n, failed())
	}
	retry("sms")
	if n := lines(); n != 0 {
		t.Errorf("%d lines in the activity after all the networks", n)
	}
}
