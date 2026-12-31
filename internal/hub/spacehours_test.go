package hub_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// everyDay makes hours of each day of the week, from a time to a time, in UTC.
func everyDay(start, end time.Time) *v1.SpaceHours {
	minute := func(t time.Time) int32 { return int32(t.UTC().Hour()*60 + t.UTC().Minute()) }
	return &v1.SpaceHours{Weekdays: []int32{0, 1, 2, 3, 4, 5, 6}, StartMinute: minute(start), EndMinute: minute(end), Switches: true}
}

// openEarlier acts as if the user opened the space two hours ago, and starts
// the next look at the hours.
func openEarlier(t *testing.T, e *Env) {
	t.Helper()
	if _, err := e.Pool.Exec(t.Context(), "UPDATE settings SET space_since = $1 WHERE owner_id = 'me'", time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	Must(e.SetTimeZone(t.Context(), &v1.SetTimeZoneRequest{TimeZone: "UTC"}))(t)
}

func TestHoursOpenAndCloseASpace(t *testing.T) {
	t.Parallel()
	e, ctx, now := Start(t), t.Context(), time.Now()
	Must(e.SetTimeZone(ctx, &v1.SetTimeZoneRequest{TimeZone: "UTC"}))(t)
	work, private := newSpaces(t, e)
	openSpace(ctx, t, e, work.Id)
	work.Hours = everyDay(now.Add(-8*time.Hour), now.Add(-time.Hour))
	if saved := saveSpace(ctx, t, e, work).Hours; saved.StartMinute != work.Hours.StartMinute || len(saved.Weekdays) != 7 || !saved.Switches {
		t.Errorf("saved hours = %v", saved)
	}
	opens := func(id string) *v1.SpaceSwitch {
		t.Helper()
		e.Eventually("the hours open a space", func() bool { return spaces(ctx, t, e).OpenSpaceId == id })
		return spaces(ctx, t, e).Switched
	}

	openEarlier(t, e)
	end := now.Add(-time.Hour).Truncate(time.Minute)
	x := opens(private.Id)
	if x.GetFromSpaceId() != work.Id || !x.At.AsTime().Equal(end) || !x.QuietUntil.AsTime().Equal(end.Add(17*time.Hour)) {
		t.Errorf("switch = %v", x)
	}
	// "OK" opens the same space again.
	openSpace(ctx, t, e, private.Id)
	if s := spaces(ctx, t, e); s.Switched != nil || s.OpenSpaceId != private.Id {
		t.Errorf("after OK: %v", s)
	}

	// "Stay" holds until the user opens a space again.
	Must(e.OpenSpace(ctx, &v1.OpenSpaceRequest{SpaceId: work.Id, Stay: true}))(t)
	openEarlier(t, e)
	time.Sleep(200 * time.Millisecond)
	if s := spaces(ctx, t, e); s.OpenSpaceId != work.Id || s.Switched != nil {
		t.Errorf("after Stay: %v", s)
	}

	// New hours of a different space do not end it.
	saveSpace(ctx, t, e, &v1.Space{Name: "Club", Hours: everyDay(now.Add(2*time.Hour), now.Add(3*time.Hour))})
	openEarlier(t, e)
	time.Sleep(200 * time.Millisecond)
	if s := spaces(ctx, t, e); s.OpenSpaceId != work.Id {
		t.Errorf("the hours of Club closed Work: %v", s)
	}

	// The start of the hours opens the space.
	work.Hours = everyDay(now.Add(-time.Hour), now.Add(3*time.Hour))
	saveSpace(ctx, t, e, work)
	openSpace(ctx, t, e, private.Id)
	openEarlier(t, e)
	if x := opens(work.Id); x.GetFromSpaceId() != private.Id || x.QuietUntil != nil {
		t.Errorf("switch at the start = %v", x)
	}
	// New hours do not act for the time that is over, but "Everything" never closes.
	openSpace(ctx, t, e, "")
	openEarlier(t, e)
	time.Sleep(200 * time.Millisecond)
	if s := spaces(ctx, t, e); s.OpenSpaceId != "" {
		t.Errorf("the hours closed Everything: %v", s)
	}
}

func TestSpaceIsSilentOutsideItsHours(t *testing.T) {
	t.Parallel()
	e, ctx, now := Start(t), t.Context(), time.Now()
	next := notifications(t, e)
	Must(e.SetTimeZone(ctx, &v1.SetTimeZoneRequest{TimeZone: "UTC"}))(t)
	work, _ := newSpaces(t, e)
	work.Hours = everyDay(now.Add(-8*time.Hour), now.Add(-time.Hour))
	work.Hours.Switches = false
	saveSpace(ctx, t, e, work)
	openSpace(ctx, t, e, work.Id)
	receive(t, e, carol("in the evening"))
	if n := next(); len(n) != 0 {
		t.Errorf("outside its hours the space sent %v", n)
	}
	openSpace(ctx, t, e, "")
	receive(t, e, alice("from a friend"))
	if n := next(1); len(n) != 1 || n[0].Notification.Title != "Alice" {
		t.Errorf("Private sent %v", n)
	}
	work.Hours = everyDay(now.Add(-time.Hour), now.Add(3*time.Hour))
	saveSpace(ctx, t, e, work)
	receive(t, e, carol("in the day"))
	if n := next(1); len(n) != 1 || n[0].Notification.Title != "Carol" {
		t.Errorf("in its hours the space sent %v", n)
	}
}

// The notification of a person who can always reach the user comes in each
// space, and opens the one that shows the chat.
func TestPersonWhoAlwaysReachesTheUser(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	next := notifications(t, e)
	receive(t, e, carol("first"))
	for len(next()) == 0 {
	}
	browser := newPushBrowser(t)
	browser.save(e, false)
	changeSettings(t, e, func(s *v1.Settings) {
		s.Notifications = &v1.NotificationSettings{Buttons: []v1.BannerButton{v1.BannerButton_BANNER_BUTTON_REPLY, v1.BannerButton_BANNER_BUTTON_READ}}
	})
	person := personOf(t, e, "Carol")
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{
		Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{AlwaysNotify: true},
	}))(t)
	work, private := newSpaces(t, e)
	openSpace(ctx, t, e, private.Id)

	receive(t, e, carol("urgent"))
	n := next(1)
	if len(n) != 1 || n[0].PersonId != person || n[0].Notification.Body != "urgent" || n[0].Notification.GetSpaceId() != work.Id {
		t.Errorf("notifications = %v", n)
	}
	if p := browser.next(); p.Target != "personId/"+person+"/"+work.Id || len(p.Actions) != 1 || p.Actions[0].Action != "reply" {
		t.Errorf("push = %+v", p)
	}

	// A space with the passkey tells no name.
	askPasskey(t, e, work)
	receive(t, e, carol("secret"))
	if n := next(1); len(n) != 1 || n[0].Notification.Title != "Tutti" || n[0].PersonId != "" || n[0].Notification.SpaceId != nil {
		t.Errorf("a locked space sent %v", n)
	}
}

func TestForwardToAnotherSpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("whatsapp", "+33600000002", "Alice", "hello")
	message, _ := receive(t, e, carol("the plan"))
	alice := personOf(t, e, "Alice")
	r := func(change func(*v1.ForwardMessageRequest)) *v1.ForwardMessageResponse {
		t.Helper()
		r := &v1.ForwardMessageRequest{MessageId: message, Targets: []*v1.ForwardTarget{{PersonId: alice, Network: "whatsapp"}}}
		change(r)
		return Must(e.ForwardMessage(ctx, r))(t)
	}
	work, private := newSpaces(t, e)
	openSpace(ctx, t, e, work.Id)

	_, err := e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: message, Targets: []*v1.ForwardTarget{{PersonId: alice, Network: "whatsapp"}}})
	wantCode(t, err, connect.CodeFailedPrecondition)
	asks := r(func(r *v1.ForwardMessageRequest) { r.SpaceId = private.Id }).OtherSpace
	if asks.GetFromSpaceId() != work.Id || asks.GetToSpaceId() != private.Id {
		t.Errorf("the question = %v", asks)
	}
	// "Everything" asks also.
	openSpace(ctx, t, e, "")
	if asks := r(func(*v1.ForwardMessageRequest) {}).OtherSpace; asks == nil {
		t.Error("a forward from Everything asks nothing")
	}
	if sent := e.Sent(); len(sent) != 0 {
		t.Fatalf("a message left before the answer: %v", sent)
	}
	if asks := r(func(r *v1.ForwardMessageRequest) { r.SpaceId, r.ToOtherSpace = private.Id, true }).OtherSpace; asks != nil {
		t.Errorf("the question comes again: %v", asks)
	}
	e.Eventually("the forward leaves", func() bool { return len(e.Sent()) == 1 })

	// A space with the two accounts is one space.
	saveSpace(ctx, t, e, &v1.Space{Name: "Club", AccountIds: accountsOn(t, e, "slack", "whatsapp")})
	if asks := r(func(*v1.ForwardMessageRequest) {}).OtherSpace; asks != nil {
		t.Errorf("a forward in one space asks: %v", asks)
	}
}

