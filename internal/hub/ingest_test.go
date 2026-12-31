package hub_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// sendTo sends a message from Tutti and returns what the network got.
func sendTo(t *testing.T, e *Env, r *v1.SendMessageRequest) *v1.SentMessage {
	t.Helper()
	return sentBy(t, e, func() string { return Must(e.SendMessage(t.Context(), r))(t).MessageId })
}

// sentBy waits until all the copies of a new message left, and returns the last one.
func sentBy(t *testing.T, e *Env, send func() string) *v1.SentMessage {
	t.Helper()
	before := len(Must(e.Fake.ListSent(t.Context(), &v1.ListSentRequest{}))(t).Messages)
	id := send()
	var sent *v1.SentMessage
	e.Eventually("sent", func() bool {
		var waiting int
		err := e.Pool.QueryRow(t.Context(), "SELECT count(*) FROM delivery WHERE message_id = $1 AND status <> 'sent'", id).Scan(&waiting)
		all := Must(e.Fake.ListSent(t.Context(), &v1.ListSentRequest{}))(t).Messages
		if err != nil || waiting > 0 || len(all) <= before {
			return false
		}
		sent = all[len(all)-1]
		return true
	})
	return sent
}

// WhatsApp does not tell which reaction a person removed.
func TestReactionRemovedWithoutEmoji(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("whatsapp", "+33600000002", "Alice", "hi")
	sent := sendTo(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "I got the job"})
	alice := &connector.Contact{Address: "+33600000002", Name: "Alice"}
	react := func(from *connector.Contact, emoji string, removed bool) {
		t.Helper()
		err := e.Hub.Ingest(ctx, "whatsapp", connector.ReactionChanged{
			ConversationID: sent.ConversationId, ExternalID: sent.ExternalId, From: from, Emoji: emoji, Removed: removed, At: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	lines := func() []*v1.Activity {
		return activity(t, e, v1.ActivityKind_ACTIVITY_KIND_REACTION).Items
	}

	// A person has one reaction on WhatsApp, so a new one takes the place of
	// the old one, also in the activity.
	react(alice, "👍", false)
	react(alice, "🎉", false)
	if r := last(t, e, person).Reactions; len(r) != 1 || r[0].Emoji != "🎉" {
		t.Errorf("reactions after a change = %v", r)
	}
	if a := lines(); len(a) != 1 || a[0].Emoji != "🎉" {
		t.Errorf("activity after a change = %v", a)
	}

	react(alice, "", true)
	if r := last(t, e, person).Reactions; len(r) != 0 {
		t.Errorf("reactions after the removal = %v", r)
	}
	if a := lines(); len(a) != 0 {
		t.Errorf("activity after the removal = %v", a)
	}

	// The same for a reaction of the owner, removed on the phone.
	react(nil, "👍", false)
	react(alice, "👍", false)
	react(nil, "", true)
	if r := last(t, e, person).Reactions; len(r) != 1 || r[0].Mine {
		t.Errorf("reactions after my removal = %v", r)
	}
	if a := lines(); len(a) != 1 {
		t.Errorf("activity after my removal = %v", a)
	}
}

// A message that Tutti sent has its network ID in the delivery only.
func TestChangeOfASentMessage(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("whatsapp", "+33600000002", "Alice", "hi")
	sent := sendTo(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "see you at 5"})
	ingest := func(event connector.Event) {
		t.Helper()
		if err := e.Hub.Ingest(ctx, "whatsapp", event); err != nil {
			t.Fatal(err)
		}
	}
	for _, body := range []string{"see you at 6", "see you at 7"} {
		ingest(connector.MessageEdited{ConversationID: sent.ConversationId, ExternalID: sent.ExternalId, Body: body, At: time.Now()})
		if m := last(t, e, person); m.Body != body || !m.Edited {
			t.Errorf("after the change to %q: %v", body, m)
		}
	}
	ingest(connector.MessageDeleted{ConversationID: sent.ConversationId, ExternalID: sent.ExternalId, At: time.Now()})
	if m := last(t, e, person); m.Body != "" || !m.Deleted {
		t.Errorf("after the deletion: %v", m)
	}

	// The network shows a quote as text when it has no replies. This text is
	// not the text of the message.
	bob := e.Receive("sms", "+33600000003", "Bob", "when?")
	question := last(t, e, bob).Id
	quoted := sendTo(t, e, &v1.SendMessageRequest{PersonId: bob, Network: "sms", Body: "at 5", ReplyTo: question})
	answer := Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: question}))(t).Messages[1].Id
	if quoted.Body == "at 5" {
		t.Fatalf("the SMS has no quote: %q", quoted.Body)
	}
	if err := e.Hub.Ingest(ctx, "sms", connector.MessageEdited{ConversationID: quoted.ConversationId, ExternalID: quoted.ExternalId, Body: quoted.Body + "!", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if m := byID(t, e, answer); m.Body != "at 5" || m.Edited {
		t.Errorf("a quote as text changed the message: %v", m)
	}
}

// The other conversations of a relay still have the message, until each network
// deleted it.
func TestChangeInOneLegOfARelay(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	team, _, _ := relayTeam(t, e)
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "at 8"}))(t)
	e.Eventually("the relay left", func() bool { return len(e.Sent()) == 6 })
	ingest := func(network string, event connector.Event) *v1.Message {
		if err := e.Hub.Ingest(ctx, network, event); err != nil {
			t.Fatal(err)
		}
		m := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team.Id}))(t).Messages
		return m[len(m)-1]
	}
	legs := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages[3:]
	for i, s := range legs {
		edited := ingest(s.Network, connector.MessageEdited{ConversationID: s.ConversationId, ExternalID: s.ExternalId, Body: "other", At: time.Now()})
		if edited.Body != "at 8" || edited.Edited || edited.Deleted {
			t.Errorf("after the edit on %s: %v", s.Network, edited)
		}
		deleted := ingest(s.Network, connector.MessageDeleted{ConversationID: s.ConversationId, ExternalID: s.ExternalId, At: time.Now()})
		if isLast := i == len(legs)-1; deleted.Deleted != isLast || (deleted.Body == "") != isLast {
			t.Errorf("after the deletion on %s, %d of %d: %v", s.Network, i+1, len(legs), deleted)
		}
	}
}

