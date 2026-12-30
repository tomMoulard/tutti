package hub_test

import (
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func calls(t *testing.T, e *Env) []*v1.PastCall {
	t.Helper()
	return Must(e.ListCalls(t.Context(), &v1.ListCallsRequest{}))(t).Calls
}

// ring simulates an incoming call that rings now.
func ring(t *testing.T, e *Env, network, address, name string) string {
	t.Helper()
	id := Must(e.Fake.ReceiveCall(t.Context(), &v1.ReceiveCallRequest{Network: network, FromAddress: address, FromName: name}))(t).CallId
	e.Eventually("ring", func() bool {
		active := Must(e.ListActiveCalls(t.Context(), &v1.ListActiveCallsRequest{}))(t).Calls
		return len(active) == 1 && active[0].Id == id
	})
	return id
}

func miss(t *testing.T, e *Env, network, address, name string) {
	t.Helper()
	before := len(calls(t, e))
	id := ring(t, e, network, address, name)
	Must(e.Fake.MissCall(t.Context(), &v1.MissCallRequest{Network: network, CallId: id}))(t)
	// The line of the activity comes a moment after the end of the call.
	e.Eventually("missed", func() bool { c := calls(t, e); return len(c) == before+1 && c[0].Missed })
}

func TestCallHistory(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "a")
	if c := calls(t, e); len(c) != 0 {
		t.Fatalf("calls before the first one = %v", c)
	}

	call := Must(e.StartCall(ctx, &v1.StartCallRequest{PersonId: alice, Network: "whatsapp", Address: "+33600000002"}))(t).Call
	if c := calls(t, e); len(c) != 0 {
		t.Errorf("an active call is in the history: %v", c)
	}
	Must(e.EndCall(ctx, &v1.EndCallRequest{CallId: call.Id}))(t)
	declined := ring(t, e, "whatsapp", "+33600000002", "Alice")
	Must(e.EndCall(ctx, &v1.EndCallRequest{CallId: declined}))(t)
	miss(t, e, "sms", "+33600000003", "Bob")

	c := calls(t, e)
	if len(c) != 3 || c[0].Call.PersonName != "Bob" || c[1].Call.Id != declined || c[2].Call.Id != call.Id {
		t.Fatalf("history = %v", c)
	}
	if c[1].Missed || c[1].ActivityId != "" || c[2].Missed || c[2].Call.Incoming {
		t.Errorf("a declined call or your own call is missed: %v", c)
	}
	if b := c[0].Back; b.GetNetwork() != "sms" || b.Address != "+33600000003" || !b.InApp || c[0].AccountId == "" {
		t.Errorf("way back = %v", b)
	}
	if m := Must(e.ListCalls(ctx, &v1.ListCallsRequest{OnlyMissed: true}))(t).Calls; len(m) != 1 || m[0].Call.Id != c[0].Call.Id {
		t.Errorf("missed calls = %v", m)
	}

	a := activity(t, e, v1.ActivityKind_ACTIVITY_KIND_CALL)
	if a.UnreadCalls != 1 || len(a.Items) != 1 || a.Items[0].RangSeconds < 1 {
		t.Errorf("activity of the call = %v", a)
	}
	Must(e.MarkActivityRead(ctx, &v1.MarkActivityReadRequest{Ids: []string{c[0].ActivityId}}))(t)
	if n := activity(t, e).UnreadCalls; n != 0 {
		t.Errorf("%d new calls after the user saw them", n)
	}
	if c := calls(t, e)[0]; !c.Missed || c.ActivityId != "" {
		t.Errorf("a call that the user saw = %v", c)
	}
}

// A call with a hidden chat shows only while the hidden chats are open.
func TestCallHistoryHidesHiddenChats(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	miss(t, e, "whatsapp", "+33600000002", "Alice")
	alice := calls(t, e)[0].Call.PersonId
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: alice}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if c := calls(t, e); len(c) != 0 {
		t.Errorf("a hidden chat is in the calls: %v", c)
	}
	if n := activity(t, e).UnreadCalls; n != 0 {
		t.Errorf("the number of missed calls tells of a hidden chat: %d", n)
	}
}

