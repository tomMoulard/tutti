package hub_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// receive simulates a message and returns its ID in Tutti.
func receive(t *testing.T, e *Env, r *v1.ReceiveRequest) (id string, at *v1.ReceiveResponse) {
	t.Helper()
	at = Must(e.Fake.Receive(t.Context(), r))(t)
	e.Eventually("receive "+r.Body, func() bool {
		return e.Pool.QueryRow(t.Context(), "SELECT id FROM message WHERE external_id = $1", at.ExternalId).Scan(&id) == nil
	})
	return id, at
}

func carol(body string) *v1.ReceiveRequest {
	return &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", FromName: "Carol", Body: body}
}

func alice(body string) *v1.ReceiveRequest {
	return &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", FromName: "Alice", Body: body}
}

func personOf(t *testing.T, e *Env, title string) string {
	t.Helper()
	return chatOf(t, e, title).GetPersonId()
}

func chatOf(t *testing.T, e *Env, title string) *v1.Chat {
	t.Helper()
	for _, c := range Must(e.ListChats(t.Context(), &v1.ListChatsRequest{}))(t).Chats {
		if c.Title == title {
			return c
		}
	}
	t.Fatalf("no chat %q", title)
	return nil
}

func upload(t *testing.T, e *Env, name, content string) (id string, status int) {
	t.Helper()
	r, err := e.HTTP.Post(e.URL+"/files?name="+name, "application/octet-stream", strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	var out struct{ ID string }
	_ = json.NewDecoder(r.Body).Decode(&out)
	return out.ID, r.StatusCode
}

func download(t *testing.T, e *Env, id, token string) (string, int, http.Header) {
	t.Helper()
	q, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.URL+"/files/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		q.Header.Set("Tutti-Unlock", token)
	}
	r, err := e.HTTP.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Body.Close() }()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data), r.StatusCode, r.Header
}

func last(t *testing.T, e *Env, person string) *v1.Message {
	t.Helper()
	m := chat(t, e, person).Messages
	return m[len(m)-1]
}

func activity(t *testing.T, e *Env, kinds ...v1.ActivityKind) *v1.ListActivityResponse {
	t.Helper()
	return Must(e.ListActivity(t.Context(), &v1.ListActivityRequest{Kinds: kinds}))(t)
}

func TestUnread(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	first, _ := receive(t, e, alice("one"))
	receive(t, e, alice("two"))
	if c := chatOf(t, e, "Alice"); c.Unread != 2 {
		t.Errorf("unread = %d", c.Unread)
	}
	person := personOf(t, e, "Alice")
	read := func(id string) {
		Must(e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: person}, LastMessageId: id}))(t)
	}
	read(first)
	m := chat(t, e, person).Messages
	if chatOf(t, e, "Alice").Unread != 1 || m[0].Unread || !m[1].Unread {
		t.Errorf("messages = %v", m)
	}
	read(m[1].Id)
	if a := activity(t, e); chatOf(t, e, "Alice").Unread != 0 || a.Unread != 0 {
		t.Errorf("activity = %v", a)
	}
}

func TestThreadOnSlack(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	root, at := receive(t, e, carol("Which date?"))
	person := personOf(t, e, "Carol")
	id := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "Monday", ReplyTo: root}))(t).MessageId
	e.Eventually("the reply left in the thread", func() bool {
		s := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages
		return len(s) == 1 && s[0].ReplyTo == at.ExternalId
	})
	answer := carol("Good")
	answer.ReplyTo = at.ExternalId
	receive(t, e, answer)

	m := chat(t, e, person).Messages
	if len(m) != 1 || m[0].Thread == nil || m[0].Thread.Replies != 2 || m[0].Thread.Unread != 1 {
		t.Fatalf("chat = %v", m)
	}
	thread := Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: id}))(t)
	if bodies(thread.Messages) != "Which date?|Monday|Good" || thread.GetPersonId() != person || thread.Title != "Carol" {
		t.Errorf("thread = %v", thread)
	}
	if list := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{OnlyUnread: true}))(t).Threads; len(list) != 1 {
		t.Errorf("threads = %v", list)
	}
	if a := activity(t, e, v1.ActivityKind_ACTIVITY_KIND_THREAD); len(a.Items) != 1 || a.Items[0].ThreadId != root || a.UnreadThreads != 1 {
		t.Errorf("activity = %v", a)
	}
	Must(e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_ThreadId{ThreadId: root}, LastMessageId: thread.Messages[2].Id}))(t)
	if list := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{OnlyUnread: true}))(t).Threads; len(list) != 0 {
		t.Errorf("unread threads = %v", list)
	}
	s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	s.RepliesInChat = true
	Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s}))(t)
	if n := len(chat(t, e, person).Messages); n != 3 {
		t.Errorf("%d messages with the replies in the chat", n)
	}
}

func TestThreadNamesHaveTheOrderOfTheFirstReplies(t *testing.T) {
	t.Parallel()
	e := Start(t)
	group := Must(e.Fake.CreateGroup(t.Context(), &v1.CreateGroupRequest{Network: "slack", Title: "Studio", Members: []*v1.FakeContact{{Address: "U0NOOR", Name: "Noor"}, {Address: "U0THEO", Name: "Theo"}}}))(t).GroupId
	say := func(address, name, body, replyTo string) (string, string) {
		id, at := receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: address, FromName: name, GroupId: group, Body: body, ReplyTo: replyTo})
		return id, at.ExternalId
	}
	root, question := say("U0NOOR", "Noor", "Who can help?", "")
	say("U0THEO", "Theo", "I can", question)
	say("U0NOOR", "Noor", "Thank you", question)
	say("U0THEO", "Theo", "At 9", question)
	if thread := byID(t, e, root).Thread; strings.Join(thread.Names, ", ") != "Theo, Noor" {
		t.Errorf("names = %v", thread.Names)
	}
}

func TestQuoteOnWhatsApp(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	root, _ := receive(t, e, alice("Dinner?"))
	person := personOf(t, e, "Alice")
	yes := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "Yes", ReplyTo: root}))(t).MessageId
	if m := byID(t, e, yes); m.ReplyTo.GetBody() != "Dinner?" || m.ReplyTo.SenderName != "Alice" || m.ThreadId != root {
		t.Errorf("message = %v", m)
	}
	other, _ := receive(t, e, carol("x"))
	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "x", ReplyTo: other})
	if err == nil {
		t.Error("an answer to a message of a different chat was accepted")
	}
}

func TestReactions(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hi"))
	person := personOf(t, e, "Alice")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "I got the job"}))(t)
	var sent *v1.SentMessage
	e.Eventually("sent", func() bool {
		if s := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages; len(s) == 1 {
			sent = s[0]
		}
		return sent != nil && last(t, e, person).Deliveries[0].Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT
	})
	react := func(emoji string, removed bool) {
		Must(e.Fake.ReactReceived(ctx, &v1.ReactReceivedRequest{
			Network: "whatsapp", ConversationId: sent.ConversationId, ExternalId: sent.ExternalId,
			FromAddress: "+33600000002", FromName: "Alice", Emoji: emoji, Removed: removed,
		}))(t)
	}
	react("👍", false)
	e.Eventually("reaction", func() bool { return len(last(t, e, person).Reactions) == 1 })
	id := last(t, e, person).Id
	Must(e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: id, Emoji: "👍"}))(t)
	if r := last(t, e, person).Reactions; len(r) != 1 || !r[0].Mine || len(r[0].People) != 1 || r[0].People[0].Name != "Alice" || r[0].People[0].PersonId != person {
		t.Errorf("reactions = %v", r)
	}
	// WhatsApp has one reaction for each person.
	Must(e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: id, Emoji: "🎉"}))(t)
	if r := last(t, e, person).Reactions; len(r) != 2 {
		t.Errorf("reactions = %v", r)
	}
	react("👍", true)
	e.Eventually("removed", func() bool { return len(last(t, e, person).Reactions) == 1 })
	if a := activity(t, e, v1.ActivityKind_ACTIVITY_KIND_REACTION); len(a.Items) > 1 {
		t.Errorf("activity = %v", a)
	}
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	_, err := e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: last(t, e, bob).Id, Emoji: "👍"})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