// The notification of a reaction in a team opens the team, and its line in the
// activity has the network of the person.
func TestReactionInATeamOpensTheTeam(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	browser := newPushBrowser(t)
	browser.save(e, false)
	changeSettings(t, e, func(s *v1.Settings) {
		s.Notifications = &v1.NotificationSettings{Ways: map[string]*v1.NotifyWay{"reaction": {Banner: true}}}
	})
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Family", Members: []*v1.FakeContact{{Address: "U0BOB", Name: "Bob"}}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0BOB", FromName: "Bob", Body: "hello", GroupId: g})
	team := chatOf(t, e, "Family").GetTeamId()
	sent := sentBy(t, e, func() string {
		return Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: "dinner at 8"}))(t).MessageId
	})
	Must(e.Fake.ReactReceived(ctx, &v1.ReactReceivedRequest{
		Network: "slack", ConversationId: sent.ConversationId, ExternalId: sent.ExternalId, FromAddress: "U0BOB", FromName: "Bob", Emoji: "👍",
	}))(t)
	if p := browser.next(); p.Target != "teamId/"+team || p.Title != "Bob" {
		t.Errorf("notification = %+v", p)
	}
	for network, want := range map[string]int{"slack": 1, "sms": 0} {
		r := &v1.ListActivityRequest{Kinds: []v1.ActivityKind{v1.ActivityKind_ACTIVITY_KIND_REACTION}, Networks: []string{network}}
		if a := Must(e.ListActivity(ctx, r))(t).Items; len(a) != want || want == 1 && a[0].Network != network {
			t.Errorf("reactions on %s = %v", network, a)
		}
	}
}

