package hub_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"google.golang.org/protobuf/proto"
)

func wantCode(t *testing.T, err error, code connect.Code) {
	t.Helper()
	if connect.CodeOf(err) != code {
		t.Errorf("error = %v, want code %s", err, code)
	}
}

func bodies(messages []*v1.Message) string {
	out := make([]string, len(messages))
	for i, m := range messages {
		out[i] = m.Body
	}
	return strings.Join(out, "|")
}

func chat(t *testing.T, e *Env, person string, networks ...string) *v1.GetPersonChatResponse {
	t.Helper()
	return Must(e.GetPersonChat(t.Context(), &v1.GetPersonChatRequest{PersonId: person, Networks: networks}))(t)
}

// mergedFriend is one friend with SMS for personal matters and WhatsApp for work.
func mergedFriend(t *testing.T, e *Env) string {
	t.Helper()
	sms := e.Receive("sms", "+33600000001", "Sam", "beer?")
	e.Receive("whatsapp", "+33600000001", "Sam R", "contract?")
	s := Must(e.ListMergeSuggestions(t.Context(), &v1.ListMergeSuggestionsRequest{}))(t).Suggestions
	if len(s) != 1 || !strings.Contains(s[0].Reason, "+33 6 00 00 00 01") {
		t.Fatalf("suggestions = %v", s)
	}
	Must(e.MergePersons(t.Context(), &v1.MergePersonsRequest{KeepPersonId: s[0].Keep.Id, MergePersonId: s[0].Merge.Id}))(t)
	return sms
}

func TestOneChatPerPersonWithNetworkFilter(t *testing.T) {
	t.Parallel()
	e := Start(t)
	sam := mergedFriend(t, e)
	if chats := Must(e.ListChats(t.Context(), &v1.ListChatsRequest{}))(t).Chats; len(chats) != 1 || len(chats[0].Networks) != 2 || len(chats[0].Identities) != 2 {
		t.Errorf("chats = %v", chats)
	}
	if got := chat(t, e, sam); bodies(got.Messages) != "beer?|contract?" || got.DefaultNetwork != "whatsapp" {
		t.Errorf("all: %s, default %s", bodies(got.Messages), got.DefaultNetwork)
	}
	if got := chat(t, e, sam, "sms"); bodies(got.Messages) != "beer?" || got.DefaultNetwork != "sms" {
		t.Errorf("sms: %s, default %s", bodies(got.Messages), got.DefaultNetwork)
	}
	Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "yes!"}))(t)
	e.Eventually("send", func() bool { return slices.Equal(e.Sent(), []string{"sms:yes!"}) })
	e.Eventually("sent status", func() bool {
		m := chat(t, e, sam).Messages
		return len(m) == 3 && m[2].Deliveries[0].Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT
	})
}

func TestFailedMessageNeverChangesNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	sam := mergedFriend(t, e)
	Must(e.Fake.SetBehavior(t.Context(), &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "offline"}))(t)
	Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: sam, Network: "whatsapp", Body: "signed"}))(t)
	var d *v1.Delivery
	e.Eventually("failure", func() bool {
		d = chat(t, e, sam).Messages[2].Deliveries[0]
		return d.Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED
	})
	if d.Error != "offline" || len(e.Sent()) != 0 {
		t.Errorf("error %q, sent %v", d.Error, e.Sent())
	}
	Must(e.Fake.SetBehavior(t.Context(), &v1.SetBehaviorRequest{Network: "whatsapp"}))(t)
	Must(e.RetryDelivery(t.Context(), &v1.RetryDeliveryRequest{DeliveryId: d.Id}))(t)
	e.Eventually("retry", func() bool { return slices.Equal(e.Sent(), []string{"whatsapp:signed"}) })
	e.Eventually("sent", func() bool {
		return chat(t, e, sam).Messages[2].Deliveries[0].Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT
	})
	_, err := e.RetryDelivery(t.Context(), &v1.RetryDeliveryRequest{DeliveryId: d.Id})
	wantCode(t, err, connect.CodeNotFound)
}