// reactIn simulates a person who puts or removes 👍.
func reactIn(t *testing.T, e *Env, network string, to *v1.ReceiveResponse, from connector.Contact, removed bool) {
	t.Helper()
	err := e.Hub.Ingest(t.Context(), network, connector.ReactionChanged{
		ConversationID: to.ConversationId, ExternalID: to.ExternalId, From: &from, Emoji: "👍", Removed: removed, At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A person who reacts from two addresses counts one time after the merge.
func TestReactionsOfAMergedPerson(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	_, message := receive(t, e, carol("The van is booked"))
	carol := personOf(t, e, "Carol")
	reactIn(t, e, "slack", message, connector.Contact{Address: "U0CAROL2", Name: "Carol at work"}, false)
	reactIn(t, e, "slack", message, connector.Contact{Address: "U0CAROL3", Name: "Carol at home"}, false)
	people := last(t, e, carol).Reactions[0].People
	if len(people) != 2 {
		t.Fatalf("people = %v", people)
	}
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: people[0].PersonId, MergePersonId: people[1].PersonId}))(t)
	if after := last(t, e, carol).Reactions[0].People; len(after) != 1 {
		t.Errorf("people = %v", after)
	}
}

// The user has one reaction on a message, also on a network that permits many.
// The reactions of the other people stay.
func TestOneReactionOfTheUser(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	id, message := receive(t, e, carol("The van is booked"))
	person := personOf(t, e, "Carol")
	reactIn(t, e, "slack", message, connector.Contact{Address: "U0CAROL", Name: "Carol"}, false)
	for _, emoji := range []string{"👍", "👀", "🎉", "🎉"} {
		Must(e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: id, Emoji: emoji}))(t)
	}
	good := func() bool {
		r := last(t, e, person).Reactions
		return len(r) == 2 && r[0].Emoji == "👍" && !r[0].Mine && len(r[0].People) == 1 && r[1].Emoji == "🎉" && r[1].Mine
	}
	e.Eventually("only the last reaction of the user", good)

	_, err := e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: id, Emoji: fake.RefusedEmoji})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if !good() {
		t.Error("a refused reaction changed the last one")
	}
}

// A message of a relay is on networks with one reaction, with many, and with
// none.
func TestOneReactionOfTheUserInARelay(t *testing.T) {
	t.Parallel()
	for _, second := range []*v1.ReceiveRequest{
		{Network: "sms", FromAddress: "+33600000003", FromName: "Bob", Body: "b"},
		carol("c"),
	} {
		t.Run(second.Network, func(t *testing.T) {
			t.Parallel()
			e, ctx := Start(t), t.Context()
			members := []*v1.TeamMemberInput{
				{PersonId: e.Receive("whatsapp", "+33600000002", "Alice", "a")},
				{PersonId: e.Receive(second.Network, second.FromAddress, second.FromName, second.Body)},
			}
			team := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Trip", Members: members, AcceptRelay: true}))(t).Team
			e.Eventually("notices", func() bool { return len(e.Sent()) == 2 })
			m := left(t, e, Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "at nine"}))(t).MessageId)
			for _, emoji := range []string{"👍", "🎉"} {
				Must(e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: m.Id, Emoji: emoji}))(t)
			}
			e.Eventually("only the last reaction", func() bool {
				r := byID(t, e, m.Id).Reactions
				return len(r) == 1 && r[0].Emoji == "🎉" && r[0].Mine
			})
		})
	}
}

// A network can tell only how many people reacted. Tutti shows the number, and
// guesses no name.
func TestReactionsWithoutNames(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	id, message := receive(t, e, alice("hi"))
	person := personOf(t, e, "Alice")
	tell := func(emoji string, n int32) {
		Must(e.Fake.ReactReceived(ctx, &v1.ReactReceivedRequest{Network: "whatsapp", ConversationId: message.ConversationId, ExternalId: message.ExternalId, Emoji: emoji, Count: n}))(t)
	}
	react := func(removed bool) {
		reactIn(t, e, "whatsapp", message, connector.Contact{Address: "+33600000002", Name: "Alice"}, removed)
	}
	wait := func(name string, want ...int32) {
		t.Helper()
		e.Eventually(name, func() bool {
			var got []int32
			for _, r := range last(t, e, person).Reactions {
				got = append(got, r.Unnamed)
			}
			return slices.Equal(got, want)
		})
	}
	react(false)
	tell("👍", 4)
	wait("Alice and three more", 3)
	tell("🎉", 2)
	wait("a new number replaces all of them", 0, 2)
	tell("👍", 2)
	wait("Alice and one more", 1)
	react(true)
	wait("one person, after the removal of Alice", 1)
	react(true) // Now a person who was only a number.
	wait("nobody")
	tell("👍", 1)
	wait("one person", 1)
	Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: id}))(t)
	e.Eventually("no number after the deletion", func() bool { return count(t, e, "SELECT count(*) FROM unnamed_reaction") == 0 })
}

func TestFiles(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	in := alice("")
	in.Files = []*v1.FakeFile{{Name: "page.html", MediaType: "text/html", Data: []byte("<script>1</script>")}, {Name: "a.png", MediaType: "image/png", Data: []byte("png")}}
	receive(t, e, in)
	person := personOf(t, e, "Alice")
	files := last(t, e, person).Attachments
	if len(files) != 2 || files[0].Name != "page.html" || files[0].Size != 18 {
		t.Fatalf("attachments = %v", files)
	}
	data, _, h := download(t, e, files[0].Id, "")
	if data != "<script>1</script>" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("data %q, header %v", data, h)
	}
	if _, _, h := download(t, e, files[1].Id, ""); h.Get("Content-Type") != "image/png" {
		t.Errorf("header = %v", h)
	}

	id, _ := upload(t, e, "plan.pdf", "content")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", AttachmentIds: []string{id}}))(t)
	e.Eventually("the file left", func() bool {
		s := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages
		return len(s) == 1 && slices.Equal(s[0].FileNames, []string{"plan.pdf"})
	})
	// A file goes with one message only, and never by a network without files.
	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", AttachmentIds: []string{id}})
	if err == nil {
		t.Error("the same upload was accepted two times")
	}
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	id, _ = upload(t, e, "b.pdf", "x")
	_, err = e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: bob, Network: "sms", AttachmentIds: []string{id}})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if _, status := upload(t, e, "big", strings.Repeat("x", 25<<20+1)); status != http.StatusRequestEntityTooLarge {
		t.Errorf("status of a large file = %d", status)
	}

	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if data, status, _ := download(t, e, files[0].Id, ""); status == http.StatusOK || strings.Contains(data, "script") {
		t.Errorf("a file of a hidden chat is open: %d %q", status, data)
	}
	token := Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token
	if _, status, _ := download(t, e, files[0].Id, token); status != http.StatusOK {
		t.Errorf("status with the token = %d", status)
	}
}

func TestSearchDoesNotShowHiddenChats(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("The train leaves at nine"))
	receive(t, e, carol("Which train?"))
	search := func(q string) string {
		var out []string
		for _, m := range Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: q}))(t).Messages {
			out = append(out, m.Title)
		}
		return strings.Join(out, ",")
	}
	if got := search("TRAIN"); got != "Carol,Alice" {
		t.Errorf("found %q", got)
	}
	if got := search("train network:slack"); got != "Carol" {
		t.Errorf("found %q", got)
	}
	if got := search("train from:me") + search("100%") + search("tr_in"); got != "" {
		t.Errorf("found %q", got)
	}
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Alice")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if got := search("train"); got != "Carol" {
		t.Errorf("found %q after the chat is hidden", got)
	}
	for _, a := range activity(t, e).Items {
		if a.Title == "Alice" || a.Name == "Alice" {
			t.Errorf("the activity shows a hidden chat: %v", a)
		}
	}
}

