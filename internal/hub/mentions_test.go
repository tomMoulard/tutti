package hub_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// named returns the mentions of a message as text.
func named(m *v1.Message) string {
	var out []string
	for _, x := range m.Mentions {
		text := core.TextAt(m.Body, core.Part{Start: int(x.Start), Length: int(x.Length)})
		switch {
		case x.Me:
			text += " me"
		case x.Everyone:
			text += " all"
		case x.IdentityId != "":
			text += " known"
		}
		out = append(out, text)
	}
	return strings.Join(out, "|")
}

func teamMessages(t *testing.T, e *Env, team string) []*v1.Message {
	t.Helper()
	return Must(e.GetTeamChat(t.Context(), &v1.GetTeamChatRequest{TeamId: team}))(t).Messages
}

// sentTo returns the last message that left on a network.
func sentTo(t *testing.T, e *Env, network string) (last *v1.SentMessage) {
	t.Helper()
	for _, m := range Must(e.Fake.ListSent(t.Context(), &v1.ListSentRequest{}))(t).Messages {
		if m.Network == network {
			last = m
		}
	}
	return last
}

// mixedTeam is a relay with a group on Slack, a group on WhatsApp, and a person
// with SMS.
func mixedTeam(t *testing.T, e *Env) (*v1.Team, map[string]string) {
	t.Helper()
	members := []*v1.TeamMemberInput{
		{PersonId: e.Receive("whatsapp", "+33600000002", "Alice", "a")},
		{PersonId: e.Receive("slack", "U0CAROL", "Carol", "c")},
		{PersonId: e.Receive("slack", "U0ERIN", "Erin", "e")},
		{PersonId: e.Receive("sms", "+33600000003", "Bob", "b")},
	}
	team := Must(e.CreateTeam(t.Context(), &v1.CreateTeamRequest{Name: "Trip", Members: members, AcceptRelay: true}))(t).Team
	e.Eventually("notices", func() bool { return len(e.Sent()) == 3 })
	ids := map[string]string{}
	for _, m := range team.Members {
		ids[m.Name] = m.IdentityId
	}
	return team, ids
}

func TestEachNetworkGetsItsMentions(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, ids := mixedTeam(t, e)
	r := &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "🎉 @Carol @Alice @everyone ", Mentions: []*v1.Mention{
		{Start: 3, Length: 6, IdentityId: ids["Carol"]}, {Start: 10, Length: 6, IdentityId: ids["Alice"]}, {Start: 17, Length: 9, Everyone: true},
	}}
	id := Must(e.SendTeamMessage(ctx, r))(t).MessageId
	e.Eventually("send", func() bool { return len(e.Sent()) == 6 })
	if m := sentTo(t, e, "slack"); len(m.Mentions) != 2 || m.Mentions[0].Address != "U0CAROL" || m.Mentions[0].Start != 3 || !m.Mentions[1].Everyone || m.Mentions[1].Start != 17 {
		t.Errorf("Slack = %v", m)
	}
	group := sentTo(t, e, "whatsapp")
	if len(group.Mentions) != 2 || group.Mentions[0].Address != "+33600000002" || group.Mentions[0].Start != 10 || !group.Mentions[1].Everyone {
		t.Errorf("WhatsApp = %v", group)
	}
	if m := sentTo(t, e, "sms"); len(m.Mentions) != 0 || !strings.Contains(m.Body, "@Carol @Alice @everyone") {
		t.Errorf("SMS = %v", m)
	}
	all := teamMessages(t, e, team.Id)
	if i := slices.IndexFunc(all, func(m *v1.Message) bool { return m.Id == id }); named(all[i]) != "@Carol known|@Alice known|@everyone all" {
		t.Errorf("mentions = %v", all[i].Mentions)
	}

	// A member names another member. The text gets the name of the sender.
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", GroupId: group.ConversationId, Body: "@331 @all look", Mentions: []*v1.FakeMention{
		{Address: "+33600000002", Start: 0, Length: 4}, {Everyone: true, Start: 5, Length: 4},
	}})
	e.Eventually("the copy", func() bool { return strings.HasSuffix(sentTo(t, e, "slack").Body, "look") })
	if m := sentTo(t, e, "slack"); m.Body != "Alice: @Alice @all look" || len(m.Mentions) != 0 {
		t.Errorf("the copy = %v", m)
	}

	// In a direct conversation, the text has the tag of the team first.
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000003", Body: "#trip @me look", Mentions: []*v1.FakeMention{{Owner: true, Start: 6, Length: 3}}})
	e.Eventually("the message of Bob", func() bool {
		return slices.ContainsFunc(teamMessages(t, e, team.Id), func(m *v1.Message) bool { return m.Body == "@Tom look" && named(m) == "@Tom me" })
	})

	erin := e.Receive("telegram", "@erin", "Erin T", "x")
	for name, m := range map[string]*v1.Mention{
		"a person of another chat": {Start: 0, Length: 3, IdentityId: erin},
		"a place without a name":   {Start: 1, Length: 2, IdentityId: ids["Carol"]},
	} {
		if _, err := e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "@Ca", Mentions: []*v1.Mention{m}}); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s = %v", name, err)
		}
	}
	r.Mentions = slices.Repeat(r.Mentions, 40)
	_, err := e.SendTeamMessage(ctx, r)
	wantCode(t, err, connect.CodeInvalidArgument)
	other := textTeam(t, e)
	_, err = e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: other, Body: "@everyone", Mentions: []*v1.Mention{{Length: 9, Everyone: true}}})
	wantCode(t, err, connect.CodeInvalidArgument)
}

