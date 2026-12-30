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
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// groupOf makes a Slack group that Tutti did not create, and returns its team.
func groupOf(t *testing.T, e *Env, title string, members ...string) string {
	t.Helper()
	var all []*v1.FakeContact
	for _, m := range members {
		all = append(all, &v1.FakeContact{Address: m, Name: m})
	}
	id := Must(e.Fake.CreateGroup(t.Context(), &v1.CreateGroupRequest{Network: "slack", Title: title, Members: all}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: members[0], GroupId: id, Body: "in " + title})
	return chatOf(t, e, title).GetTeamId()
}

func change(t *testing.T, e *Env, r *v1.ChangeTeamRequest) *v1.ChangeTeamResponse {
	t.Helper()
	return Must(e.ChangeTeam(t.Context(), r))(t)
}

func add(person, network string) *v1.ChangeTeamRequest_Add {
	return &v1.ChangeTeamRequest_Add{Add: &v1.TeamMemberInput{PersonId: person, Network: network}}
}

// team is a team in one line: its name, its members, and what it permits.
func teamText(x *v1.Team) string {
	var names []string
	for _, m := range x.Members {
		names = append(names, m.NetworkName)
	}
	slices.Sort(names)
	return fmt.Sprintf("%s: %s %t%t%t%t %t", x.Name, strings.Join(names, " "), x.CanRename, x.CanAdd, x.CanRemove, x.CanLeave, x.Left)
}

func memberID(t *testing.T, x *v1.Team, name string) string {
	t.Helper()
	i := slices.IndexFunc(x.Members, func(m *v1.TeamMember) bool { return m.Name == name })
	if i < 0 {
		t.Fatalf("no %s in %v", name, x)
	}
	return x.Members[i].IdentityId
}

func TestChangeOfAGroup(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "a")
	bob := e.Receive("whatsapp", "+33600000003", "Bob", "b")
	carol := e.Receive("whatsapp", "+33600000004", "Carol", "c")
	team := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Trip", Members: []*v1.TeamMemberInput{{PersonId: alice}, {PersonId: bob}}}))(t).Team
	if got := teamText(team); got != "Trip: Alice Bob truetruetruetrue false" {
		t.Errorf("team = %s", got)
	}
	if got := teamText(change(t, e, &v1.ChangeTeamRequest{TeamId: team.Id, Change: &v1.ChangeTeamRequest_Name{Name: " Climbing "}}).Team); !strings.HasPrefix(got, "Climbing: Alice Bob ") {
		t.Errorf("new name = %s", got)
	}
	added := change(t, e, &v1.ChangeTeamRequest{TeamId: team.Id, Change: add(carol, "")})
	if got := teamText(added.Team); !strings.HasPrefix(got, "Climbing: Alice Bob Carol ") || len(added.Notices) != 0 {
		t.Errorf("new member = %s, %v", got, added.Notices)
	}
	left := change(t, e, &v1.ChangeTeamRequest{TeamId: team.Id, Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: memberID(t, added.Team, "Alice")}}).Team
	if got := teamText(left); !strings.HasPrefix(got, "Climbing: Bob Carol ") {
		t.Errorf("without Alice = %s", got)
	}
	// The network has the same group.
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "hi"}))(t)
	e.Eventually("the message", func() bool { return len(e.Sent()) == 1 })
	sent := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages[0]
	slices.Sort(sent.To)
	if got := strings.Join(sent.To, " "); got != "+33600000003 +33600000004" {
		t.Errorf("the message went to %s", got)
	}

	// A refused change leaves all as it was.
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "not an administrator"}))(t)
	_, err := e.ChangeTeam(ctx, &v1.ChangeTeamRequest{TeamId: team.Id, Change: &v1.ChangeTeamRequest_Name{Name: "New"}})
	wantCode(t, err, connect.CodeUnavailable)
	if !strings.Contains(err.Error(), "WhatsApp: not an administrator") || chatOf(t, e, "Climbing") == nil {
		t.Errorf("error = %v", err)
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp"}))(t)

	// Nothing can leave after the user left.
	later := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "later", SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	leave := &v1.ChangeTeamRequest{TeamId: team.Id, Change: &v1.ChangeTeamRequest_Leave{Leave: true}}
	_, err = e.ChangeTeam(ctx, leave)
	wantCode(t, err, connect.CodeFailedPrecondition)
	Must(e.CancelScheduled(ctx, &v1.CancelScheduledRequest{MessageId: later}))(t)
	if got := teamText(change(t, e, leave).Team); got != "Climbing: Bob Carol falsefalsefalsefalse true" {
		t.Errorf("after the end = %s", got)
	}
	_, err = e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "x"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.ChangeTeam(ctx, leave)
	wantCode(t, err, connect.CodeFailedPrecondition)
	if c := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team.Id}))(t); bodies(c.Messages) != "hi" || c.DefaultTeamId != "" {
		t.Errorf("the old chat = %v", c)
	}
}