func TestActivity(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Launch", Members: []*v1.FakeContact{
		{Address: "U0CAROL", Name: "Carol"}, {Address: "U0DAN", Name: "Dan"},
	}}))(t).GroupId
	say := carol("@Tom can you look?")
	say.GroupId = g
	receive(t, e, say)
	say = carol("tomorrow is fine")
	say.GroupId = g
	receive(t, e, say)
	if a := activity(t, e, v1.ActivityKind_ACTIVITY_KIND_MENTION); len(a.Items) != 1 || a.Items[0].Title != "Launch" {
		t.Errorf("mentions = %v", a)
	}
	call := Must(e.Fake.ReceiveCall(ctx, &v1.ReceiveCallRequest{Network: "whatsapp", FromAddress: "+33600000002", FromName: "Alice"}))(t).CallId
	e.Eventually("ring", func() bool {
		return len(Must(e.ListActiveCalls(ctx, &v1.ListActiveCallsRequest{}))(t).Calls) == 1
	})
	Must(e.Fake.MissCall(ctx, &v1.MissCallRequest{Network: "whatsapp", CallId: call}))(t)
	e.Eventually("missed call", func() bool { return len(activity(t, e, v1.ActivityKind_ACTIVITY_KIND_CALL).Items) == 1 })

	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", SendError: "offline"}))(t)
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: bob, Network: "sms", Body: "x"}))(t)
	e.Eventually("failed", func() bool {
		return len(activity(t, e, v1.ActivityKind_ACTIVITY_KIND_FAILED).Items) == 1 && chatOf(t, e, "Bob").Failed
	})
	if activity(t, e).Unread == 0 {
		t.Error("nothing is unread")
	}
	Must(e.MarkActivityRead(ctx, &v1.MarkActivityReadRequest{}))(t)
	if a := activity(t, e); a.Unread != 0 {
		t.Errorf("unread = %d", a.Unread)
	}
}

func TestActivityTellsWhatAMessageWithoutTextHas(t *testing.T) {
	t.Parallel()
	e := Start(t)
	photo := carol("")
	photo.Files = []*v1.FakeFile{{Name: "van.png", MediaType: "image/png", Data: []byte("x")}}
	receive(t, e, photo)
	if a := activity(t, e).Items; len(a) != 1 || a[0].Body != "van.png" {
		t.Errorf("activity = %v", a)
	}
}

func TestFindInTheActivity(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	e.Receive("sms", "+33600000003", "Bob", "Lunch on Friday?")
	e.Receive("whatsapp", "+33600000002", "Alice", "100% ready")
	bodies := func(r *v1.ListActivityRequest) string {
		all := []string{}
		for _, a := range Must(e.ListActivity(ctx, r))(t).Items {
			all = append(all, a.Body)
		}
		return strings.Join(all, "|")
	}
	for _, x := range []struct {
		r    *v1.ListActivityRequest
		want string
	}{
		{&v1.ListActivityRequest{Text: " LUNCH "}, "Lunch on Friday?"},
		{&v1.ListActivityRequest{Text: "alice"}, "100% ready"},
		{&v1.ListActivityRequest{Text: "0%"}, "100% ready"},
		{&v1.ListActivityRequest{Text: "nothing"}, ""},
		{&v1.ListActivityRequest{Networks: []string{"sms", "email"}}, "Lunch on Friday?"},
		{&v1.ListActivityRequest{Networks: []string{"sms"}, Text: "alice"}, ""},
	} {
		if got := bodies(x.r); got != x.want {
			t.Errorf("%v: %q, want %q", x.r, got, x.want)
		}
	}
	id := activity(t, e).Items[0].Id
	Must(e.MarkActivityRead(ctx, &v1.MarkActivityReadRequest{}))(t)
	Must(e.MarkActivityRead(ctx, &v1.MarkActivityReadRequest{Ids: []string{id}, Unread: true}))(t)
	if a := activity(t, e); a.Unread != 1 || !a.Items[0].Unread {
		t.Errorf("unread = %d", a.Unread)
	}
	if _, err := e.MarkActivityRead(ctx, &v1.MarkActivityReadRequest{Unread: true}); err == nil {
		t.Error("all the lines are new again")
	}
}

// collect waits until this number of events came, for some seconds at most,
// because an event comes some queries after its message. Then it waits for a
// short silence, so an event too many is also in the result.
func collect[T any](events <-chan T, want int) []T {
	var out []T
	late := time.After(5 * time.Second)
	for {
		silence := time.After(300 * time.Millisecond)
		if len(out) < want {
			silence = late
		}
		select {
		case n := <-events:
			out = append(out, n)
		case <-silence:
			return out
		}
	}
}

func TestCollectWaitsForALateEvent(t *testing.T) {
	t.Parallel()
	events := make(chan int, 2)
	go func() {
		time.Sleep(600 * time.Millisecond)
		events <- 1
	}()
	if got := collect(events, 1); len(got) != 1 {
		t.Errorf("a late event is lost: %v", got)
	}
	if got := collect(events, 0); len(got) != 0 {
		t.Errorf("an event from nothing: %v", got)
	}
	events <- 2
	events <- 3
	if got := collect(events, 1); len(got) != 2 {
		t.Errorf("an event too many is not in the result: %v", got)
	}
}

// notifications collects what a client shows outside of its window. The
// number is how many the test expects: the answer waits for them.
func notifications(t *testing.T, e *Env) func(want ...int) []*v1.SubscribeResponse {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	if !stream.Receive() {
		t.Fatal(stream.Err())
	}
	events, done := make(chan *v1.SubscribeResponse, 100), make(chan struct{})
	go func() {
		defer close(done)
		for stream.Receive() {
			if stream.Msg().Kind == v1.ChangeKind_CHANGE_KIND_NOTIFICATION {
				events <- stream.Msg()
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	return func(want ...int) []*v1.SubscribeResponse {
		return collect(events, append(want, 0)[0])
	}
}

func TestNotifications(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	next := notifications(t, e)
	receive(t, e, alice("first"))
	for len(next()) == 0 { // It can arrive late, and is not a part of this test.
	}
	person := personOf(t, e, "Alice")
	before := time.Now()
	receive(t, e, alice("hello"))
	n := next(1)
	if len(n) != 1 || n[0].Notification.Title != "Alice" || n[0].Notification.Body != "hello" || !n[0].Notification.Banner || n[0].PersonId != person {
		t.Fatalf("notifications = %v", n)
	}
	// The message is not later than its notification: "Mark as read" uses the time.
	chat := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person}))(t).Messages
	at := n[0].Notification.At.AsTime()
	if last := chat[len(chat)-1].SentAt.AsTime(); at.Before(last) || at.Before(before) || at.After(time.Now()) {
		t.Errorf("the notification of %v has the time %v", last, at)
	}
	flags := func(f *v1.ChatFlags) {
		Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: f}))(t)
	}
	flags(&v1.ChatFlags{Muted: true})
	receive(t, e, alice("quiet"))
	if n := next(); len(n) != 0 {
		t.Errorf("a muted chat sent %v", n)
	}
	flags(&v1.ChatFlags{})
	mute := func(until time.Duration) {
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{MutedUntil: timestamppb.New(time.Now().Add(until))}}))(t)
	}
	mute(time.Hour)
	receive(t, e, alice("in this hour"))
	if n := next(); len(n) != 0 {
		t.Errorf("a chat that is muted for an hour sent %v", n)
	}
	mute(-time.Second)
	receive(t, e, alice("after the hour"))
	if n := next(1); len(n) != 1 {
		t.Errorf("after the hour: %v", n)
	}
	settings := func(change *v1.NotificationSettings) {
		s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
		s.Notifications = change
		Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s}))(t)
	}
	settings(&v1.NotificationSettings{HideText: true})
	receive(t, e, alice("secret plan"))
	if n := next(1); len(n) != 1 || strings.Contains(n[0].String(), "secret") {
		t.Errorf("notifications = %v", n)
	}
	settings(&v1.NotificationSettings{PausedUntil: timestamppb.New(time.Now().Add(time.Hour)), Words: []string{"urgent"}})
	receive(t, e, alice("later"))
	if n := next(); len(n) != 0 {
		t.Errorf("a pause sent %v", n)
	}
	settings(nil)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	flags(&v1.ChatFlags{Hidden: true})
	receive(t, e, alice("private"))
	for _, n := range next() {
		if text := n.String(); strings.Contains(text, "Alice") || strings.Contains(text, "private") || strings.Contains(text, person) {
			t.Errorf("a hidden chat is in the notification: %v", n)
		}
	}
}