func TestSendIsOrderedAndIdempotent(t *testing.T) {
	t.Parallel()
	e := Start(t)
	bob := e.Receive("sms", "+33600000003", "Bob", "hi")
	var want []string
	for _, b := range []string{"1", "2", "3", "4", "5"} {
		for range 2 {
			Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: bob, Network: "sms", Body: b, ClientId: "c" + b}))(t)
		}
		want = append(want, "sms:"+b)
	}
	e.Eventually("all sent", func() bool { return len(e.Sent()) >= 5 })
	if got := e.Sent(); !slices.Equal(got, want) {
		t.Errorf("sent %v", got)
	}
	_, err := e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: bob, Network: "slack", Body: "x"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: bob, Body: "x"})
	wantCode(t, err, connect.CodeInvalidArgument)
}

func TestUndoMerge(t *testing.T) {
	t.Parallel()
	e := Start(t)
	sam := mergedFriend(t, e)
	m := Must(e.ListMerges(t.Context(), &v1.ListMergesRequest{}))(t).Merges[0]
	Must(e.UndoMerge(t.Context(), &v1.UndoMergeRequest{MergeId: m.Id}))(t)
	if got := bodies(chat(t, e, sam).Messages); got != "beer?" {
		t.Errorf("after the undo: %s", got)
	}
	s := Must(e.ListMergeSuggestions(t.Context(), &v1.ListMergeSuggestionsRequest{}))(t).Suggestions
	if len(s) != 1 {
		t.Fatalf("suggestions = %v", s)
	}
	Must(e.DismissMergeSuggestion(t.Context(), &v1.DismissMergeSuggestionRequest{PersonId: s[0].Merge.Id, OtherPersonId: s[0].Keep.Id}))(t)
	if s := Must(e.ListMergeSuggestions(t.Context(), &v1.ListMergeSuggestionsRequest{}))(t).Suggestions; len(s) != 0 {
		t.Errorf("a dismissed suggestion came back: %v", s)
	}
}

func TestTopics(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	work := Must(e.CreateTopic(ctx, &v1.CreateTopicRequest{Name: "Work"}))(t).Topic.Id
	Must(e.SetTopicRule(ctx, &v1.SetTopicRuleRequest{PersonId: sam, Network: "whatsapp", TopicId: work}))(t)
	topic := func() *v1.GetPersonChatResponse {
		return Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: sam, TopicId: work}))(t)
	}
	if got := topic(); bodies(got.Messages) != "contract?" || got.DefaultNetwork != "whatsapp" {
		t.Errorf("rule: %s, default %s", bodies(got.Messages), got.DefaultNetwork)
	}
	all := chat(t, e, sam).Messages
	Must(e.SetMessageTopic(ctx, &v1.SetMessageTopicRequest{MessageId: all[0].Id, TopicId: work}))(t)
	Must(e.SetMessageTopic(ctx, &v1.SetMessageTopicRequest{MessageId: all[1].Id}))(t)
	if got := bodies(topic().Messages); got != "beer?" {
		t.Errorf("manual topics: %s", got)
	}
	Must(e.SetMessageTopic(ctx, &v1.SetMessageTopicRequest{MessageId: all[1].Id, UseRule: true}))(t)
	if got := bodies(topic().Messages); got != "beer?|contract?" {
		t.Errorf("rule again: %s", got)
	}
}

func relayTeam(t *testing.T, e *Env) (team *v1.Team, alice, bob string) {
	t.Helper()
	alice = e.Receive("whatsapp", "+33600000002", "Alice", "a")
	bob = e.Receive("sms", "+33600000003", "Bob", "b")
	carol := e.Receive("slack", "U0CAROL", "Carol", "c")
	members := []*v1.TeamMemberInput{{PersonId: alice}, {PersonId: bob}, {PersonId: carol}}
	p := Must(e.PreviewTeam(t.Context(), &v1.PreviewTeamRequest{Name: "Trip", Members: members}))(t)
	if p.Mode != v1.TeamMode_TEAM_MODE_RELAY || len(p.Notices) != 3 || !strings.Contains(strings.Join(p.Warnings, " "), "Slack leave the company") {
		t.Fatalf("preview = %v", p)
	}
	_, err := e.CreateTeam(t.Context(), &v1.CreateTeamRequest{Name: "Trip", Members: members})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if len(e.Sent()) != 0 {
		t.Fatalf("a preview or a refused team sent %v", e.Sent())
	}
	team = Must(e.CreateTeam(t.Context(), &v1.CreateTeamRequest{Name: "Trip", Members: members, AcceptRelay: true}))(t).Team
	e.Eventually("notices", func() bool { return len(e.Sent()) == 3 })
	return team, alice, bob
}