func TestLastMemberAndEmailsStay(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	ctx := t.Context()
	team := groupOf(t, e, "Office", "U0CAROL")
	x := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t).Teams[0]
	if x.CanRemove || !x.CanAdd {
		t.Errorf("team = %v", x)
	}
	_, err := e.ChangeTeam(ctx, &v1.ChangeTeamRequest{TeamId: team, Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: x.Members[0].IdentityId}})
	wantCode(t, err, connect.CodeFailedPrecondition)

	mail(t, e, &v1.ReceiveRequest{Subject: "Plans", Body: "x", Copy: []*v1.FakeContact{camille}}, ines)
	_, err = e.ChangeTeam(ctx, &v1.ChangeTeamRequest{TeamId: mailChats(t, e)[0].GetTeamId(), Change: &v1.ChangeTeamRequest_Name{Name: "x"}})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestChangeOfARelay(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, _, bob := relayTeam(t, e)
	eva := e.Receive("telegram", "@eva", "Eva", "hi")
	Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("My sister", ""), PersonId: eva}))(t)
	dan := e.Receive("whatsapp", "+33600000005", "Dan", "hi")
	rename := change(t, e, &v1.ChangeTeamRequest{TeamId: team.Id, Change: &v1.ChangeTeamRequest_Name{Name: "Alps"}})
	if len(rename.Notices) != 0 || rename.Team.Name != "Alps" || rename.Team.Tag != "trip" {
		t.Errorf("rename = %v", rename)
	}

	// The user sees each message first, and nothing leaves before.
	r := &v1.ChangeTeamRequest{TeamId: team.Id, Change: add(eva, "telegram")}
	first := change(t, e, r)
	if len(first.Notices) != 4 || len(first.Team.Members) != 3 || len(e.Sent()) != 3 {
		t.Fatalf("before the answer = %v, sent %v", first, e.Sent())
	}
	r.AcceptRelay = true
	if got := change(t, e, r).Team; len(got.Members) != 4 {
		t.Errorf("team = %v", got)
	}
	e.Eventually("the notices", func() bool { return len(e.Sent()) == 7 })
	var want []string
	for _, n := range first.Notices {
		want = append(want, n.Network+":"+n.Body)
	}
	got := e.Sent()[3:]
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("sent %v\nwant %v", got, want)
	}
	all := strings.Join(got, "\n")
	for _, text := range []string{"sms:[#trip] ", "added Eva (Telegram) to the team \"Alps\"", "added you to the team \"Alps\""} {
		if !strings.Contains(all, text) {
			t.Errorf("%q is not in %s", text, all)
		}
	}
	if strings.Contains(all, "sister") {
		t.Errorf("the name of a contact left: %s", all)
	}

	// A person on WhatsApp joins the group that is there.
	joined := change(t, e, &v1.ChangeTeamRequest{TeamId: team.Id, Change: add(dan, ""), AcceptRelay: true})
	if len(joined.Notices) != 4 {
		t.Errorf("notices = %v", joined.Notices)
	}
	e.Eventually("the notices", func() bool { return len(e.Sent()) == 11 })

	// After the end of Bob, nothing goes to him, and his tag is a private text.
	x := change(t, e, &v1.ChangeTeamRequest{TeamId: team.Id, Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: memberID(t, joined.Team, "Bob")}})
	x = change(t, e, &v1.ChangeTeamRequest{TeamId: team.Id, Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: memberID(t, x.Team, "Dan")}})
	if len(x.Notices) != 0 || len(x.Team.Members) != 3 {
		t.Errorf("without Bob = %v", x)
	}
	e.Receive("sms", "+33600000003", "Bob", "#trip hello?")
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "go"}))(t)
	e.Eventually("the message", func() bool { return len(e.Sent()) == 14 })
	got = e.Sent()[11:]
	slices.Sort(got)
	if !slices.Equal(got, []string{"slack:go", "telegram:go", "whatsapp:go"}) {
		t.Errorf("sent %v", got)
	}
	if b := bodies(chat(t, e, bob).Messages); !strings.HasSuffix(b, "#trip hello?") {
		t.Errorf("chat with Bob = %s", b)
	}

	stop := &v1.ChangeTeamRequest{TeamId: team.Id, Change: &v1.ChangeTeamRequest_Leave{Leave: true}}
	if n := change(t, e, stop).Notices; len(n) != 3 || !strings.Contains(n[0].Body, "stopped the team") || len(e.Sent()) != 14 {
		t.Errorf("before the end = %v", n)
	}
	stop.AcceptRelay = true
	if got := change(t, e, stop).Team; !got.Left {
		t.Errorf("after the end = %v", got)
	}
	e.Eventually("the last notices", func() bool { return len(e.Sent()) == 17 })
}