func TestUndoSend(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hi"))
	person := personOf(t, e, "Alice")
	s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	s.UndoSendSeconds = 2
	zero := int32(0)
	s.NetworkRules = map[string]*v1.NetworkRules{"sms": {UndoSendSeconds: &zero}}
	Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s}))(t)
	send := func(body string) string {
		return Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: body}))(t).MessageId
	}
	stopped := send("typo")
	if c := chat(t, e, person); len(c.Scheduled) != 1 || !c.Scheduled[0].Held {
		t.Fatalf("scheduled = %v", c.Scheduled)
	}
	Must(e.CancelScheduled(ctx, &v1.CancelScheduledRequest{MessageId: stopped}))(t)
	send("good")
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: bob, Network: "sms", Body: "now"}))(t)
	e.Eventually("both left", func() bool { return len(e.Sent()) == 2 })
	if got := e.Sent(); !slices.Equal(got, []string{"sms:now", "whatsapp:good"}) {
		t.Errorf("sent %v", got)
	}

	// A person wins over the network, and "Off" is a value too.
	options := func(seconds int32) {
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{UndoSendSeconds: &seconds}}))(t)
	}
	options(0)
	send("at once")
	if c := chat(t, e, person); len(c.Scheduled) != 0 {
		t.Errorf("scheduled = %v", c.Scheduled)
	}
	options(60)
	send("later")
	if c := chat(t, e, person); len(c.Scheduled) != 1 {
		t.Errorf("scheduled = %v", c.Scheduled)
	}
}

func TestFailedNetworkOfAChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	carol := e.Receive("slack", "U1", "Carol", "hi")
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", SendError: "offline"}))(t)
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "late"}))(t)
	e.Eventually("failure", func() bool { return chatOf(t, e, "Sam").Failed })
	e.Receive("whatsapp", "+33600000001", "Sam R", "are you there?")
	if c := chatOf(t, e, "Sam"); c.FailedNetwork != "sms" || c.LastNetwork != "whatsapp" {
		t.Errorf("failed on %q, last message on %q", c.FailedNetwork, c.LastNetwork)
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms"}))(t)
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "on time"}))(t)
	e.Eventually("the later message", func() bool { return slices.Contains(e.Sent(), "sms:on time") })
	if c := chatOf(t, e, "Sam"); c.FailedNetwork != "sms" {
		t.Error("a later message left, and the chat does not tell the failed one any more")
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", SendError: "offline"}))(t)

	members := []*v1.TeamMemberInput{{PersonId: sam, Network: "sms"}, {PersonId: carol, Network: "slack"}}
	team := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Trip", Members: members, AcceptRelay: true}))(t).Team.Id
	send := func(text string) {
		Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: text}))(t)
		e.Eventually("the end of the deliveries", func() bool {
			all := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team}))(t).Messages
			return !slices.ContainsFunc(all[len(all)-1].Deliveries, func(d *v1.Delivery) bool {
				return d.Status != v1.DeliveryStatus_DELIVERY_STATUS_SENT && d.Status != v1.DeliveryStatus_DELIVERY_STATUS_FAILED
			})
		})
	}
	send("only Carol gets this")
	if c := chatOf(t, e, "Trip"); c.Failed || c.FailedNetwork != "" {
		t.Errorf("one person of the team missed a message, and the chat failed on %q", c.FailedNetwork)
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "slack", SendError: "offline"}))(t)
	send("nobody gets this")
	if c := chatOf(t, e, "Trip"); !c.Failed || c.FailedNetwork == "" {
		t.Error("nobody got the message, and the chat does not tell it")
	}
}

func TestFailedNetworkIsTheNewestOfTheGroups(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	groups := map[string]string{}
	for network, addresses := range map[string][]string{"slack": {"U0CAROL", "U0ERIN"}, "telegram": {"@carol", "@erin"}} {
		members := []*v1.FakeContact{{Address: addresses[0], Name: "Carol"}, {Address: addresses[1], Name: "Erin"}}
		id := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: network, Title: network, Members: members}))(t).GroupId
		for _, m := range members {
			receive(t, e, &v1.ReceiveRequest{Network: network, FromAddress: m.Address, FromName: m.Name, GroupId: id, Body: "hi from " + m.Address})
		}
		for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
			if c.Title == network {
				groups[network] = c.GetTeamId()
			}
		}
		Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: network, SendError: "offline"}))(t)
	}
	mergeByName(t, e, "Carol")
	mergeByName(t, e, "Erin")
	for _, network := range []string{"slack", "telegram", "slack"} {
		Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: groups[network], Body: "by " + network}))(t)
		e.Eventually("the failure on "+network, func() bool {
			for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
				if len(c.Networks) == 2 && c.GetTeamId() != "" {
					return c.FailedNetwork == network
				}
			}
			return false
		})
	}
}

// mergeByName makes one person of the two people with this name.
func mergeByName(t *testing.T, e *Env, name string) {
	t.Helper()
	var ids []string
	if err := e.Pool.QueryRow(t.Context(), "SELECT array_agg(id) FROM person WHERE name = $1", name).Scan(&ids); err != nil || len(ids) != 2 {
		t.Fatalf("persons = %v, %v", ids, err)
	}
	Must(e.MergePersons(t.Context(), &v1.MergePersonsRequest{KeepPersonId: ids[0], MergePersonId: ids[1]}))(t)
}

func TestSendByADifferentNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "offline"}))(t)
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "whatsapp", Body: "late"}))(t)
	e.Eventually("failure", func() bool {
		return last(t, e, sam).Deliveries[0].Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED
	})
	d := last(t, e, sam).Deliveries[0].Id
	_, err := e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: d})
	wantCode(t, err, connect.CodeInvalidArgument)
	Must(e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: d, Network: "sms"}))(t)
	e.Eventually("sent", func() bool { return slices.Equal(e.Sent(), []string{"sms:late"}) })
	if m := chat(t, e, sam).Messages; len(m) != 3 || m[2].Network != "sms" {
		t.Errorf("messages = %v", m)
	}
	if chatOf(t, e, "Sam").Failed {
		t.Error("the chat still shows a failed message")
	}
	if _, err = e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: d, Network: "sms"}); err == nil {
		t.Error("a second copy was accepted")
	}
}

func TestForward(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	in := carol("The plan")
	in.Files = []*v1.FakeFile{{Name: "plan.pdf", MediaType: "application/pdf", Data: []byte("p")}}
	id, _ := receive(t, e, in)
	receive(t, e, alice("a"))
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	person := personOf(t, e, "Alice")
	// SMS cannot carry the file, so nothing leaves.
	_, err := e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: id, Targets: []*v1.ForwardTarget{{PersonId: person, Network: "whatsapp"}, {PersonId: bob, Network: "sms"}}})
	wantCode(t, err, connect.CodeFailedPrecondition)
	r := &v1.ForwardMessageRequest{MessageId: id, Targets: []*v1.ForwardTarget{{PersonId: person, Network: "whatsapp"}}, SayAuthor: true, Comment: "see this", ClientId: "f1"}
	Must(e.ForwardMessage(ctx, r))(t)
	Must(e.ForwardMessage(ctx, r))(t)
	e.Eventually("forwarded", func() bool { return len(e.Sent()) >= 2 })
	time.Sleep(200 * time.Millisecond)
	s := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages
	if len(s) != 2 || !strings.Contains(s[0].Body, "Carol") || !strings.Contains(s[0].Body, "The plan") || len(s[0].FileNames) != 1 || s[1].Body != "see this" {
		t.Errorf("sent = %v", s)
	}
	if m := chat(t, e, person).Messages; m[1].ForwardedFrom != "Carol" || m[1].Body != "The plan" {
		t.Errorf("message = %v", m[1])
	}
}