// A message that the user wrote in a team has no account of its own.
func TestForwardOfAnOwnTeamMessageToAnotherSpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	mixed, alice, _ := relayTeam(t, e)
	members := []*v1.TeamMemberInput{{PersonId: personOf(t, e, "Carol")}, {PersonId: e.Receive("slack", "U0ERIN", "Erin", "hello")}}
	office := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Office", Members: members}))(t).Team
	work, private := newSpaces(t, e)
	asks := func(team *v1.Team) *v1.OtherSpace {
		t.Helper()
		own := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "the budget"}))(t).MessageId
		return Must(e.ForwardMessage(ctx, &v1.ForwardMessageRequest{
			MessageId: own, Targets: []*v1.ForwardTarget{{PersonId: alice, Network: "whatsapp"}},
		}))(t).OtherSpace
	}
	if other := asks(office); other.GetFromSpaceId() != work.Id || other.GetToSpaceId() != private.Id {
		t.Errorf("the question = %v", other)
	}
	// A team in the two spaces already shows its messages in Private.
	if other := asks(mixed); other != nil {
		t.Errorf("a forward in one space asks: %v", other)
	}
}

// Who can still reach the user is the same list in each space.
func TestTeamOfAClosedSpaceAlwaysReachesTheUser(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	team, _, _ := relayTeam(t, e)
	_, private := newSpaces(t, e)
	openSpace(ctx, t, e, private.Id)
	r := &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: team.Id}, Options: &v1.ChatOptions{AlwaysNotify: true}}
	_, err := e.SetChatOptions(ctx, r)
	wantCode(t, err, connect.CodeNotFound)
	r.AllSpaces = true
	Must(e.SetChatOptions(ctx, r))(t)
	isOn := func(c *v1.Chat) bool { return c.GetTeamId() == team.Id && c.Options.GetAlwaysNotify() }
	if chats := Must(e.ListChats(ctx, &v1.ListChatsRequest{AllSpaces: true}))(t).Chats; !slices.ContainsFunc(chats, isOn) {
		t.Errorf("the team does not reach the user: %v", chats)
	}
}

func TestTimedMessageLeavesFromAClosedSpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	receive(t, e, carol("hello"))
	person := personOf(t, e, "Carol")
	_, private := newSpaces(t, e)
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "on time", SendAt: timestamppb.New(time.Now().Add(2 * time.Second))}))(t)
	openSpace(ctx, t, e, private.Id)
	e.Eventually("the message leaves", func() bool { return len(e.Sent()) == 1 && e.Sent()[0] == "slack:on time" })
}

func TestNetworksOfASpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	work, private := newSpaces(t, e)
	openSpace(ctx, t, e, private.Id)
	if n := Must(e.ListNetworks(ctx, &v1.ListNetworksRequest{SpaceId: work.Id}))(t).Networks; len(n) != 1 || n[0].Id != "slack" {
		t.Errorf("networks = %v", n)
	}
}

// The next look at the hours repairs what a database problem stopped.
func TestHoursTellADatabaseProblem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	h, ctx, now := w.Hub, t.Context(), time.Now()
	work := saveSpace(ctx, t, w.Env, &v1.Space{Name: "Work", AccountIds: accountsOn(t, w.Env, "slack")})
	private := saveSpace(ctx, t, w.Env, &v1.Space{Name: "Private", AccountIds: accountsOn(t, w.Env, "sms", "whatsapp")})
	openSpace(ctx, t, w.Env, private.Id)
	hours := everyDay(now.Add(-8*time.Hour), now.Add(-time.Hour))
	for name, call := range map[string]func() func(context.Context) error{
		"SaveSpace with hours": func() func(context.Context) error {
			hours.EndMinute = (hours.EndMinute + 1) % (24 * 60)
			return run1(h.SaveSpace, &v1.SaveSpaceRequest{Space: &v1.Space{Id: work.Id, Name: "Work", AccountIds: work.AccountIds, Hours: hours}})
		},
		"ListSpaces after a switch": func() func(context.Context) error {
			w.exec("UPDATE settings SET space_left_id = $1 WHERE owner_id = 'me'", work.Id)
			return run1(h.ListSpaces, &v1.ListSpacesRequest{})
		},
		"ForwardMessage": func() func(context.Context) error {
			m, _ := receive(t, w.Env, carol("to the other space"))
			w.exec("UPDATE settings SET open_space_id = NULL WHERE owner_id = 'me'")
			return run1(h.ForwardMessage, &v1.ForwardMessageRequest{MessageId: m, Targets: []*v1.ForwardTarget{{PersonId: w.sam, Network: "sms"}}, SpaceId: private.Id})
		},
	} {
		t.Run(name, func(t *testing.T) { EachFault(t, call) })
	}
}