func TestRelayTeam(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, alice, bob := relayTeam(t, e)
	for _, s := range e.Sent() {
		if strings.HasPrefix(s, "sms:") != strings.Contains(s, "#trip") {
			t.Errorf("only the SMS notice explains the tag: %s", s)
		}
	}
	groupOf := func(network string) string {
		for _, m := range Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages {
			if m.Network == network && m.Group {
				return m.ConversationId
			}
		}
		t.Fatalf("no %s group", network)
		return ""
	}
	after := func(n int) []string {
		e.Eventually("relay", func() bool { return len(e.Sent()) >= n })
		time.Sleep(200 * time.Millisecond) // Time for a wrong extra copy.
		got := e.Sent()[n-2:]
		slices.Sort(got)
		return got
	}

	// Alice writes in the team group on WhatsApp.
	wa := e.Nets["whatsapp"]
	event := Must(wa.Receive(connector.Contact{Address: "+33600000002", Name: "Alice"}, groupOf("whatsapp"), "at 8?"))(t)
	wa.Emit(event) // The network repeats the event.
	if got := after(5); !slices.Equal(got, []string{"slack:Alice: at 8?", "sms:[#trip] Alice: at 8?"}) {
		t.Errorf("from Alice: %v", got)
	}
	// Bob uses the tag, in his normal SMS conversation.
	e.Receive("sms", "+33600000003", "Bob", "#Trip ok for me")
	if got := after(7); !slices.Equal(got, []string{"slack:Bob: ok for me", "whatsapp:Bob: ok for me"}) {
		t.Errorf("from Bob: %v", got)
	}
	// Without the tag, the message of Bob is private.
	e.Receive("sms", "+33600000003", "Bob", "do not tell Alice")
	// A direct WhatsApp message of Alice is private too.
	e.Receive("whatsapp", "+33600000002", "Alice", "do not tell Bob")
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "great"}))(t)
	e.Eventually("owner message", func() bool { return len(e.Sent()) >= 10 })
	time.Sleep(200 * time.Millisecond)
	got := e.Sent()[7:]
	slices.Sort(got)
	if !slices.Equal(got, []string{"slack:great", "sms:[#trip] great", "whatsapp:great"}) {
		t.Errorf("from the owner: %v", got)
	}
	tc := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team.Id}))(t)
	if b := bodies(tc.Messages[1:]); b != "at 8?|ok for me|great" || !tc.Messages[0].Notice {
		t.Errorf("team chat: %s", b)
	}
	if b := bodies(chat(t, e, bob).Messages); b != "b|do not tell Alice" {
		t.Errorf("chat with Bob: %s", b)
	}
	if b := bodies(chat(t, e, alice).Messages); b != "a|do not tell Bob" {
		t.Errorf("chat with Alice: %s", b)
	}
}

func TestSamePeopleOnTwoNetworksAreOneChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	group := func(network, title string, members ...*v1.FakeContact) {
		id := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: network, Title: title, Members: members}))(t).GroupId
		Must(e.Fake.Receive(ctx, &v1.ReceiveRequest{Network: network, GroupId: id, FromAddress: members[0].Address, FromName: members[0].Name, Body: "in " + title}))(t)
	}
	group("whatsapp", "Climbing", &v1.FakeContact{Address: "+33600000002", Name: "Alice"}, &v1.FakeContact{Address: "+33600000004", Name: "Dan"})
	group("telegram", "Gear", &v1.FakeContact{Address: "@alice", Name: "Alice"}, &v1.FakeContact{Address: "@dan", Name: "Dan"})
	teams := func() (out []*v1.Chat) {
		for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
			if c.GetTeamId() != "" {
				out = append(out, c)
			}
		}
		return out
	}
	e.Eventually("two groups", func() bool { return len(teams()) == 2 })
	changeSettings(t, e, func(s *v1.Settings) { s.NoMergeSuggestions = true })
	if s := Must(e.ListMergeSuggestions(ctx, &v1.ListMergeSuggestionsRequest{}))(t).Suggestions; len(s) != 0 {
		t.Errorf("the option is off, but Tutti suggests %v", s)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.NoMergeSuggestions = false })
	// The user confirms that each pair is one person.
	for range 2 {
		s := Must(e.ListMergeSuggestions(ctx, &v1.ListMergeSuggestionsRequest{}))(t).Suggestions[0]
		if s.Reason != "same name" {
			t.Errorf("reason = %s", s.Reason)
		}
		Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: s.Keep.Id, MergePersonId: s.Merge.Id}))(t)
	}
	got := teams()
	if len(got) != 1 || len(got[0].Networks) != 2 {
		t.Fatalf("team chats = %v", got)
	}
	tc := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: got[0].GetTeamId()}))(t)
	if len(tc.Teams) != 2 || len(tc.Messages) != 2 || tc.DefaultTeamId != tc.Messages[1].TeamId {
		t.Fatalf("chat = %v", tc)
	}
	// A message goes to the selected group only.
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: tc.Messages[0].TeamId, Body: "me"}))(t)
	e.Eventually("sent", func() bool { return len(e.Sent()) == 1 })
	only := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: tc.Teams[0].Id, OnlyTeamIds: []string{tc.Messages[1].TeamId}}))(t)
	if len(only.Messages) != 1 || only.DefaultTeamId != tc.Messages[1].TeamId {
		t.Errorf("filtered chat = %v", only)
	}
}

