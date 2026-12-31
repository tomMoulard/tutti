package hub_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const aliceChat = "direct:+33600000002"

// timed is a message of Alice that deletes itself.
func timed(network, body string, seconds int32) *v1.ReceiveRequest {
	r := alice(body)
	r.Network, r.TimerSeconds = network, seconds
	return r
}

func timers(t *testing.T, e *Env, person string) []*v1.ChatTimer {
	t.Helper()
	return chat(t, e, person).Timers
}

func gone(t *testing.T, e *Env, id string) {
	t.Helper()
	e.Eventually("the deletion of "+id, func() bool {
		return count(t, e, "SELECT count(*) FROM message WHERE id = $1", id) == 0
	})
}

func keepTimed(on bool) *v1.ChatOptions { return &v1.ChatOptions{KeepTimed: &on} }

func TestTuttiDeletesATimedMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	stays, _ := receive(t, e, alice("stays"))
	id, _ := receive(t, e, timed("whatsapp", "soon gone", 2))
	person := personOf(t, e, "Alice")
	m := byID(t, e, id)
	if left := m.ExpiresAt.AsTime().Sub(m.SentAt.AsTime()); m.TimerSeconds != 2 || left != 2*time.Second || m.KeepsCopy {
		t.Errorf("message = %d seconds, gone after %s, kept %v", m.TimerSeconds, left, m.KeepsCopy)
	}
	// A pin and a star do not keep it.
	Must(e.PinMessage(t.Context(), &v1.PinMessageRequest{MessageId: id, Pinned: true}))(t)
	gone(t, e, id)
	if got := bodies(chat(t, e, person).Messages); got != "stays" {
		t.Errorf("messages = %q", got)
	}
	if m := byID(t, e, stays); m.TimerSeconds != 0 || m.ExpiresAt != nil {
		t.Errorf("a message without a timer = %v", m)
	}
}

func TestTimeOfAReceivedMessageStartsAtTheReading(t *testing.T) {
	t.Parallel()
	e := Start(t)
	id, _ := receive(t, e, timed("signal", "secret", 2))
	person := personOf(t, e, "Alice")
	if m := byID(t, e, id); m.TimerSeconds != 2 || m.ExpiresAt != nil {
		t.Errorf("before the reading = %v", m)
	}
	time.Sleep(2500 * time.Millisecond)
	if m := byID(t, e, id); m.ExpiresAt != nil {
		t.Errorf("the time started without a reading: %v", m)
	}
	look(t, e, person)
	gone(t, e, id)
}

func TestTimerOfAChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	set := func(network string, seconds int32) error {
		_, err := e.SetTimer(ctx, &v1.SetTimerRequest{PersonId: person, AccountId: accountOf(t, e, network, ""), Network: network, Seconds: seconds})
		return err
	}
	const day = 24 * 60 * 60
	if got := timers(t, e, person); len(got) != 1 || got[0].Network != "whatsapp" || got[0].Seconds != 0 || !slices.Equal(got[0].Choices, []int32{day, 7 * day, 90 * day}) || got[0].AccountId == "" {
		t.Errorf("timers = %v", got)
	}
	if err := set("whatsapp", day); err != nil {
		t.Fatal(err)
	}
	if got := timers(t, e, person)[0]; got.Seconds != day {
		t.Errorf("timer = %v", got)
	}
	if got := signals(t, e); !slices.Contains(got, "whatsapp timer "+aliceChat+" 24h0m0s") {
		t.Errorf("signals = %q", got)
	}
	// The new messages have the timer, in the two directions.
	mine := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "mine"})
	e.Eventually("the time of my message", func() bool { return byID(t, e, mine.Id).ExpiresAt != nil })
	theirs, _ := receive(t, e, alice("theirs"))
	for _, id := range []string{mine.Id, theirs} {
		if m := byID(t, e, id); m.TimerSeconds != day || m.ExpiresAt.AsTime().Sub(m.SentAt.AsTime()).Round(time.Minute) != 24*time.Hour {
			t.Errorf("%s = %v", m.Body, m)
		}
	}
	// Alice turns it off.
	Must(e.Fake.SetPeerTimer(ctx, &v1.SetPeerTimerRequest{Network: "whatsapp", ConversationId: aliceChat}))(t)
	e.Eventually("the end of the timer", func() bool { return timers(t, e, person)[0].Seconds == 0 })

	wantCode(t, set("whatsapp", 60), connect.CodeInvalidArgument)
	wantCode(t, set("sms", day), connect.CodeFailedPrecondition)
	wantCode(t, set("signal", day), connect.CodeNotFound)
	breaks(t, e, "whatsapp", "no network")
	wantCode(t, set("whatsapp", day), connect.CodeUnavailable)
	_, err := e.SetTimer(ctx, &v1.SetTimerRequest{Network: "whatsapp"})
	wantCode(t, err, connect.CodeInvalidArgument)

	// Only the app of Instagram changes its timer, but Tutti shows it.
	receive(t, e, timed("instagram", "photo", 60))
	for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
		if p := c.GetPersonId(); c.Networks[0] == "instagram" {
			if got := timers(t, e, p); len(got) != 1 || got[0].Seconds != 60 || len(got[0].Choices) != 0 {
				t.Errorf("timers of Instagram = %v", got)
			}
			_, err := e.SetTimer(ctx, &v1.SetTimerRequest{PersonId: p, AccountId: accountOf(t, e, "instagram", ""), Network: "instagram", Seconds: day})
			wantCode(t, err, connect.CodeFailedPrecondition)
		}
	}
}