func TestRefusedChangesOfARelay(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, _, _ := relayTeam(t, e)
	eva := e.Receive("telegram", "@eva", "Eva", "hi")
	dan := e.Receive("whatsapp", "+33600000005", "Dan", "hi")
	for network, person := range map[string]string{"telegram": eva, "whatsapp": dan} {
		Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: network, SendError: "no"}))(t)
		if network == "whatsapp" {
			_, err := e.ChangeTeam(ctx, &v1.ChangeTeamRequest{TeamId: team.Id, Change: add(person, ""), AcceptRelay: true})
			wantCode(t, err, connect.CodeUnavailable)
		}
		_, err := e.ChangeTeam(ctx, &v1.ChangeTeamRequest{TeamId: team.Id, Change: add(person, "slack"), AcceptRelay: true})
		wantCode(t, err, connect.CodeFailedPrecondition)
	}
	later := timestamppb.New(time.Now().Add(time.Hour))
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "later", SendAt: later}))(t)
	for _, r := range []*v1.ChangeTeamRequest{
		{Change: &v1.ChangeTeamRequest_Leave{Leave: true}, AcceptRelay: true},
		{Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: memberID(t, team, "Bob")}},
	} {
		r.TeamId = team.Id
		_, err := e.ChangeTeam(ctx, r)
		wantCode(t, err, connect.CodeFailedPrecondition)
	}
	if n := len(e.Sent()); n != 3 {
		t.Errorf("a refused change sent %v", e.Sent()[3:])
	}
}

func TestARelayGivesNoNumber(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "a")
	unknown := e.Receive("sms", "+33600000009", "", "b")
	Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Trip", Members: []*v1.TeamMemberInput{{PersonId: alice}, {PersonId: unknown}}, AcceptRelay: true}))(t)
	e.Eventually("the notices", func() bool { return len(e.Sent()) == 2 })
	e.Receive("sms", "+33600000009", "", "#trip hello")
	e.Eventually("the message", func() bool { return len(e.Sent()) == 3 })
	if all := strings.Join(e.Sent(), "\n"); strings.Contains(all, "+336") || !strings.Contains(all, "whatsapp:a person: hello") {
		t.Errorf("sent %s", all)
	}
}

// A group with the same people is hidden with the first one, without a flag.
func TestAHiddenTeamStaysHiddenAfterAChange(t *testing.T) {
	t.Parallel()
	for _, first := range []bool{true, false} { // The change is in the team with the flag, or in the other one.
		e := Start(t)
		ctx := t.Context()
		one := groupOf(t, e, "Office", "U0CAROL", "U0ERIN")
		open := unlocked(t, e)
		Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_TeamId{TeamId: one}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
		members := []*v1.TeamMemberInput{{PersonId: personOf(t, e, "U0CAROL")}, {PersonId: personOf(t, e, "U0ERIN")}}
		two := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Second", Members: members}))(t).Team
		id := two.Id
		if first {
			id = one
		}
		Must(e.ChangeTeam(open, &v1.ChangeTeamRequest{TeamId: id, Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: two.Members[0].IdentityId}}))(t)
		for _, team := range []string{one, two.Id} {
			_, err := e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team})
			wantCode(t, err, connect.CodePermissionDenied)
			if flagsOf(ctx, t, e, team) != "hidden" {
				t.Errorf("a hidden team shows in the list")
			}
		}
	}
}