func TestForwardLeavesFromTheSelectedAccount(t *testing.T) {
	t.Parallel()
	e, ctx := startMail(t), t.Context()
	Must(e.Fake.AddAccount(ctx, &v1.AddAccountRequest{Network: "email", Address: "me@studio.example"}))(t)
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "To the first account"}, ines)
	person := personOf(t, e, ines.Name)
	before := chat(t, e, person)
	first := before.DefaultAccounts["email"]
	Must(e.Fake.Receive(ctx, &v1.ReceiveRequest{Network: "email:me@studio.example", FromAddress: ines.Address, FromName: ines.Name, Body: "To the second account"}))(t)
	e.Eventually("the usual account changes", func() bool { return chat(t, e, person).DefaultAccounts["email"] != first })
	r := &v1.ForwardMessageRequest{MessageId: before.Messages[0].Id, Comment: "see this", Targets: []*v1.ForwardTarget{{PersonId: person, Network: "email", AccountId: first}}}
	Must(e.ForwardMessage(ctx, r))(t)
	lastSent(t, e, 2)
	for _, s := range Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages {
		if s.Network != northlight {
			t.Errorf("%q left from %s", s.Body, s.Network)
		}
	}
}

func TestForwardOfManyMessages(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	first, _ := receive(t, e, carol("The plan"))
	second, _ := receive(t, e, carol("The price"))
	receive(t, e, alice("a"))
	r := &v1.ForwardMessageRequest{
		MessageId: first, MoreMessageIds: []string{second}, Targets: []*v1.ForwardTarget{{PersonId: personOf(t, e, "Alice"), Network: "whatsapp"}},
		SayAuthor: true, Comment: "see this", ClientId: "f1",
	}
	Must(e.ForwardMessage(ctx, r))(t)
	Must(e.ForwardMessage(ctx, r))(t)
	e.Eventually("forwarded", func() bool { return len(e.Sent()) >= 3 })
	time.Sleep(200 * time.Millisecond)
	s := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages
	if len(s) != 3 || !strings.Contains(s[0].Body, "The plan") || !strings.Contains(s[1].Body, "The price") || s[2].Body != "see this" {
		t.Errorf("sent = %v", s)
	}
}

func TestPinnedMessages(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	first, _ := receive(t, e, carol("one"))
	second, _ := receive(t, e, carol("two"))
	person := personOf(t, e, "Carol")
	pin := func(id string, on bool) { Must(e.PinMessage(ctx, &v1.PinMessageRequest{MessageId: id, Pinned: on}))(t) }
	pinned := func(networks ...string) string {
		return bodies(Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person, Networks: networks}))(t).Pinned)
	}
	pin(first, true)
	pin(second, true)
	pin(first, true)
	// The last pin is first, a second pin changes nothing, and a filter neither.
	if got := pinned("sms"); got != "two|one" {
		t.Errorf("pinned = %s", got)
	}
	if m := chat(t, e, person).Messages; !m[0].Pinned || !m[1].Pinned {
		t.Errorf("messages = %v", m)
	}
	pin(second, false)
	if got := pinned(); got != "one" {
		t.Errorf("pinned = %s", got)
	}
	team, _, _ := relayTeam(t, e)
	id := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "at eight"}))(t).MessageId
	pin(id, true)
	if got := bodies(Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: team.Id}))(t).Pinned); got != "at eight" {
		t.Errorf("pinned in the team = %s", got)
	}
}

func TestMarkUnread(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, carol("one"))
	second, _ := receive(t, e, carol("two"))
	third, _ := receive(t, e, carol("three"))
	person := personOf(t, e, "Carol")
	read := func(last string) {
		Must(e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: person}, LastMessageId: last}))(t)
	}
	read(third)
	Must(e.MarkUnread(ctx, &v1.MarkUnreadRequest{MessageId: second}))(t)
	if m := chat(t, e, person).Messages; m[0].Unread || !m[1].Unread || !m[2].Unread || chatOf(t, e, "Carol").Unread != 2 {
		t.Errorf("messages = %v", m)
	}
	read(third)
	own := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "mine"}))(t).MessageId
	markOwn := func() int32 {
		Must(e.MarkUnread(ctx, &v1.MarkUnreadRequest{MessageId: own}))(t)
		return chatOf(t, e, "Carol").Unread
	}
	if n := markOwn(); n != 0 {
		t.Errorf("%d unread after an own message with no answer", n)
	}
	answer, _ := receive(t, e, carol("four"))
	read(answer)
	if n := markOwn(); n != 1 {
		t.Errorf("%d unread, want only the answer to the own message", n)
	}
	read(answer)
	Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: own, ForEveryone: true}))(t)
	_, err := e.MarkUnread(ctx, &v1.MarkUnreadRequest{MessageId: own})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// A reply makes only its thread unread.
	root, at := receive(t, e, carol("Which date?"))
	in := carol("Monday")
	in.ReplyTo = at.ExternalId
	reply, _ := receive(t, e, in)
	read(root)
	Must(e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_ThreadId{ThreadId: root}, LastMessageId: reply}))(t)
	Must(e.MarkUnread(ctx, &v1.MarkUnreadRequest{MessageId: reply}))(t)
	m := chat(t, e, person).Messages
	if last := m[len(m)-1]; last.Unread || last.Thread.Unread != 1 {
		t.Errorf("last message = %v", last)
	}
}

func TestRelayCarriesFilesAndReplies(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, _, _ := relayTeam(t, e)
	groups := map[string]string{}
	for _, s := range Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages {
		groups[s.Network] = s.ConversationId
	}
	in := carol("which seat?")
	in.GroupId = groups["slack"]
	in.Files = []*v1.FakeFile{{Name: "map.png", MediaType: "image/png", Data: []byte("m")}}
	root, _ := receive(t, e, in)
	sent := func() map[string]*v1.SentMessage {
		out := map[string]*v1.SentMessage{}
		for _, s := range Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages[3:] {
			out[s.Network] = s
		}
		return out
	}
	e.Eventually("relay", func() bool { return len(sent()) == 2 })
	if s := sent(); !slices.Equal(s["whatsapp"].FileNames, []string{"map.png"}) || len(s["sms"].FileNames) != 0 || !strings.Contains(s["sms"].Body, "map.png") {
		t.Errorf("relay = %v", s)
	}
	question := sent()["whatsapp"].ExternalId
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "Window", ReplyTo: root}))(t)
	e.Eventually("answer", func() bool {
		s := sent()
		return strings.Contains(s["whatsapp"].Body, "Window") && strings.Contains(s["slack"].GetBody(), "Window") && strings.Contains(s["sms"].Body, "Window")
	})
	if s := sent(); s["whatsapp"].ReplyTo != question || s["slack"].ReplyTo == "" {
		t.Errorf("answers = %v", s)
	}
	thread := Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: root}))(t)
	if len(thread.Messages) != 2 || thread.GetTeamId() == "" {
		t.Errorf("thread = %v", thread)
	}
}

