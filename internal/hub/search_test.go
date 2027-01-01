package hub_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestSearchCountsMessagesAndFiles(t *testing.T) {
	t.Parallel()
	e := Start(t)
	search := func(q string, limit int32) *v1.SearchMessagesResponse {
		t.Helper()
		return Must(e.SearchMessages(t.Context(), &v1.SearchMessagesRequest{Query: q, Limit: limit}))(t)
	}
	for i := range 3 {
		m := alice(fmt.Sprintf("floor %d", i))
		m.Files = []*v1.FakeFile{{Name: "Floor plan.pdf", MediaType: "application/pdf", Data: []byte("x")}, {Name: "other.txt", MediaType: "text/plain", Data: []byte("x")}}
		receive(t, e, m)
	}
	r := search("floor from:alice", 2)
	if len(r.Messages) != 2 || r.MessagesTotal != 3 || len(r.Files) != 2 || r.FilesTotal != 3 || r.Messages[0].Message.Body != "floor 2" || r.Files[0].Found.Message.Body != "floor 2" {
		t.Errorf("the page = %v", r)
	}
	if !slices.Equal(r.Words, []string{"floor"}) || r.Oldest != nil {
		t.Errorf("words %v, oldest %v", r.Words, r.Oldest)
	}
	for _, limit := range []int32{0, -1, 5000} {
		if r := search("floor", limit); len(r.Messages) != 3 || len(r.Files) != 3 {
			t.Errorf("limit %d: %d messages, %d files", limit, len(r.Messages), len(r.Files))
		}
	}
	// A recording has no name that the user knows.
	if n := count(t, e, "WITH x AS (UPDATE attachment SET voice = true WHERE name = 'other.txt' RETURNING 1) SELECT count(*) FROM x"); n != 3 {
		t.Fatalf("%d recordings", n)
	}
	if r := search("has:file", 0); r.FilesTotal != 3 || r.MessagesTotal != 3 {
		t.Errorf("%d files, %d messages", r.FilesTotal, r.MessagesTotal)
	}
	// A file for one time opens only in its chat.
	count(t, e, "WITH x AS (UPDATE attachment SET once = true RETURNING 1) SELECT count(*) FROM x")
	if r := search("has:file", 0); r.FilesTotal != 0 || r.MessagesTotal != 3 {
		t.Errorf("for one time: %d files, %d messages", r.FilesTotal, r.MessagesTotal)
	}
}

// The letters with accents are two characters on some networks.
func TestSearchIgnoresAccents(t *testing.T) {
	t.Parallel()
	e := Start(t)
	m := carol("Le déménagement est vendredi")
	m.FromName = "Inès"
	m.Files = []*v1.FakeFile{{Name: "Cafe\u0301.pdf", MediaType: "application/pdf", Data: []byte("x")}}
	receive(t, e, m)
	for q, want := range map[string]string{
		"demenagement": "1 0", "DÉMÉNAGEMENT": "1 0", "de\u0301me\u0301nagement": "1 0", "dé": "1 0", "café": "0 1", "cafe": "0 1",
		"from:ines": "1 1", "from:Inès": "1 1", "from:me": "0 0", "since:yesterday": "1 1", "since:2999-01-01": "0 0",
	} {
		r := Must(e.SearchMessages(t.Context(), &v1.SearchMessagesRequest{Query: q}))(t)
		if got := fmt.Sprint(r.MessagesTotal, r.FilesTotal); got != want {
			t.Errorf("%q found %s, want %s", q, got, want)
		}
	}
}