// A network gives its old messages again at each start.
func TestAnOldMessageMakesNoNewTeam(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team := groupOf(t, e, "Office", "U0CAROL", "U0ERIN")
	var group, old string
	if err := e.Pool.QueryRow(ctx, "SELECT c.external_id, m.external_id FROM message m JOIN conversation c ON c.id = m.conversation_id WHERE m.team_id = $1", team).Scan(&group, &old); err != nil {
		t.Fatal(err)
	}
	change(t, e, &v1.ChangeTeamRequest{TeamId: team, Change: &v1.ChangeTeamRequest_Leave{Leave: true}})
	from := connector.Contact{Address: "U0CAROL", Name: "U0CAROL"}
	event := connector.MessageReceived{
		Conversation: connector.Conversation{ID: group, Title: "Office", Members: []connector.Contact{from}},
		Sender:       &from, ExternalID: old, Body: "in Office", At: time.Now(),
	}
	if err := e.Hub.Ingest(ctx, "slack", event); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, "SELECT count(*) FROM team"); n != 1 {
		t.Errorf("%d teams after the old message", n)
	}
	event.ExternalID, event.At = "older", time.Now().Add(-24*time.Hour)
	if err := e.Hub.Ingest(ctx, "slack", event); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, "SELECT count(*) FROM team"); n != 1 {
		t.Errorf("%d teams after an older message that Tutti did not have", n)
	}
	var account string
	if err := e.Pool.QueryRow(ctx, "SELECT account_id FROM conversation WHERE external_id = $1", group).Scan(&account); err != nil {
		t.Fatal(err)
	}
	places, err := db.New(e.Pool).ListOlderPlaces(ctx, db.ListOlderPlacesParams{OwnerID: "me", Accounts: []string{account}, Networks: []string{}, TeamIds: []string{}})
	if err != nil || len(places) > 0 {
		t.Errorf("the import asks for %+v, %v", places, err)
	}
	event.ExternalID, event.At = "new", time.Now()
	if err := e.Hub.Ingest(ctx, "slack", event); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, "SELECT count(*) FROM team"); n != 2 {
		t.Errorf("%d teams after a new message", n)
	}
}

// A network can also change the people of a group. The group then leaves or
// joins a chat, and this shows no hidden message and deletes no old one.
func TestAChangeFromTheNetworkKeepsTheChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := unlocked(t, e)
	carol, erin, bob := connector.Contact{Address: "U0CAROL", Name: "Carol"}, connector.Contact{Address: "U0ERIN", Name: "Erin"}, connector.Contact{Address: "U0BOB", Name: "Bob"}
	n := 0
	write := func(group string, members ...connector.Contact) string {
		t.Helper()
		n++
		text := fmt.Sprintf("message %d", n)
		in := connector.Conversation{ID: "group:" + group, Title: group, Members: members}
		if err := e.Hub.Ingest(ctx, "slack", connector.MessageReceived{Conversation: in, Sender: &carol, ExternalID: text, Body: text, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		var team string
		if err := e.Pool.QueryRow(ctx, "SELECT team_id FROM message WHERE body = $1", text).Scan(&team); err != nil {
			t.Fatal(err)
		}
		return team
	}
	keep := func(team string, days int32) {
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: team}, Options: &v1.ChatOptions{KeepDays: &days}}))(t)
	}
	days := func(when, team string, want int32) {
		t.Helper()
		if got := Must(e.Hub.ChatOptions(ctx, team))(t).KeepDays; got == nil || *got != want {
			t.Errorf("%s: the days = %v, want %d", when, got, want)
		}
	}

	pair, all := write("Pair", carol, erin), write("All", carol, erin, bob)
	keep(pair, 90)
	keep(all, 0)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_TeamId{TeamId: pair}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	write("All", carol, erin)
	days("the chat that got a group", pair, 0)
	days("the group that joined", all, 0)

	write("All", carol, bob)
	days("the group that left", all, 0)
	if flagsOf(t.Context(), t, e, all) != "hidden" {
		t.Error("a group that leaves a hidden chat shows in the list")
	}

	keep(pair, 90)
	write("New", carol, erin)
	days("a new group with the same people", pair, 90)
}