func TestTimerOfAGroup(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "signal", Title: "Climbing", Members: []*v1.FakeContact{
		{Address: "+33600000002", Name: "Alice"}, {Address: "+33600000003", Name: "Bob"},
	}}))(t).GroupId
	r := alice("hello")
	r.Network, r.GroupId = "signal", group
	receive(t, e, r)
	team := chatOf(t, e, "Climbing").GetTeamId()
	Must(e.SetTimer(ctx, &v1.SetTimerRequest{TeamId: team, AccountId: accountOf(t, e, "signal", ""), Network: "signal", Seconds: 3600}))(t)
	if got := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t).Timers; len(got) != 1 || got[0].Seconds != 3600 || got[0].TeamId != team {
		t.Errorf("timers = %v", got)
	}
	Must(e.Fake.SetPeerTimer(ctx, &v1.SetPeerTimerRequest{Network: "signal", ConversationId: group, Seconds: 60}))(t)
	e.Eventually("the new timer", func() bool {
		return Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t).Timers[0].Seconds == 60
	})
}

func TestTuttiKeepsATimedMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	choose := func(o *v1.ChatOptions) {
		t.Helper()
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: o}))(t)
	}
	on, off := true, false
	kept := func(what string) string {
		t.Helper()
		id, _ := receive(t, e, timed("whatsapp", what, 1))
		e.Eventually("the end of the time", func() bool {
			return count(t, e, "SELECT count(*) FROM message WHERE id = $1 AND kept", id) == 1
		})
		if m := byID(t, e, id); !m.KeepsCopy || m.ExpiresAt == nil {
			t.Errorf("%s = %v", what, m)
		}
		return id
	}
	// The settings, then the network, then the chat.
	changeSettings(t, e, func(s *v1.Settings) { s.KeepTimed = true })
	first := kept("kept by the settings")
	if got := timers(t, e, person)[0]; !got.KeepsBySettings {
		t.Errorf("timer = %v", got)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{"whatsapp": {KeepTimed: &off}} })
	id, _ := receive(t, e, timed("whatsapp", "gone by the network", 1))
	gone(t, e, id)
	if got := timers(t, e, person)[0]; got.KeepsBySettings {
		t.Errorf("timer = %v", got)
	}
	choose(keepTimed(true))
	kept("kept by the chat")
	changeSettings(t, e, func(s *v1.Settings) { s.NetworkRules["whatsapp"].KeepTimed = &on })
	choose(keepTimed(false))
	id, _ = receive(t, e, timed("whatsapp", "gone by the chat", 1))
	gone(t, e, id)
	// A message that stayed at the end of its time stays for good.
	if m := byID(t, e, first); !m.KeepsCopy {
		t.Errorf("a kept message = %v", m)
	}
}