func TestSearchWithoutAResultTellsWhereItLooked(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	nothing := func() *v1.SearchMessagesResponse {
		t.Helper()
		r := Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: "zebra"}))(t)
		if r.MessagesTotal != 0 || r.FilesTotal != 0 {
			t.Fatalf("found %v", r)
		}
		return r
	}
	if r := nothing(); r.Oldest != nil || len(r.Importing) != 0 {
		t.Errorf("without a message: %v", r)
	}
	sam := e.Receive("sms", "+33600000001", "Sam", "new")
	receive(t, e, alice("newer"))
	older(t, e, "+33600000001", "old", 100)
	if r := nothing(); r.Oldest == nil || len(r.Importing) != 0 {
		t.Errorf("before the import: %v", r)
	}
	// An import is short here, so each try asks for a longer period.
	periods := []int32{5 * 365, 100 * 365}
	e.Eventually("the import", func() bool {
		if len(periods) > 0 {
			rules(ctx, t, e, "sms", &v1.NetworkRules{ImportDays: periods[0]})
			periods = periods[1:]
		}
		return slices.Equal(nothing().Importing, []string{"sms"})
	})
	// Without a connection, nothing comes in.
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", LinkError: "off"}))(t)
	e.Eventually("the end of the connection", func() bool { return len(nothing().Importing) == 0 })
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms"}))(t)
	e.Eventually("the old message", func() bool { return len(chat(t, e, sam).Messages) == 2 })
	e.Eventually("the end of the import", func() bool { return len(nothing().Importing) == 0 })
	if age := time.Since(nothing().Oldest.AsTime()).Hours() / 24; age < 99 || age > 101 {
		t.Errorf("the oldest message is %f days old", age)
	}
	// The first message of a closed hidden chat is not a hint.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: sam}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if at := nothing().Oldest.AsTime(); time.Since(at) > time.Hour {
		t.Errorf("the time of a hidden message shows: %v", at)
	}
}

func TestSearchNeverCountsAClosedHiddenChat(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	m := alice("the floor")
	m.Files = []*v1.FakeFile{{Name: "floor.pdf", MediaType: "application/pdf", Data: []byte("x")}}
	receive(t, e, m)
	receive(t, e, carol("another floor"))
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Alice")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	open := unlock(t, e)
	for _, q := range []string{"floor", "fl", "has:file", "since:today"} {
		r := Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: q}))(t)
		if r.FilesTotal != 0 || len(r.Files) != 0 || r.MessagesTotal > 1 || strings.Contains(r.String(), "Alice") {
			t.Errorf("%s: a closed chat shows: %v", q, r)
		}
		if r := Must(e.SearchMessages(open, &v1.SearchMessagesRequest{Query: q}))(t); r.FilesTotal != 1 {
			t.Errorf("%s: %d files while the chat is open", q, r.FilesTotal)
		}
	}
	setOptions(open, t, e, func(s *v1.Settings) { s.HiddenNotInSearch = true })
	if r := Must(e.SearchMessages(open, &v1.SearchMessagesRequest{Query: "floor"}))(t); r.FilesTotal != 0 || r.MessagesTotal != 1 {
		t.Errorf("with the option: %v", r)
	}
}

// The user looks for a person or a team, and finds what is in their chats.
func TestSearchFindsTheNamesOfAChat(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Studio", Members: []*v1.FakeContact{
		{Address: "U0CAROL", Name: "Carol"}, {Address: "U0DAN", Name: "Dan"},
	}}))(t).GroupId
	receive(t, e, carol("alone"))
	m := carol("in the team")
	m.GroupId = group
	receive(t, e, m)
	receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0DAN", GroupId: group, Body: "me too"})
	person := personOf(t, e, "Carol")
	left(t, e, Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "my answer"}))(t).MessageId)
	for q, want := range map[string]string{
		"carol":        "my answer|in the team|alone", // Also what the user wrote to her.
		"studio":       "me too|in the team",
		"carol studio": "in the team",
		"from:me caro": "my answer",
	} {
		var got []string
		for _, f := range Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: q}))(t).Messages {
			got = append(got, f.Message.Body)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q found %q, want %q", q, got, want)
		}
	}
	// In one chat, the name is in each message, so it finds nothing.
	for _, q := range []string{"carol", "ca"} {
		if r := Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: q, PersonId: person}))(t); r.MessagesTotal != 0 {
			t.Errorf("%q in one chat found %v", q, r.Messages)
		}
	}
}

func TestChatHasTheNumberOfItsMembers(t *testing.T) {
	t.Parallel()
	e := Start(t)
	m := carol("hello")
	m.GroupId = Must(e.Fake.CreateGroup(t.Context(), &v1.CreateGroupRequest{Network: "slack", Title: "Launch", Members: []*v1.FakeContact{
		{Address: "U0CAROL", Name: "Carol"}, {Address: "U0DAN", Name: "Dan"},
	}}))(t).GroupId
	receive(t, e, m)
	if n := chatOf(t, e, "Launch").Members; n != 2 {
		t.Errorf("%d members", n)
	}
}