// Many devices ask for a file that Tutti did not download yet. One download
// serves them all, also when the device that started it leaves.
func TestFileDownloadedTwoTimesIsKeptOneTime(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	in := alice("")
	in.Files = []*v1.FakeFile{{Name: "a.png", MediaType: "image/png", Data: []byte("png")}}
	receive(t, e, in)
	file := last(t, e, personOf(t, e, "Alice")).Attachments[0].Id
	started, release := e.Nets["whatsapp"].HoldDownloads()
	firstCtx, leave := context.WithCancel(ctx)
	defer leave()
	first := make(chan error, 1)
	go func() {
		_, err := e.Hub.FileData(firstCtx, file)
		first <- err
	}()
	e.Eventually("the download runs", func() bool { return started() == 1 })
	others, queries := QueryNames(ctx)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if data, err := e.Hub.FileData(others, file); err != nil || string(data) != "png" {
				t.Errorf("data = %q, %v", data, err)
			}
		})
	}
	e.Eventually("the other devices ask", func() bool { return queries("GetAttachment") == 2 })
	leave()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("the device that left: %v", err)
	}
	release()
	wg.Wait()
	if n := started(); n != 1 {
		t.Errorf("%d downloads", n)
	}
	var blobs int
	if err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM blob").Scan(&blobs); err != nil || blobs != 1 {
		t.Errorf("%d copies of the file, %v", blobs, err)
	}
	if data, err := e.Hub.FileData(ctx, file); err != nil || string(data) != "png" {
		t.Errorf("data after = %q, %v", data, err)
	}
}

// The page tells who is in a group only when it knows all the people.
func TestTeamTellsIfItKnowsAllItsMembers(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	alice, bob := connector.Contact{Address: "+33600000002", Name: "Alice"}, connector.Contact{Address: "+33600000003", Name: "Bob"}
	carol := connector.Contact{Address: "+33600000004", Name: "Carol"}
	both := []connector.Contact{alice, carol} // Two groups with the same people are one chat.
	for _, tt := range []struct {
		title   string
		group   connector.Conversation
		sender  *connector.Contact
		members int
		known   bool
	}{
		{"a complete list", connector.Conversation{ID: "all", Members: []connector.Contact{alice, bob}}, &alice, 2, true},
		{"no list", connector.Conversation{ID: "none"}, &alice, 1, false},
		{"no list for a message of the owner", connector.Conversation{ID: "mine"}, nil, 0, false},
		{"a part of the list", connector.Conversation{ID: "part", Members: both, Partial: true}, &alice, 2, false},
		{"the list comes later", connector.Conversation{ID: "part", Members: both}, &alice, 2, true},
		{"a message without the list changes nothing", connector.Conversation{ID: "part"}, &alice, 2, true},
		{"the group is now too large", connector.Conversation{ID: "part", Members: both, Partial: true}, &alice, 2, false},
	} {
		tt.group.Title = "Group " + tt.group.ID
		err := e.Hub.Ingest(ctx, "whatsapp", connector.MessageReceived{Conversation: tt.group, Sender: tt.sender, ExternalID: tt.title, Body: "hi", At: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		chat := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: chatOf(t, e, tt.group.Title).GetTeamId()}))(t)
		if team := chat.Teams[0]; len(team.Members) != tt.members || team.MembersKnown != tt.known {
			t.Errorf("%s: %d members, known = %v", tt.title, len(team.Members), team.MembersKnown)
		}
	}
}

// A bridge gives no members for a group that the network does not describe.
func TestMessageWithoutMembersKeepsTheTeam(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "Family", Members: []*v1.FakeContact{
		{Address: "+33600000002", Name: "Alice"}, {Address: "+33600000003", Name: "Bob"},
	}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", FromName: "Alice", Body: "hello", GroupId: g})
	members := func() (n int) {
		t.Helper()
		if err := e.Pool.QueryRow(ctx, "SELECT count(*) FROM team_member").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := members(); n != 2 {
		t.Fatalf("%d members at the start", n)
	}
	alice := &connector.Contact{Address: "+33600000002", Name: "Alice"}
	err := e.Hub.Ingest(ctx, "whatsapp", connector.MessageReceived{
		Conversation: connector.Conversation{ID: g, Title: "WhatsApp group"}, Sender: alice, ExternalID: "later", Body: "still here", At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	c := chatOf(t, e, "Family")
	if n := members(); n != 2 || c.LastBody != "still here" {
		t.Errorf("%d members, chat = %v", n, c)
	}
}