func TestSectionsAndOptions(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, carol("c"))
	receive(t, e, alice("a"))
	save := func(s *v1.Section) *v1.Section {
		return Must(e.SaveSection(ctx, &v1.SaveSectionRequest{Section: s}))(t).Section
	}
	work := save(&v1.Section{Name: "Work", Emoji: "💼", Networks: []string{"slack"}})
	friends := save(&v1.Section{Name: "Friends"})
	if c := chatOf(t, e, "Carol"); c.SectionId != work.Id || chatOf(t, e, "Alice").SectionId != "" {
		t.Errorf("Carol = %v", c)
	}
	person := personOf(t, e, "Carol")
	target := &v1.SetChatSectionRequest_PersonId{PersonId: person}
	Must(e.SetChatSection(ctx, &v1.SetChatSectionRequest{Target: target, SectionId: friends.Id}))(t)
	if c := chatOf(t, e, "Carol"); c.SectionId != friends.Id || !c.SectionByHand {
		t.Error("the chat did not move")
	}
	Must(e.SetChatSection(ctx, &v1.SetChatSectionRequest{Target: target}))(t)
	if chatOf(t, e, "Carol").SectionId != "" {
		t.Error("the chat did not leave the section")
	}
	Must(e.OrderSections(ctx, &v1.OrderSectionsRequest{SectionIds: []string{friends.Id, work.Id}}))(t)
	Must(e.SetChatSection(ctx, &v1.SetChatSectionRequest{Target: target, Automatic: true}))(t)
	if chatOf(t, e, "Carol").SectionId != work.Id {
		t.Error("the rule of the section does not apply")
	}
	pinnedAt := func(want int32, ids ...string) {
		t.Helper()
		if len(ids) > 0 {
			Must(e.OrderSections(ctx, &v1.OrderSectionsRequest{SectionIds: ids}))(t)
		}
		if got := Must(e.ListSections(ctx, &v1.ListSectionsRequest{}))(t).PinnedAt; got != want {
			t.Errorf("the pinned chats are at %d, want %d", got, want)
		}
	}
	pinnedAt(0)
	pinnedAt(1, friends.Id, "pinned", work.Id)
	pinnedAt(2, friends.Id, work.Id, "pinned")
	late := save(&v1.Section{Name: "Late"})
	pinnedAt(2) // A new section goes to the end.
	changeSettings(t, e, func(s *v1.Settings) {
		s.SectionOrders = map[string]v1.ChatOrder{late.Id: v1.ChatOrder_CHAT_ORDER_NAME, friends.Id: v1.ChatOrder_CHAT_ORDER_UNREAD}
		s.EmptySections = []string{late.Id, friends.Id}
	})
	Must(e.DeleteSection(ctx, &v1.DeleteSectionRequest{SectionId: late.Id}))(t)
	Must(e.DeleteSection(ctx, &v1.DeleteSectionRequest{SectionId: work.Id}))(t)
	left := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	if !slices.Equal(left.EmptySections, []string{friends.Id}) {
		t.Errorf("the empty sections after a deletion = %v", left.EmptySections)
	}
	if orders := left.SectionOrders; len(orders) != 1 || orders[friends.Id] != v1.ChatOrder_CHAT_ORDER_UNREAD {
		t.Errorf("the orders after a deletion = %v", orders)
	}
	pinnedAt(1)
	list := Must(e.ListSections(ctx, &v1.ListSectionsRequest{}))(t).Sections
	if len(list) != 1 || chatOf(t, e, "Carol").SectionId != "" {
		t.Errorf("sections = %v", list)
	}
	_, err := e.SaveSection(ctx, &v1.SaveSectionRequest{Section: &v1.Section{Name: " "}})
	wantCode(t, err, connect.CodeInvalidArgument)

	sam := mergedFriend(t, e)
	options := func(o *v1.ChatOptions) error {
		_, err := e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: sam}, Options: o})
		return err
	}
	if err := options(&v1.ChatOptions{ReplyBy: "sms"}); err != nil {
		t.Fatal(err)
	}
	if c := chat(t, e, sam); c.DefaultNetwork != "sms" || c.Options.ReplyBy != "sms" {
		t.Errorf("default = %s, options = %v", c.DefaultNetwork, c.Options)
	}
	if c := chat(t, e, sam, "whatsapp"); c.DefaultNetwork != "whatsapp" {
		t.Errorf("the filter must win, default = %s", c.DefaultNetwork)
	}
	if err := options(&v1.ChatOptions{ReplyBy: "fax"}); err == nil {
		t.Error("an unknown network was accepted")
	}
}

func TestQuietSection(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	next := notifications(t, e)
	receive(t, e, alice("first"))
	for len(next()) == 0 { // It can arrive late, and is not a part of this test.
	}
	Must(e.SaveSection(ctx, &v1.SaveSectionRequest{Section: &v1.Section{Name: "Work", Networks: []string{"whatsapp"}, Quiet: true}}))(t)
	// The section is silent at night, so find a time zone for each case.
	at := func(hour int) {
		t.Helper()
		offset := (time.Now().UTC().Hour() - hour + 24) % 24
		if offset > 12 {
			offset -= 24
		}
		changeSettings(t, e, func(s *v1.Settings) { s.TimeZone = fmt.Sprintf("Etc/GMT%+d", offset) })
	}
	at(2)
	receive(t, e, alice("at night"))
	if n := next(); len(n) != 0 {
		t.Errorf("a quiet section sent %v", n)
	}
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000009", FromName: "Zoe", Body: "at night"})
	if n := next(1); len(n) != 1 {
		t.Errorf("a chat of no section sent %v", n)
	}
	// The pinned chats have the same silence.
	pin := func(pinned bool) {
		Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Zoe")}, Flags: &v1.ChatFlags{Pinned: pinned}}))(t)
	}
	pin(true)
	for _, quiet := range []bool{false, true} {
		changeSettings(t, e, func(s *v1.Settings) { s.QuietPinned = quiet })
		receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000009", FromName: "Zoe", Body: "at night"})
		if n := next(); (len(n) == 0) != quiet {
			t.Errorf("a pinned chat with quiet = %v sent %v", quiet, n)
		}
	}
	pin(false)
	changeSettings(t, e, func(s *v1.Settings) {
		s.Notifications = &v1.NotificationSettings{Ways: map[string]*v1.NotifyWay{"team": {Banner: true}}}
	})
	group := func(network, address string) *v1.ReceiveRequest {
		id := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: network, Title: "Trip " + network, Members: []*v1.FakeContact{{Address: address, Name: "Zoe"}}}))(t).GroupId
		return &v1.ReceiveRequest{Network: network, FromAddress: address, FromName: "Zoe", Body: "in the team", GroupId: id}
	}
	receive(t, e, group("whatsapp", "+33600000009"))
	if n := next(); len(n) != 0 {
		t.Errorf("a team of a quiet section sent %v", n)
	}
	receive(t, e, group("slack", "U0ZOE"))
	if n := next(1); len(n) != 1 {
		t.Errorf("a team of no section sent %v", n)
	}
}