// A read uses many queries. New groups and merges between two of these queries
// must not cause an error.
func TestReadsAreConsistentDuringChanges(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	const rounds = 40
	changes := make(chan error, 1)
	var reads atomic.Int64
	go func() {
		changes <- func() error {
			// On a slow computer, the changes continue until there are enough reads.
			for i := 0; i < rounds || (reads.Load() < rounds && i < 10*rounds); i++ {
				a := &v1.FakeContact{Address: fmt.Sprintf("+336100000%02d", i), Name: fmt.Sprintf("A%d", i)}
				b := &v1.FakeContact{Address: fmt.Sprintf("+336200000%02d", i), Name: "Twin"}
				g, err := e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: a.Name, Members: []*v1.FakeContact{a, b}})
				if err != nil {
					return err
				}
				_, err = e.Fake.Receive(ctx, &v1.ReceiveRequest{Network: "whatsapp", GroupId: g.GroupId, FromAddress: a.Address, Body: "x"})
				if err != nil {
					return err
				}
				s, err := e.ListMergeSuggestions(ctx, &v1.ListMergeSuggestionsRequest{})
				if err != nil {
					return err
				}
				if len(s.Suggestions) > 0 {
					_, err = e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: s.Suggestions[0].Keep.Id, MergePersonId: s.Suggestions[0].Merge.Id})
					if err != nil {
						return err
					}
				}
			}
			return nil
		}()
	}()
	for ; ; reads.Add(1) {
		select {
		case err := <-changes:
			if err != nil {
				t.Fatal(err)
			}
			if n := reads.Load(); n < rounds {
				t.Errorf("only %d reads", n)
			}
			return
		default:
		}
		if _, err := e.ListChats(ctx, &v1.ListChatsRequest{}); err != nil {
			t.Fatalf("read %d: %v", reads.Load(), err)
		}
	}
}

func TestNativeTeam(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "a")
	dan := e.Receive("whatsapp", "+33600000004", "Dan", "d")
	members := []*v1.TeamMemberInput{{PersonId: alice}, {PersonId: dan}}
	team := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Duo", Members: members}))(t).Team
	if team.Mode != v1.TeamMode_TEAM_MODE_NATIVE {
		t.Fatalf("team = %v", team)
	}
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "hello"}))(t)
	e.Eventually("sent", func() bool { return len(e.Sent()) == 1 })
	m := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages[0]
	if !m.Group || len(m.To) != 2 || m.Body != "hello" {
		t.Errorf("sent %v", m)
	}
	p := Must(e.PreviewTeam(ctx, &v1.PreviewTeamRequest{Name: "Again", Members: members}))(t)
	if !strings.Contains(strings.Join(p.Warnings, ""), "already: Duo") {
		t.Errorf("warnings = %v", p.Warnings)
	}
}