func TestMuteAndVideo(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	yes, no := true, false
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "a")
	get := func(id string) *v1.Call { return Must(e.GetCall(ctx, &v1.GetCallRequest{CallId: id}))(t).Call }

	call := Must(e.StartCall(ctx, &v1.StartCallRequest{PersonId: alice, Network: "whatsapp", Video: true}))(t).Call
	if !call.Video || call.Muted || !call.CanMute || !call.CanVideo {
		t.Errorf("video call = %v", call)
	}
	e.Eventually("answer", func() bool { return get(call.Id).State == v1.CallState_CALL_STATE_CONNECTED })
	Must(e.UpdateCall(ctx, &v1.UpdateCallRequest{CallId: call.Id, Muted: &yes}))(t)
	if c := get(call.Id); !c.Muted || !c.Video {
		t.Errorf("after mute = %v", c)
	}
	Must(e.UpdateCall(ctx, &v1.UpdateCallRequest{CallId: call.Id, Video: &no}))(t)
	if c := get(call.Id); !c.Muted || c.Video {
		t.Errorf("after the end of the video = %v", c)
	}
	Must(e.EndCall(ctx, &v1.EndCallRequest{CallId: call.Id}))(t)
	if c := calls(t, e)[0].Call; !c.Video {
		t.Errorf("the history forgot the video: %v", c)
	}
	_, err := e.UpdateCall(ctx, &v1.UpdateCallRequest{CallId: call.Id, Muted: &yes})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// The simulated phone has mute, but no video.
	id := ring(t, e, "sms", "+33600000003", "Bob")
	_, err = e.UpdateCall(ctx, &v1.UpdateCallRequest{CallId: id, Muted: &yes})
	wantCode(t, err, connect.CodeFailedPrecondition)
	Must(e.AnswerCall(ctx, &v1.AnswerCallRequest{CallId: id}))(t)
	e.Eventually("answer", func() bool { return get(id).State == v1.CallState_CALL_STATE_CONNECTED })
	_, err = e.UpdateCall(ctx, &v1.UpdateCallRequest{CallId: id, Video: &yes})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if c := get(id); !c.CanMute || c.CanVideo || c.Video {
		t.Errorf("phone call = %v", c)
	}
}

func TestCallOptions(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "a")
	other := e.Receive("telegram", "@alice", "Alice", "b")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: alice, MergePersonId: other}))(t)
	o := chat(t, e, alice).CallOptions
	if len(o) != 2 || o[0].Address != "+33600000002" || !o[0].CanVideo || o[1].Address != "@alice" || o[1].CanVideo || o[0].LastUsed || o[1].LastUsed {
		t.Fatalf("options = %v", o)
	}
	call := Must(e.StartCall(ctx, &v1.StartCallRequest{PersonId: alice, Network: "telegram"}))(t).Call
	Must(e.EndCall(ctx, &v1.EndCallRequest{CallId: call.Id}))(t)
	if o := chat(t, e, alice).CallOptions; o[0].LastUsed || !o[1].LastUsed {
		t.Errorf("last used = %v", o)
	}
	// The address of the last call is stronger than the one with the latest message.
	second := e.Receive("telegram", "@alice2", "Alice", "newer")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: alice, MergePersonId: second}))(t)
	if o := chat(t, e, alice).CallOptions; len(o) != 2 || o[1].Address != "@alice" || !o[1].LastUsed {
		t.Errorf("address of the last call = %v", o)
	}

	bob := e.Receive("slack", "U0BOB", "Bob", "c")
	if o := chat(t, e, bob).CallOptions; len(o) != 1 || o[0].InApp || o[0].Address != "U0BOB" || o[0].CanVideo {
		t.Errorf("Slack options = %v", o)
	}

	// A sender with a name in place of a number takes no call.
	carl := e.Receive("sms", "+33600000004", "Carl", "d")
	shop := e.Receive("sms", "CarlShop", "Carl", "newer")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: carl, MergePersonId: shop}))(t)
	if o := chat(t, e, carl).CallOptions; len(o) != 1 || o[0].Address != "+33600000004" {
		t.Errorf("options with a sender without a number = %v", o)
	}
}

// The network tells the end of a call at any time, also before or after the
// answer of EndCall. It is never a missed call when the user declined.
func TestDeclinedCallIsNeverMissed(t *testing.T) {
	t.Parallel()
	e := Start(t)
	for range 20 {
		id := ring(t, e, "whatsapp", "+33600000002", "Alice")
		Must(e.EndCall(t.Context(), &v1.EndCallRequest{CallId: id}))(t)
	}
	miss(t, e, "whatsapp", "+33600000002", "Alice")
	if m := Must(e.ListCalls(t.Context(), &v1.ListCallsRequest{OnlyMissed: true}))(t).Calls; len(m) != 1 {
		t.Errorf("%d missed calls, want only the last one", len(m))
	}
}