func TestHiddenChatIsClosedInEachMethod(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	first := alice("secret")
	first.Files = []*v1.FakeFile{{Name: "a.txt", MediaType: "text/plain", Data: []byte("a")}}
	id, _ := receive(t, e, first)
	person := personOf(t, e, "Alice")
	file := last(t, e, person).Attachments[0].Id
	receive(t, e, carol("c"))
	other := personOf(t, e, "Carol")
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	secret := Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("Alice", ""), PersonId: person}))(t).Contact.Id
	team, hiddenTeam := groupOf(t, e, "Office", "U0CAROL"), groupOf(t, e, "Party", "U0CAROL", "U0ERIN")
	flow := workflow(person, false, "hi")
	flow.Network = "whatsapp"
	run := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: flow}))(t).Workflow.Id}))(t).Run.Id
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "no signal", NotSent: true}))(t)
	failed := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice I am late"})
	sendBatch(t, e, failed)
	e.Eventually("a failed message", func() bool {
		return batchOn(t, e, "whatsapp").Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED
	})
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp"}))(t)
	batch := askFor(t, e, &v1.AskAssistantRequest{Body: "Tell Alice I am late"})
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_TeamId{TeamId: hiddenTeam}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	for name, call := range map[string]func() error{
		"ListContacts": func() error {
			_, err := e.ListContacts(ctx, &v1.ListContactsRequest{PersonId: person})
			return err
		},
		"SaveContact": func() error {
			_, err := e.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("Al", ""), PersonId: person})
			return err
		},
		"SaveContact with its ID": func() error {
			_, err := e.SaveContact(ctx, &v1.SaveContactRequest{Contact: &v1.Contact{Id: secret, FirstName: "Al"}})
			return err
		},
		"ListPhotoChoices": func() error {
			_, err := e.ListPhotoChoices(ctx, &v1.ListPhotoChoicesRequest{PersonId: person})
			return err
		},
		"SetPhoto": func() error {
			_, err := e.SetPhoto(ctx, &v1.SetPhotoRequest{PersonId: person, Photo: &v1.SetPhotoRequest_Initials{Initials: true}})
			return err
		},
		"DeleteContact": func() error { _, err := e.DeleteContact(ctx, &v1.DeleteContactRequest{ContactId: secret}); return err },
		"FollowThread": func() error {
			_, err := e.FollowThread(ctx, &v1.FollowThreadRequest{MessageId: id, Follow: true})
			return err
		},
		"GetThread": func() error { _, err := e.GetThread(ctx, &v1.GetThreadRequest{MessageId: id}); return err },
		"StartCall": func() error {
			_, err := e.StartCall(ctx, &v1.StartCallRequest{PersonId: person, Network: "whatsapp"})
			return err
		},
		"ListMergeSuggestions": func() error {
			_, err := e.ListMergeSuggestions(ctx, &v1.ListMergeSuggestionsRequest{PersonId: person})
			return err
		},
		"PreviewMerge": func() error {
			_, err := e.PreviewMerge(ctx, &v1.PreviewMergeRequest{KeepPersonId: other, PersonIds: []string{person}})
			return err
		},
		"SplitPerson": func() error { _, err := e.SplitPerson(ctx, &v1.SplitPersonRequest{PersonId: person}); return err },
		"ChangeTeam": func() error {
			_, err := e.ChangeTeam(ctx, &v1.ChangeTeamRequest{TeamId: hiddenTeam, Change: &v1.ChangeTeamRequest_Leave{Leave: true}})
			return err
		},
		"ChangeTeam with the person": func() error {
			_, err := e.ChangeTeam(ctx, &v1.ChangeTeamRequest{TeamId: team, Change: &v1.ChangeTeamRequest_Add{Add: &v1.TeamMemberInput{PersonId: person}}})
			return err
		},
		"SetReaction": func() error {
			_, err := e.SetReaction(ctx, &v1.SetReactionRequest{MessageId: id, Emoji: "👍"})
			return err
		},
		"AnswerCard": func() error {
			_, err := e.AnswerCard(ctx, &v1.AnswerCardRequest{MessageId: id})
			return err
		},
		"TakeDraft": func() error {
			_, err := e.TakeDraft(ctx, &v1.TakeDraftRequest{Target: &v1.TakeDraftRequest_PersonId{PersonId: person}})
			return err
		},
		"MarkRead": func() error {
			_, err := e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: person}, LastMessageId: id})
			return err
		},
		"MarkRead of a thread": func() error {
			_, err := e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_ThreadId{ThreadId: id}, LastMessageId: id})
			return err
		},
		"ForwardMessage from": func() error {
			_, err := e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: id, Targets: []*v1.ForwardTarget{{PersonId: other, Network: "slack"}}})
			return err
		},
		"LoadOlderMessages": func() error {
			_, err := e.LoadOlderMessages(ctx, &v1.LoadOlderMessagesRequest{PersonId: person})
			return err
		},
		"DraftReply": func() error {
			_, err := e.DraftReply(ctx, &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: person}, Network: "whatsapp"})
			return err
		},
		"AskAboutFile": func() error {
			_, err := e.AskAboutFile(ctx, &v1.AskAboutFileRequest{Files: []*v1.FileToRead{{FileId: file}}, Question: "What is it?"})
			return err
		},
		"ListFiles": func() error { _, err := e.ListFiles(ctx, &v1.ListFilesRequest{PersonId: person}); return err },
		"ListFiles of a team": func() error {
			_, err := e.ListFiles(ctx, &v1.ListFilesRequest{TeamId: hiddenTeam})
			return err
		},
		"GetChatFacts": func() error {
			_, err := e.GetChatFacts(ctx, &v1.GetChatFactsRequest{PersonId: person})
			return err
		},
		"GetChatFacts of a team": func() error {
			_, err := e.GetChatFacts(ctx, &v1.GetChatFactsRequest{TeamId: hiddenTeam})
			return err
		},
		"ListThreads of the chat": func() error {
			_, err := e.ListThreads(ctx, &v1.ListThreadsRequest{PersonId: person})
			return err
		},
		"SearchMessages in the chat": func() error {
			_, err := e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: "hi", TeamId: hiddenTeam})
			return err
		},
		"ListTestMessages": func() error {
			_, err := e.ListTestMessages(ctx, &v1.ListTestMessagesRequest{Workflow: workflow(person, false, "hi")})
			return err
		},
		"TestWorkflow": func() error {
			_, err := e.TestWorkflow(ctx, &v1.TestWorkflowRequest{Workflow: workflow(person, false, "hi"), MessageId: id})
			return err
		},
		"DraftWorkflow": func() error {
			_, err := e.DraftWorkflow(ctx, &v1.DraftWorkflowRequest{Workflow: workflow(person, false, "hi"), Talk: []*v1.AssistantMessage{{FromMe: true, Body: "hi"}}})
			return err
		},
		"StopRun":  func() error { _, err := e.StopRun(ctx, &v1.StopRunRequest{RunId: run}); return err },
		"RetryRun": func() error { _, err := e.RetryRun(ctx, &v1.RetryRunRequest{RunId: run}); return err },
		"GetStorage of the chat": func() error {
			_, err := e.GetStorage(ctx, &v1.GetStorageRequest{Check: &v1.KeepRule{PersonId: person}})
			return err
		},
		"SetChatOptions": func() error {
			_, err := e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: &v1.ChatOptions{}})
			return err
		},
		"SetChatSection": func() error {
			_, err := e.SetChatSection(ctx, &v1.SetChatSectionRequest{Target: &v1.SetChatSectionRequest_PersonId{PersonId: person}})
			return err
		},
		"DecideBatch": func() error { _, err := e.DecideBatch(ctx, decision(batch)); return err },
		"RetryBatchMessage": func() error {
			_, err := e.RetryBatchMessage(ctx, retryOf(failed, failed.Batch.Messages[0]))
			return err
		},
		"SetReminder": func() error {
			_, err := e.SetReminder(ctx, &v1.SetReminderRequest{MessageId: id})
			return err
		},
		"GetMention": func() error {
			_, err := e.GetMention(ctx, &v1.GetMentionRequest{MessageId: id})
			return err
		},
		"ListReceipts": func() error {
			_, err := e.ListReceipts(ctx, &v1.ListReceiptsRequest{MessageId: id})
			return err
		},
		"PinMessage": func() error {
			_, err := e.PinMessage(ctx, &v1.PinMessageRequest{MessageId: id, Pinned: true})
			return err
		},
		"StarMessage": func() error {
			_, err := e.StarMessage(ctx, &v1.StarMessageRequest{MessageId: id, Starred: true})
			return err
		},
		"EditMessage": func() error {
			_, err := e.EditMessage(ctx, &v1.EditMessageRequest{MessageId: id, Body: "x"})
			return err
		},
		"DropWaiting": func() error {
			_, err := e.DropWaiting(ctx, &v1.DropWaitingRequest{MessageId: id})
			return err
		},
		"DeleteMessage": func() error {
			_, err := e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: id})
			return err
		},
		"UndoDelete": func() error {
			_, err := e.UndoDelete(ctx, &v1.UndoDeleteRequest{MessageId: id})
			return err
		},
		"MarkChatsRead": func() error {
			_, err := e.MarkChatsRead(ctx, &v1.MarkChatsReadRequest{PersonIds: []string{person}, Until: timestamppb.Now()})
			return err
		},
		"MarkChatsRead of a team": func() error {
			_, err := e.MarkChatsRead(ctx, &v1.MarkChatsReadRequest{TeamIds: []string{hiddenTeam}, Until: timestamppb.Now()})
			return err
		},
		"MarkUnread": func() error {
			_, err := e.MarkUnread(ctx, &v1.MarkUnreadRequest{MessageId: id})
			return err
		},
		"TranslateMessage": func() error {
			_, err := e.TranslateMessage(ctx, &v1.TranslateMessageRequest{MessageId: id})
			return err
		},
		"SetTimer": func() error {
			_, err := e.SetTimer(ctx, &v1.SetTimerRequest{PersonId: person, Network: "whatsapp", Seconds: 86400})
			return err
		},
		"SetBlocked": func() error {
			_, err := e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "whatsapp", Address: "+33600000002", Blocked: true})
			return err
		},
		"GetPresence": func() error {
			_, err := e.GetPresence(ctx, &v1.GetPresenceRequest{PersonId: person})
			return err
		},
		"SetTyping": func() error {
			_, err := e.SetTyping(ctx, &v1.SetTypingRequest{PersonId: person, Network: "whatsapp"})
			return err
		},
		"GetLinkPreview": func() error {
			_, err := e.GetLinkPreview(ctx, &v1.GetLinkPreviewRequest{MessageId: id})
			return err
		},
		"SetMessageTopic": func() error {
			_, err := e.SetMessageTopic(ctx, &v1.SetMessageTopicRequest{MessageId: id})
			return err
		},
		"ListPersonTopics": func() error {
			_, err := e.ListPersonTopics(ctx, &v1.ListPersonTopicsRequest{PersonId: person})
			return err
		},
		"SortTopics": func() error {
			_, err := e.SortTopics(ctx, &v1.SortTopicsRequest{PersonId: person})
			return err
		},
		"MergeTopics": func() error {
			_, err := e.MergeTopics(ctx, &v1.MergeTopicsRequest{PersonId: person, TopicId: "x"})
			return err
		},
	} {
		if err := call(); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if len(e.Sent()) != 0 {
		t.Errorf("sent %v", e.Sent())
	}
}