func TestEditAndDelete(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	r := Must(e.Fake.Receive(ctx, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000003", FromName: "Bob", Body: "helo"}))(t)
	bob := e.Receive("sms", "+33600000003", "Bob", "second")
	Must(e.Fake.EditReceived(ctx, &v1.EditReceivedRequest{Network: "sms", ConversationId: r.ConversationId, ExternalId: r.ExternalId, Body: "hello"}))(t)
	e.Eventually("edit", func() bool { m := chat(t, e, bob).Messages[0]; return m.Edited && m.Body == "hello" })
	Must(e.Fake.DeleteReceived(ctx, &v1.DeleteReceivedRequest{Network: "sms", ConversationId: r.ConversationId, ExternalId: r.ExternalId}))(t)
	e.Eventually("delete", func() bool { m := chat(t, e, bob).Messages[0]; return m.Deleted && m.Body == "" })
}

// An edit and a deletion change no time and no number of the chat list. The
// event must name the chat, because a device has a copy of the chat to load again.
func TestEditAndDeleteNameTheirChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx, cancel := context.WithCancel(t.Context())
	r := Must(e.Fake.Receive(ctx, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000003", FromName: "Bob", Body: "helo"}))(t)
	bob := e.Receive("sms", "+33600000003", "Bob", "second")
	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	if !stream.Receive() {
		t.Fatal(stream.Err())
	}
	chats, done := make(chan string, 100), make(chan struct{})
	go func() {
		defer close(done)
		for stream.Receive() {
			if stream.Msg().Kind == v1.ChangeKind_CHANGE_KIND_CHAT {
				chats <- stream.Msg().PersonId
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	next := func(what string) {
		t.Helper()
		select {
		case got := <-chats:
			if got != bob {
				t.Errorf("%s: the event names the chat %q, want %q", what, got, bob)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: no event", what)
		}
	}
	Must(e.Fake.EditReceived(ctx, &v1.EditReceivedRequest{Network: "sms", ConversationId: r.ConversationId, ExternalId: r.ExternalId, Body: "hello"}))(t)
	next("edit")
	Must(e.Fake.DeleteReceived(ctx, &v1.DeleteReceivedRequest{Network: "sms", ConversationId: r.ConversationId, ExternalId: r.ExternalId}))(t)
	next("deletion")
}

func TestScheduledMessages(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	bob := e.Receive("sms", "+33600000003", "Bob", "hi")
	schedule := func(body string, in time.Duration) string {
		return Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: bob, Network: "sms", Body: body, SendAt: timestamppb.New(time.Now().Add(in))}))(t).MessageId
	}
	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: bob, Network: "sms", Body: "x", SendAt: timestamppb.New(time.Now().Add(-time.Hour))})
	wantCode(t, err, connect.CodeInvalidArgument)

	soon, cancelled, now := schedule("soon", 2*time.Second), schedule("cancelled", 2*time.Second), schedule("draft", time.Hour)
	if c := chat(t, e, bob); bodies(c.Messages) != "hi" || len(c.Scheduled) != 3 || c.Scheduled[2].Id != now {
		t.Errorf("messages %s, scheduled %s", bodies(c.Messages), bodies(c.Scheduled))
	}
	Must(e.CancelScheduled(ctx, &v1.CancelScheduledRequest{MessageId: cancelled}))(t)
	e.Eventually("scheduled send", func() bool { return slices.Equal(e.Sent(), []string{"sms:soon"}) })
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: now, Body: "now", SendNow: true}))(t)
	e.Eventually("send now", func() bool { return slices.Equal(e.Sent(), []string{"sms:soon", "sms:now"}) })
	_, err = e.CancelScheduled(ctx, &v1.CancelScheduledRequest{MessageId: soon})
	wantCode(t, err, connect.CodeNotFound)

	// The computer was off for two hours at the planned time.
	late := schedule("late", time.Hour)
	past := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	for _, sql := range []string{
		`UPDATE message SET scheduled_at = $2 WHERE id = $1`,
		`UPDATE river_job SET scheduled_at = $2, args = jsonb_set(args, '{at}', to_jsonb($2::timestamptz)) WHERE args->>'message_id' = $1`,
	} {
		if _, err := e.Pool.Exec(ctx, sql, late, past); err != nil {
			t.Fatal(err)
		}
	}
	e.Eventually("late message fails", func() bool {
		m := chat(t, e, bob).Messages
		d := m[len(m)-1].Deliveries
		return len(d) == 1 && strings.Contains(d[0].Error, "off at the scheduled time")
	})
	if len(e.Sent()) != 2 {
		t.Errorf("sent %v", e.Sent())
	}
}