// textTeam is a relay without a mention for everyone.
func textTeam(t *testing.T, e *Env) string {
	t.Helper()
	telegram, sms := e.Receive("telegram", "@dan", "Dan", "d"), e.Receive("sms", "+33600000003", "Bob", "b")
	return Must(e.CreateTeam(t.Context(), &v1.CreateTeamRequest{
		Name: "Two", Members: []*v1.TeamMemberInput{{PersonId: telegram}, {PersonId: sms}}, AcceptRelay: true,
	}))(t).Team.Id
}

func TestMentionsFollowTheText(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, ids := mixedTeam(t, e)
	id := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{
		TeamId: team.Id, Body: "@Carol and @Erin", SendAt: timestamppb.New(time.Now().Add(time.Hour)),
		Mentions: []*v1.Mention{{Length: 6, IdentityId: ids["Carol"]}, {Start: 11, Length: 5, IdentityId: ids["Erin"]}},
	}))(t).MessageId
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: id, Body: "Now only @Erin", SendNow: true}))(t)
	e.Eventually("send", func() bool { return sentTo(t, e, "slack").Body == "Now only @Erin" })
	if m := sentTo(t, e, "slack").Mentions; len(m) != 1 || m[0].Address != "U0ERIN" || m[0].Start != 9 {
		t.Errorf("mentions = %v", m)
	}
}

func TestReceivedMentions(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	next := notifications(t, e)
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "Climbing", Members: []*v1.FakeContact{
		{Address: "+33600000002", Name: "Alice"}, {Address: "+33600000009", Name: "+33600000009"},
	}}))(t).GroupId
	say := func(body string, mentions ...*v1.FakeMention) *v1.ReceiveResponse {
		_, at := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", GroupId: group, Body: body, Mentions: mentions})
		return at
	}
	last := func() *v1.Message {
		all := teamMessages(t, e, chatOf(t, e, "Climbing").GetTeamId())
		return all[len(all)-1]
	}
	at := say("🎉 @2, @9, @5 and @7", &v1.FakeMention{Owner: true, Start: 18, Length: 2}, &v1.FakeMention{Address: "+33600000002", Start: 3, Length: 2},
		&v1.FakeMention{Address: "+33600000009", Start: 7, Length: 2}, &v1.FakeMention{Address: "+33600000005", Start: 11, Length: 2}, &v1.FakeMention{Owner: true, Start: 90, Length: 2})
	if m := last(); m.Body != "🎉 @Alice, @9, @5 and @Tom" || named(m) != "@Alice known|@9 known|@5|@Tom me" {
		t.Errorf("message = %q %s", m.Body, named(m))
	}
	next()

	// A muted chat is silent, but a message for the user is not.
	team := chatOf(t, e, "Climbing").GetTeamId()
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_TeamId{TeamId: team}, Flags: &v1.ChatFlags{Muted: true}}))(t)
	changeNews(t, e, &v1.NotificationSettings{Ways: map[string]*v1.NotifyWay{"team": {Banner: true}}})
	say("nothing for you")
	if n := next(); len(n) != 0 {
		t.Errorf("a muted chat sent %v", n)
	}
	say("@1 look", &v1.FakeMention{Owner: true, Length: 2})
	say("@all look", &v1.FakeMention{Everyone: true, Length: 4})
	if n := next(2); len(n) != 2 || n[0].Notification.Body != "Alice: @Tom look" || !n[0].Notification.Banner || !n[0].Notification.Phone || n[1].TeamId != team {
		t.Errorf("notifications = %v", n)
	}
	if a := activity(t, e, v1.ActivityKind_ACTIVITY_KIND_MENTION); len(a.Items) != 3 {
		t.Errorf("activity = %v", a)
	}
	changeNews(t, e, &v1.NotificationSettings{Ways: map[string]*v1.NotifyWay{"mention": {Phone: new(bool), Watch: new(bool)}}})
	say("@1 again", &v1.FakeMention{Owner: true, Length: 2})
	if n := next(); len(n) != 0 {
		t.Errorf("the option is off, but there is %v", n)
	}

	Must(e.Fake.EditReceived(ctx, &v1.EditReceivedRequest{
		Network: "whatsapp", ConversationId: at.ConversationId, ExternalId: at.ExternalId, Body: "only @2", Mentions: []*v1.FakeMention{{Address: "+33600000002", Start: 5, Length: 2}},
	}))(t)
	e.Eventually("edit", func() bool {
		m := teamMessages(t, e, team)[0]
		return m.Body == "only @Alice" && named(m) == "@Alice known"
	})
	Must(e.Fake.DeleteReceived(ctx, &v1.DeleteReceivedRequest{Network: "whatsapp", ConversationId: at.ConversationId, ExternalId: at.ExternalId}))(t)
	e.Eventually("delete", func() bool { m := teamMessages(t, e, team)[0]; return m.Deleted && len(m.Mentions) == 0 })
}