func TestLook(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, carol("c"))
	person := personOf(t, e, "Carol")
	picture := strings.Repeat("0a", 16)
	options := func(o *v1.ChatOptions) error {
		_, err := e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: o})
		return err
	}
	if err := options(&v1.ChatOptions{Font: "Lora", Background: &v1.Background{PictureId: picture, Fade: 50}}); err != nil {
		t.Fatal(err)
	}
	if o := chatOf(t, e, "Carol").Options; o.Font != "Lora" || o.Background.PictureId != picture || o.Background.Fade != 50 {
		t.Errorf("options = %v", o)
	}
	for name, o := range map[string]*v1.ChatOptions{
		"font":    {Font: "a\"; color: red"},
		"files":   {SaveFiles: 99},
		"fade":    {Background: &v1.Background{PictureId: picture, Fade: 100}},
		"picture": {Background: &v1.Background{PictureId: "../../etc"}},
	} {
		if options(o) == nil {
			t.Errorf("%s: a wrong value was accepted", name)
		}
	}
	settings := func(change func(*v1.Settings)) error {
		s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
		change(s)
		_, err := e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s})
		return err
	}
	if err := settings(func(s *v1.Settings) {
		s.MessageFont, s.Colors, s.Background = "JetBrains Mono", &v1.Colors{MyMessages: "#0b5C8A"}, &v1.Background{PictureId: picture}
	}); err != nil {
		t.Fatal(err)
	}
	if err := settings(func(s *v1.Settings) { s.Colors = &v1.Colors{List: "red; } body {"} }); err == nil {
		t.Error("a text that is not a color was accepted")
	}
	if err := settings(func(s *v1.Settings) { s.Background = &v1.Background{PictureId: "x"} }); err == nil {
		t.Error("a background with a wrong ID was accepted")
	}
}

func TestTheUpdateKeepsTheSetOfColors(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	ocean := v1.Colors{Background: "#F5FAFD", List: "#E6F1F8", Text: "#0F2B3D", MyMessages: "#0B5C8A", Highlight: "#FFC94D"}
	changed := v1.Colors{Background: "#F5FAFD", List: "#E6F1F8", Text: "#000000", MyMessages: "#0B5C8A", Highlight: "#FFC94D"}
	oceanTo := func(highlight string) *v1.Colors {
		return &v1.Colors{Background: ocean.Background, List: ocean.List, Text: ocean.Text, MyMessages: ocean.MyMessages, Highlight: highlight}
	}
	for _, c := range []struct {
		name   string
		before *v1.Colors
		set    v1.ColorSet
		after  *v1.Colors
	}{
		{"a set", &ocean, v1.ColorSet_COLOR_SET_OCEAN, nil},
		{"a set with the blue destination", oceanTo("#8EC5FF"), v1.ColorSet_COLOR_SET_OCEAN, &v1.Colors{Highlight: "#8FC7FF"}},
		{"a set with the white destination", oceanTo("#FFFFFF"), v1.ColorSet_COLOR_SET_OCEAN, &v1.Colors{Highlight: "#FFFFFF"}},
		{"a set with the first destination", oceanTo(""), v1.ColorSet_COLOR_SET_OCEAN, nil},
		{"own colors", &changed, v1.ColorSet_COLOR_SET_UNSPECIFIED, &changed},
		{"the blue destination", &v1.Colors{Highlight: "#8EC5FF"}, v1.ColorSet_COLOR_SET_UNSPECIFIED, &v1.Colors{Highlight: "#8FC7FF"}},
		{"no colors", nil, v1.ColorSet_COLOR_SET_UNSPECIFIED, nil},
	} {
		s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
		s.Colors, s.ColorSet = c.before, v1.ColorSet_COLOR_SET_UNSPECIFIED
		Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s}))(t)
		migrateAgain(t, e, "color_sets")
		s = Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
		if s.ColorSet != c.set || !proto.Equal(s.Colors, c.after) {
			t.Errorf("%s: %v %v", c.name, s.ColorSet, s.Colors)
		}
	}
}

func TestPicturesPassBetweenDevices(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	id := strings.Repeat("0a", 16)
	png := []byte("\x89PNG\r\n\x1a\n picture")
	got := make(chan []byte, 2)
	ask := func() {
		r, err := e.GetPicture(ctx, &v1.GetPictureRequest{PictureId: id})
		if err != nil {
			t.Error(err)
			got <- nil
			return
		}
		got <- r.Data
	}
	give := func(id string, data []byte) error {
		_, err := e.GivePicture(ctx, &v1.GivePictureRequest{PictureId: id, Data: data})
		return err
	}
	// wants waits until a device hears that a different device wants the picture.
	wants := func() {
		t.Helper()
		listen, stop := context.WithTimeout(ctx, 10*time.Second)
		defer stop()
		stream := Must(e.Subscribe(listen, &v1.SubscribeRequest{}))(t)
		for stream.Receive() {
			if stream.Msg().PictureWanted == id {
				return
			}
		}
		t.Fatal("no device heard the question")
	}
	go ask()
	go ask()
	wants() // This device comes after the question.
	if err := give(strings.Repeat("0b", 16), png); err != nil {
		t.Error(err)
	}
	if err := give(id, []byte("<script>")); err == nil {
		t.Error("a page passed as a picture")
	}
	if err := give(id, append(png, make([]byte, 8<<20)...)); err == nil {
		t.Error("a very large picture passed")
	}
	for received := 0; received < 2; {
		if err := give(id, png); err != nil {
			t.Fatal(err)
		}
		select {
		case data := <-got:
			if string(data) != string(png) {
				t.Errorf("picture = %q", data)
			}
			received++
		case <-time.After(20 * time.Millisecond):
		}
	}
	if _, err := e.GetPicture(ctx, &v1.GetPictureRequest{PictureId: "x"}); err == nil {
		t.Error("a wrong ID was accepted")
	}
	var stored int
	if err := e.Pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM blob) + (SELECT count(*) FROM attachment)").Scan(&stored); err != nil || stored != 0 {
		t.Errorf("the hub stored %d files, %v", stored, err)
	}
}