func TestCalls(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "a")
	carol := e.Receive("slack", "U0CAROL", "Carol", "c")
	state := func(id string) v1.CallState {
		return Must(e.GetCall(ctx, &v1.GetCallRequest{CallId: id}))(t).Call.State
	}
	call := Must(e.StartCall(ctx, &v1.StartCallRequest{PersonId: alice, Network: "whatsapp"}))(t).Call
	_, err := e.StartCall(ctx, &v1.StartCallRequest{PersonId: alice, Network: "whatsapp"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	e.Eventually("answer", func() bool { return state(call.Id) == v1.CallState_CALL_STATE_CONNECTED })
	Must(e.EndCall(ctx, &v1.EndCallRequest{CallId: call.Id}))(t)
	if state(call.Id) != v1.CallState_CALL_STATE_ENDED {
		t.Error("the call did not end")
	}
	o := chat(t, e, carol).CallOptions
	if len(o) != 1 || o[0].InApp || !strings.HasPrefix(o[0].HandoffUrl, "https://slack.com/") {
		t.Errorf("Slack options = %v", o)
	}
	in := Must(e.Fake.ReceiveCall(ctx, &v1.ReceiveCallRequest{Network: "sms", FromAddress: "+33600000009", FromName: "Zoe"}))(t).CallId
	e.Eventually("incoming call", func() bool {
		return len(Must(e.ListActiveCalls(ctx, &v1.ListActiveCallsRequest{}))(t).Calls) == 1
	})
	Must(e.AnswerCall(ctx, &v1.AnswerCallRequest{CallId: in}))(t)
	e.Eventually("answered", func() bool { return state(in) == v1.CallState_CALL_STATE_CONNECTED })
}

func setLLM(t *testing.T, e *Env, url, key string) {
	t.Helper()
	m := &v1.Model{BaseUrl: url, Model: "test"}
	if old := Must(e.ListModels(t.Context(), &v1.ListModelsRequest{}))(t).Models; len(old) > 0 {
		m.Id = old[0].Id
	}
	Must(e.SaveModel(t.Context(), &v1.SaveModelRequest{Model: m, ApiKey: key}))(t)
}

func TestLLMSeesOnlyTheFilteredMessages(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	var auth, prompt atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&in)
		auth.Store(r.Header.Get("Authorization"))
		prompt.Store(in.Messages[1].Content)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"done"}}]}`))
	}))
	defer server.Close()
	_, err := e.AnalyzeChat(ctx, &v1.AnalyzeChatRequest{Target: &v1.AnalyzeChatRequest_PersonId{PersonId: sam}})
	wantCode(t, err, connect.CodeFailedPrecondition)
	setLLM(t, e, server.URL, "sk-secret")
	setLLM(t, e, server.URL, "") // Keeps the key.
	r := Must(e.AnalyzeChat(ctx, &v1.AnalyzeChatRequest{Target: &v1.AnalyzeChatRequest_PersonId{PersonId: sam}, Networks: []string{"whatsapp"}}))(t)
	if r.Answer != "done" || r.MessageCount != 1 || auth.Load() != "Bearer sk-secret" {
		t.Errorf("answer %v, authorization %v", r, auth.Load())
	}
	if p := prompt.Load().(string); !strings.Contains(p, "contract?") || strings.Contains(p, "beer?") {
		t.Errorf("prompt = %s", p)
	}
	var sealed []byte
	if err := e.Pool.QueryRow(ctx, "SELECT sealed_key FROM llm_model").Scan(&sealed); err != nil || strings.Contains(string(sealed), "sk-secret") {
		t.Errorf("the key is readable in the database (%v)", err)
	}
	// A new endpoint must not receive the old key.
	setLLM(t, e, "http://127.0.0.1:1", "")
	if s := Must(e.ListModels(ctx, &v1.ListModelsRequest{}))(t).Models[0]; s.HasApiKey {
		t.Error("the key moved to a new endpoint")
	}
}

func workflow(person string, auto bool, instructions string) *v1.Workflow {
	return &v1.Workflow{
		Name: "Check in", Target: &v1.Workflow_PersonId{PersonId: person}, Network: "sms", Instructions: instructions,
		MinInterval: durationpb.New(6 * time.Hour), MaxInterval: durationpb.New(8 * time.Hour),
		WindowStartMinute: 8 * 60, WindowEndMinute: 20 * 60, TimeZone: "Europe/Paris", AutoSend: auto, Enabled: true,
	}
}

func TestWorkflows(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	_, err := e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: workflow(sam, true, "say hi")})
	wantCode(t, err, connect.CodeFailedPrecondition)
	setLLM(t, e, e.URL+"/fake/llm/v1", "")

	w := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: workflow(sam, false, "say hi")}))(t).Workflow
	paris, _ := time.LoadLocation("Europe/Paris")
	if next := w.NextRunAt.AsTime(); next.Before(time.Now().Add(6*time.Hour-time.Minute)) || next.In(paris).Hour() < 8 || next.In(paris).Hour() >= 20 {
		t.Errorf("next run at %s", next.In(paris))
	}
	// Approval mode: nothing leaves before the approval, and it leaves once.
	run := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t).Run
	if run.Status != v1.RunStatus_RUN_STATUS_WAITING || !strings.Contains(run.Body, "I read 1 messages") || len(e.Sent()) != 0 {
		t.Fatalf("run = %v, sent %v", run, e.Sent())
	}
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run.Id, Body: "hi Sam"}))(t)
	_, err = e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run.Id})
	wantCode(t, err, connect.CodeNotFound)
	e.Eventually("approved", func() bool { return slices.Equal(e.Sent(), []string{"sms:hi Sam"}) })
	if m := chat(t, e, sam).Messages; !m[len(m)-1].Automated || m[len(m)-1].WorkflowName == "" {
		t.Error("the message is not marked as automated")
	}

	w.Instructions = "stay silent"
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	if run := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t).Run; run.Status != v1.RunStatus_RUN_STATUS_SKIPPED {
		t.Errorf("run = %v", run)
	}

	// The planned time comes, all day long so that the hour does not matter.
	w.Instructions, w.AutoSend, w.WindowStartMinute, w.WindowEndMinute = "say hi", true, 0, 24*60
	w = Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: w}))(t).Workflow
	past := time.Now().Add(-time.Minute).Truncate(time.Second)
	for _, sql := range []string{
		`UPDATE workflow SET next_run_at = $1`,
		`UPDATE river_job SET scheduled_at = $1, args = jsonb_set(args, '{at}', to_jsonb($1::timestamptz)) WHERE kind = 'run_workflow'`,
	} {
		if _, err := e.Pool.Exec(ctx, sql, past); err != nil {
			t.Fatal(err)
		}
	}
	// Three jobs exist because of the three saves. Only one message leaves.
	e.Eventually("planned run", func() bool { return len(e.Sent()) == 2 })
	time.Sleep(300 * time.Millisecond)
	list := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows[0]
	if len(e.Sent()) != 2 || !list.NextRunAt.AsTime().After(time.Now().Add(5*time.Hour)) {
		t.Errorf("sent %v, next %v", e.Sent(), list.NextRunAt.AsTime())
	}
	Must(e.DeleteWorkflow(ctx, &v1.DeleteWorkflowRequest{WorkflowId: w.Id}))(t)
}

func TestWorkflowFollowsMergesAndUndo(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	keep := e.Receive("sms", "+33600000001", "Sam", "keep")
	other := e.Receive("sms", "+33600000007", "Other", "other")
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	w := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: workflow(other, true, "say hi")}))(t).Workflow
	id := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: keep, MergePersonId: other}))(t).MergeId
	list := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows
	if list[0].GetPersonId() != keep {
		t.Errorf("the workflow does not follow the merge: %v", list[0])
	}
	Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: list[0]}))(t)
	Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: id}))(t)
	Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: w.Id}))(t)
	e.Eventually("run", func() bool { return len(e.Sent()) == 1 })
	if to := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages[0].To[0]; to != "+33600000007" {
		t.Errorf("the message went to %s", to)
	}
}

func TestHiddenChats(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, alice, bob := relayTeam(t, e)
	hide := func(ctx context.Context) error {
		_, err := e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: bob}, Flags: &v1.ChatFlags{Hidden: true}})
		return err
	}
	wantCode(t, hide(ctx), connect.CodeFailedPrecondition)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	if err := hide(ctx); err != nil {
		t.Fatal(err)
	}
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_TeamId{TeamId: team.Id}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	count := func(ctx context.Context) int {
		return len(Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats)
	}
	if n := count(ctx); n != 2 {
		t.Errorf("%d chats, want Alice and Carol", n)
	}
	locked := func(ctx context.Context) {
		t.Helper()
		_, err := e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: bob})
		wantCode(t, err, connect.CodePermissionDenied)
		_, err = e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team.Id})
		wantCode(t, err, connect.CodePermissionDenied)
		_, err = e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: alice, MergePersonId: bob})
		wantCode(t, err, connect.CodePermissionDenied)
		_, err = e.SetPassphrase(ctx, &v1.SetPassphraseRequest{Current: "wrong", New: "new passphrase"})
		wantCode(t, err, connect.CodePermissionDenied)
	}
	locked(ctx)
	token := Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token
	withToken, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", token)
	if n := count(withToken); n != 4 {
		t.Errorf("%d chats after the unlock", n)
	}
	Must(e.MergePersons(withToken, &v1.MergePersonsRequest{KeepPersonId: alice, MergePersonId: bob}))(t)
	if n := count(ctx); n != 1 {
		t.Errorf("a merge showed a hidden chat: %d chats", n)
	}
	Must(e.Lock(ctx, &v1.LockRequest{}))(t)
	if n := count(withToken); n != 1 {
		t.Errorf("%d chats after the lock", n)
	}
	if at := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).PassphraseSetAt; time.Since(at.AsTime()) > time.Minute {
		t.Errorf("the passphrase is from %v", at)
	}
	const wrong = "This passphrase is not right. "
	for _, want := range []string{
		"You can try 4 more times.", "You can try 3 more times.", "You can try 2 more times.", "You can try 1 more time.",
		"Wait 1 minute, then try again.",
	} {
		_, err := e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "guess"})
		wantCode(t, err, connect.CodePermissionDenied)
		if !strings.HasSuffix(err.Error(), ": "+wrong+want) {
			t.Errorf("%v, want %s", err, want)
		}
	}
	_, err := e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"})
	wantCode(t, err, connect.CodeResourceExhausted)
}

func TestSettingsAndFlags(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "a")
	e.Receive("sms", "+33600000003", "Bob", "b")
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: alice}, Flags: &v1.ChatFlags{Pinned: true}}))(t)
	if c := Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats[0]; c.Title != "Alice" || !c.Flags.Pinned {
		t.Errorf("first chat = %v", c)
	}
	Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: &v1.Settings{Theme: v1.Theme_THEME_DARK, AutoLockMinutes: 1}}))(t)
	if s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t); s.Settings.Theme != v1.Theme_THEME_DARK || s.HasPassphrase || s.Unlocked {
		t.Errorf("settings = %v", s)
	}
	_, err := e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: &v1.Settings{AutoLockMinutes: 61}})
	wantCode(t, err, connect.CodeInvalidArgument)
}

func TestPowerSettings(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	get := func() *v1.Settings { return Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings }
	want := get()
	if !want.EnterIsSend || want.AutoLockMinutes != 5 {
		t.Errorf("defaults = %v", want)
	}
	want.EnterIsSend = false
	want.Density = v1.Density_DENSITY_COMPACT
	want.HidePreviews = true
	want.ChatSwipeLeft = v1.ChatAction_CHAT_ACTION_HIDE
	want.MessageDoubleTap = v1.MessageAction_MESSAGE_ACTION_TOPIC
	want.ComposerSwipe = true
	want.Shortcuts = map[string]string{"palette": "mod+p", "call": ""}
	Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: want}))(t)
	if got := get(); !proto.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for name, change := range map[string]func(*v1.Settings){
		"unknown gesture": func(s *v1.Settings) { s.ChatSwipeRight = 99 },
		"long keys":       func(s *v1.Settings) { s.Shortcuts["palette"] = strings.Repeat("x", 33) },
	} {
		s := proto.CloneOf(want)
		change(s)
		if _, err := e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if got := get(); !proto.Equal(got, want) {
		t.Errorf("a refused change is saved: %v", got)
	}
}

func TestSubscribe(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	defer func() { _ = stream.Close() }()
	if !stream.Receive() || stream.Msg().Kind != v1.ChangeKind_CHANGE_KIND_READY {
		t.Fatalf("first event = %v, %v", stream.Msg(), stream.Err())
	}
	bob := e.Receive("sms", "+33600000003", "Bob", "hi")
	ok := stream.Receive()
	for ok && stream.Msg().Kind == v1.ChangeKind_CHANGE_KIND_ACCOUNT { // The networks start at the same time.
		ok = stream.Receive()
	}
	if !ok || stream.Msg().PersonId != bob {
		t.Errorf("event = %v, %v", stream.Msg(), stream.Err())
	}
}

func TestOtherOriginsAreRefused(t *testing.T) {
	t.Parallel()
	e := Start(t)
	for name, change := range map[string]func(*http.Request){
		"dns rebinding": func(r *http.Request) { r.Host = "evil.example:7800" },
		"other origin":  func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
	} {
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.URL+"/tutti.v1.TuttiService/ListChats", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		change(r)
		res, err := e.HTTP.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %s", name, res.Status)
		}
	}
}
