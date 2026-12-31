package hub_test

import (
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func setVIP(t *testing.T, e *Env, person string, vip bool) {
	t.Helper()
	Must(e.SetChatOptions(t.Context(), &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{Vip: vip}}))(t)
}

// isVIP tells if the chat of a person is the one of a VIP.
func isVIP(t *testing.T, e *Env, person string) bool {
	t.Helper()
	chats := Must(e.ListChats(t.Context(), &v1.ListChatsRequest{}))(t).Chats
	i := slices.IndexFunc(chats, func(c *v1.Chat) bool { return c.GetPersonId() == person })
	if i < 0 {
		t.Fatalf("no chat of %s", person)
	}
	return chats[i].GetOptions().GetVip()
}

func TestAMessageOfAVIP(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Office", Members: []*v1.FakeContact{{Address: "U0CAROL", Name: "Carol"}, {Address: "U0ERIN", Name: "Erin"}}}))(t).GroupId
	inTeam := func(from string) {
		t.Helper()
		receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: from, GroupId: group, Body: "from " + from})
	}
	inTeam("U0CAROL")
	team, carolID := chatOf(t, e, "Office").GetTeamId(), personOf(t, e, "Carol")
	read := func() {
		t.Helper()
		Must(e.MarkChatsRead(ctx, &v1.MarkChatsReadRequest{PersonIds: []string{carolID}, TeamIds: []string{team}, Until: timestamppb.Now()}))(t)
	}
	read()
	setVIP(t, e, carolID, true)
	next := notifications(t, e)
	inTeam("U0ERIN")
	if n := next(); len(n) != 0 || chatOf(t, e, "Office").VipUnread {
		t.Errorf("a person of the team sent %v", n)
	}
	inTeam("U0CAROL")
	if n := next(1); len(n) != 1 || !chatOf(t, e, "Office").VipUnread {
		t.Errorf("a VIP in a team sent %v", n)
	}

	// The user is busy the complete day.
	night := func(waits bool) {
		changeSettings(t, e, func(s *v1.Settings) {
			s.Notifications = &v1.NotificationSettings{Quiet: &v1.QuietHours{EndMinute: 24*60 - 1}, NoVipInQuiet: waits}
		})
	}
	night(true)
	inTeam("U0CAROL")
	if n := next(); len(n) != 0 {
		t.Errorf("a VIP that waits sent %v", n)
	}
	night(false)
	inTeam("U0CAROL")
	if n := next(1); len(n) != 1 {
		t.Errorf("a VIP in the quiet hours sent %v", n)
	}
	read()
	if c := chatOf(t, e, "Office"); c.VipUnread || c.Unread != 0 {
		t.Errorf("a chat that the user read = %v", c)
	}

	// A hidden chat does not tell that a VIP wrote.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_TeamId{TeamId: team}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	inTeam("U0CAROL")
	open, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token)
	for _, c := range Must(e.ListChats(open, &v1.ListChatsRequest{}))(t).Chats {
		if c.GetTeamId() == team && (!c.Flags.Hidden || c.Unread != 1 || c.VipUnread) {
			t.Errorf("the hidden chat = %v", c)
		}
	}
}

func TestMarkChatsReadStopsAtWhatTheUserSaw(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	changeSettings(t, e, func(s *v1.Settings) { s.ReadReceipts = true })
	person := e.Receive("whatsapp", "+33600000002", "Alice", "one")
	_, root := receive(t, e, carol("question"))
	reply := carol("answer")
	reply.ReplyTo = root.ExternalId
	receive(t, e, reply)
	seen := timestamppb.Now()
	time.Sleep(2 * time.Millisecond)
	e.Receive("whatsapp", "+33600000002", "Alice", "two")
	Must(e.MarkChatsRead(ctx, &v1.MarkChatsReadRequest{PersonIds: []string{person, personOf(t, e, "Carol")}, Until: seen}))(t)
	if a, c := chatOf(t, e, "Alice").Unread, chatOf(t, e, "Carol").Unread; a != 1 || c != 0 {
		t.Errorf("unread = %d and %d", a, c)
	}
	e.Eventually("receipt", func() bool { return slices.Contains(signals(t, e), "whatsapp read direct:+33600000002") })
}

func TestAMergeAndASplitKeepTheVIP(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	noor := e.Receive("telegram", "@noorh", "Noor Haddad", "one")
	sms := e.Receive("sms", "+33600000009", "Noor H", "two")
	setVIP(t, e, sms, true)
	merge := func() string {
		return Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: noor, MergePersonId: sms}))(t).MergeId
	}
	undo := merge()
	if !isVIP(t, e, noor) {
		t.Error("the merge lost the VIP")
	}
	Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: undo}))(t)
	if !isVIP(t, e, noor) || !isVIP(t, e, sms) {
		t.Error("the undo lost the VIP")
	}
	split := func() {
		Must(e.SplitPerson(ctx, &v1.SplitPersonRequest{PersonId: noor, IdentityId: identity(t, e, noor, "sms")}))(t)
	}
	merge()
	split()
	if !isVIP(t, e, noor) || !isVIP(t, e, sms) {
		t.Error("the split lost the VIP")
	}
	// The last choice of the user counts for the two parts.
	merge()
	setVIP(t, e, noor, false)
	split()
	if isVIP(t, e, noor) || isVIP(t, e, sms) {
		t.Error("the split made a VIP")
	}
}