// A network can give an old message again after a new login.
func TestAMessageWhoseTimeIsOverDoesNotComeBack(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, alice("hello"))
	old := timed("whatsapp", "old", 60)
	old.DaysAgo = 40
	Must(e.Fake.Receive(t.Context(), old))(t)
	person := personOf(t, e, "Alice")
	Must(e.LoadOlderMessages(t.Context(), &v1.LoadOlderMessagesRequest{PersonId: person}))(t)
	if got := bodies(chat(t, e, person).Messages); got != "hello" {
		t.Errorf("messages = %q", got)
	}
}

// A message that waits in the queue of Tutti has no time, because it did not
// leave.
func TestAMessageThatDoesNotLeaveStays(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, timed("whatsapp", "hello", 3600))
	person := personOf(t, e, "Alice")
	Must(e.Fake.SetPeerTimer(t.Context(), &v1.SetPeerTimerRequest{Network: "whatsapp", ConversationId: aliceChat, Seconds: 1}))(t)
	breaks(t, e, "whatsapp", "no network")
	m := say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "mine"})
	if m.ExpiresAt != nil {
		t.Errorf("message = %v", m)
	}
}

func TestDatabaseProblemKeepsATimedMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	account := accountOf(t, e, "whatsapp", "")
	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.SetTimer, &v1.SetTimerRequest{PersonId: person, AccountId: account, Network: "whatsapp", Seconds: 86400})
	})
}

// A merge keeps the timed messages when one of the chats keeps them, and a chat
// that leaves another one has its value.
func TestMergeAndSplitKeepTheTimedMessages(t *testing.T) {
	t.Parallel()
	on, off := true, false
	for name, x := range map[string]struct {
		slack, kept, moved, want *bool
	}{
		"the moved chat keeps them":             {moved: &on, want: &on},
		"the kept chat keeps them":              {kept: &on, moved: &off, want: &on},
		"the network of the moved chat does it": {slack: &on, kept: &off, want: &on},
		"both chats delete them":                {slack: &on, kept: &off, moved: &off, want: &off},
		"no chat has a value":                   {slack: &on},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, ctx := Start(t), t.Context()
			kept := e.Receive("whatsapp", "+33600000002", "Alice", "one")
			moved := e.Receive("slack", "U0ALICE", "Alice at work", "two")
			changeSettings(t, e, func(s *v1.Settings) {
				s.NetworkRules = map[string]*v1.NetworkRules{"slack": {KeepTimed: x.slack}}
			})
			choose := func(person string, value *bool) {
				t.Helper()
				Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{KeepTimed: value}}))(t)
			}
			same := func(when, person string, want *bool) {
				t.Helper()
				got := Must(e.Hub.ChatOptions(ctx, person))(t).KeepTimed
				if (got == nil) != (want == nil) || got != nil && *got != *want {
					t.Errorf("%s: keeps = %v, want %v", when, got, want)
				}
			}
			choose(kept, x.kept)
			choose(moved, x.moved)
			merge := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: moved}))(t).MergeId
			same("after the merge", kept, x.want)
			choose(kept, &on)
			Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: merge}))(t)
			same("after the undo", moved, &on)
			Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: moved}))(t)
			choose(kept, &on)
			split := Must(e.SplitPerson(ctx, &v1.SplitPersonRequest{PersonId: kept, IdentityId: identity(t, e, kept, "slack")}))(t).PersonId
			same("after the split", split, &on)
		})
	}
}

// A new group with the same people is the same chat, so its value counts from
// the first message.
func TestANewGroupKeepsTheTimedMessages(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	send := func(network, title, body string, seconds int32) string {
		t.Helper()
		r := timed(network, body, seconds)
		r.GroupId = Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: network, Title: title, Members: []*v1.FakeContact{
			{Address: "+33600000002", Name: "Alice"}, {Address: "+33600000003", Name: "Bob"},
		}}))(t).GroupId
		id, _ := receive(t, e, r)
		return id
	}
	send("whatsapp", "Climbing", "hello", 0)
	team := chatOf(t, e, "Climbing").GetTeamId()
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: team}, Options: keepTimed(true)}))(t)
	id := send("whatsapp", "Climbing again", "kept", 1)
	if got := count(t, e, "SELECT count(DISTINCT team_id) FROM message"); got != 2 {
		t.Fatalf("%d teams, want 2", got)
	}
	e.Eventually("the end of the time", func() bool {
		return count(t, e, "SELECT count(*) FROM message WHERE id = $1 AND kept", id) == 1
	})
}