// The text of a message can leave, so it never has the private name of a contact.
func TestMentionHasNoNameOfTheContacts(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, _ := mixedTeam(t, e)
	Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: &v1.Contact{FirstName: "Secret", Phones: []string{"+33600000002"}}}))(t)
	members := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team.Id}))(t).Teams[0].Members
	if !slices.ContainsFunc(members, func(m *v1.TeamMember) bool { return m.Name == "Secret" && m.NetworkName == "Alice" }) {
		t.Errorf("members = %v", members)
	}
	group := sentTo(t, e, "whatsapp").ConversationId
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", GroupId: group, Body: "@331 is me", Mentions: []*v1.FakeMention{
		{Address: "+33600000002", Start: 0, Length: 4},
	}})
	e.Eventually("the copy", func() bool { return strings.HasSuffix(sentTo(t, e, "slack").Body, "is me") })
	if m := sentTo(t, e, "slack"); m.Body != "Alice: @Alice is me" {
		t.Errorf("the copy = %q", m.Body)
	}
}

func TestWhoANameIs(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	movers := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "movers", Members: []*v1.FakeContact{
		{Address: "U0CAROL", Name: "Carol"}, {Address: "U0SAM", Name: "Sam"},
	}}))(t).GroupId
	studio := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "#studio", Members: []*v1.FakeContact{
		{Address: "U0CAROL", Name: "Carol"}, {Address: "U0ERIN", Name: "Erin"},
	}}))(t).GroupId
	// who tells what the card of a name shows, for example "Carol, Erin of 3".
	who := func(message string, start int32) string {
		t.Helper()
		res := Must(e.GetMention(ctx, &v1.GetMentionRequest{MessageId: message, Start: start}))(t)
		var people []string
		for _, p := range res.People {
			if p.PersonId == "" || p.IdentityId == "" || p.Network != "slack" {
				t.Errorf("person = %v", p)
			}
			people = append(people, p.Name)
		}
		slices.Sort(people)
		return fmt.Sprintf("%s of %d", strings.Join(people, ", "), res.Count)
	}
	id, _ := receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", GroupId: studio, Body: "@erin @movers @channel @tom @nobody @secret", Mentions: []*v1.FakeMention{
		{Address: "U0ERIN", Start: 0, Length: 5},
		{GroupId: movers, Start: 6, Length: 7},
		{Everyone: true, Start: 14, Length: 8},
		{Owner: true, Start: 23, Length: 4},
		{Address: "U0NOBODY", Start: 28, Length: 7},
		{GroupId: "secret", Start: 36, Length: 7},
	}})
	for start, want := range map[int32]string{0: "Erin of 1", 6: "Carol, Sam of 2", 14: "Carol, Erin of 3", 23: " of 0", 28: " of 0", 36: " of 0"} {
		if got := who(id, start); got != want {
			t.Errorf("the name at %d = %q, want %q", start, got, want)
		}
	}
	// A look at the members makes no chat.
	for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
		if c.GetPersonId() != "" && c.LastAt != nil {
			t.Errorf("chat = %v", c)
		}
	}

	// The network tells the group when the user writes its name.
	team := chatOf(t, e, "#studio").GetTeamId()
	mine := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: "@movers today", Mentions: []*v1.Mention{{Length: 7, GroupId: movers}}}))(t).MessageId
	e.Eventually("the message", func() bool { return sentTo(t, e, "slack").GetBody() == "@movers today" })
	if m := sentTo(t, e, "slack").Mentions; len(m) != 1 || m[0].GroupId != movers {
		t.Errorf("mentions = %v", m)
	}
	if got := who(mine, 0); got != "Carol, Sam of 2" {
		t.Errorf("the group in an own message = %q", got)
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "slack", LinkError: "no connection"}))(t)
	_, err := e.GetMention(ctx, &v1.GetMentionRequest{MessageId: id, Start: 6})
	wantCode(t, err, connect.CodeUnavailable)
}

func TestNamedGroupNeedsItsNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	_, err := e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: textTeam(t, e), Body: "@movers", Mentions: []*v1.Mention{{Length: 7, GroupId: "S1"}}})
	wantCode(t, err, connect.CodeInvalidArgument)
}

// Two persons of a relay team can share one group, so a copy tells its people.
func TestACopyTellsItsPeople(t *testing.T) {
	t.Parallel()
	e := Start(t)
	team, _ := mixedTeam(t, e)
	id := Must(e.SendTeamMessage(t.Context(), &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "hello"}))(t).MessageId
	all := teamMessages(t, e, team.Id)
	people := map[string]int32{}
	for _, d := range all[slices.IndexFunc(all, func(m *v1.Message) bool { return m.Id == id })].Deliveries {
		people[d.Network] = d.People
	}
	if people["slack"] != 2 || people["whatsapp"] != 1 || people["sms"] != 1 {
		t.Errorf("people = %v", people)
	}
}
