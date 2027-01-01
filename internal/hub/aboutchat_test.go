package hub_test

import (
	"slices"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// spacesOf returns for example "Work: slack".
func spacesOf(facts *v1.GetChatFactsResponse) []string {
	out := []string{}
	for _, s := range facts.Spaces {
		out = append(out, s.SpaceName+": "+s.Network)
	}
	return out
}

func TestFactsOfAPerson(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	facts := func() *v1.GetChatFactsResponse {
		return Must(e.GetChatFacts(ctx, &v1.GetChatFactsRequest{PersonId: sam}))(t)
	}
	before := facts()
	question, _ := receive(t, e, &v1.ReceiveRequest{
		Network: "whatsapp", FromAddress: "+33600000001", Body: "the plan",
		Files: []*v1.FakeFile{{Name: "a.pdf", MediaType: "application/pdf", Data: []byte("a")}},
	})
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "an answer", ReplyTo: question})
	receive(t, e, alice("not in this chat"))
	if _, err := e.Pool.Exec(ctx, "UPDATE message SET thread_id = $1 WHERE body = 'an answer'", question); err != nil {
		t.Fatal(err)
	}

	after := facts()
	if after.Messages != before.Messages+1 || after.Files != 1 || after.Threads != 1 {
		t.Errorf("before = %v, after = %v", before, after)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.RepliesInChat = true })
	if got := facts().Messages; got != before.Messages+2 {
		t.Errorf("messages with the replies = %d", got)
	}
	chat := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: sam}))(t)
	first := chat.Messages[0]
	if !after.FirstAt.AsTime().Equal(first.SentAt.AsTime()) || after.FirstNetwork != first.Network || after.FirstSender != "Sam" {
		t.Errorf("the first message = %v, want %v", after, first)
	}
	if got := spacesOf(after); !slices.Equal(got, []string{": sms", ": whatsapp"}) {
		t.Errorf("spaces = %q", got)
	}
}

func TestFactsOfANewPerson(t *testing.T) {
	t.Parallel()
	e := Start(t)
	person := Must(e.StartChat(t.Context(), &v1.StartChatRequest{Network: "email", Email: "new@example.com"}))(t).PersonId
	facts := Must(e.GetChatFacts(t.Context(), &v1.GetChatFactsRequest{PersonId: person}))(t)
	if facts.FirstAt != nil || facts.Messages != 0 {
		t.Errorf("facts = %v", facts)
	}
}

func TestAChatHasItsOwnThreadsFilesAndSearch(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	_, private := newSpaces(t, e)
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{
		Network: "slack", Title: "Office", Members: []*v1.FakeContact{{Address: "U0CAROL", Name: "Carol"}, {Address: "U0ERIN", Name: "Erin"}},
	}))(t).GroupId
	question, _ := receive(t, e, &v1.ReceiveRequest{
		Network: "slack", GroupId: group, FromAddress: "U0CAROL", Body: "plum in the team",
		Files: []*v1.FakeFile{{Name: "plum.pdf", MediaType: "application/pdf", Data: []byte("a")}},
	})
	office := chatOf(t, e, "Office").GetTeamId()
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: office, Body: "an answer", ReplyTo: question}))(t)
	direct, _ := receive(t, e, carol("plum for you"))
	person := personOf(t, e, "Carol")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "a direct answer", ReplyTo: direct}))(t)

	facts := Must(e.GetChatFacts(ctx, &v1.GetChatFactsRequest{TeamId: office}))(t)
	if facts.Messages != 1 || facts.Files != 1 || facts.Threads != 1 || facts.FirstSender != "Carol" {
		t.Errorf("facts = %v", facts)
	}
	if got := spacesOf(facts); !slices.Equal(got, []string{"Work: slack"}) {
		t.Errorf("spaces = %q", got)
	}
	if files := Must(e.ListFiles(ctx, &v1.ListFilesRequest{TeamId: office}))(t).Messages; bodies(files) != "plum in the team" {
		t.Errorf("files = %q", bodies(files))
	}
	for name, chat := range map[string]struct{ person, team, want string }{
		"a team": {team: office, want: "plum in the team"}, "a person": {person: person, want: "plum for you"},
	} {
		for _, unread := range []bool{false, true} {
			threads := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{PersonId: chat.person, TeamId: chat.team, OnlyUnread: unread}))(t).Threads
			if unread && len(threads) == 0 {
				continue // The user wrote the only answer.
			}
			if len(threads) != 1 || threads[0].Messages[0].Body != chat.want {
				t.Errorf("threads of %s = %v", name, threads)
			}
		}
		// A short word does not use the index.
		for _, query := range []string{"plum", "pl"} {
			found := Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: query, PersonId: chat.person, TeamId: chat.team}))(t)
			if found.MessagesTotal != 1 || found.Messages[0].Message.Body != chat.want {
				t.Errorf("%q in %s = %v", query, name, found.Messages)
			}
			if (found.FilesTotal == 1) != (chat.team != "") {
				t.Errorf("files with %q in %s = %v", query, name, found.Files)
			}
		}
	}
	team := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: office}))(t).Teams[0]
	if team.CreatedAt.AsTime().IsZero() {
		t.Error("the team has no time")
	}

	openSpace(ctx, t, e, private.Id)
	closed := Must(e.GetChatFacts(ctx, &v1.GetChatFactsRequest{PersonId: person}))(t)
	if closed.FirstAt != nil || closed.Messages != 0 || closed.Threads != 0 || len(closed.Spaces) != 0 {
		t.Errorf("facts of a closed space = %v", closed)
	}
}

// The option is for a search in all the chats.
func TestSearchInAHiddenChatThatIsOpen(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, carol("plum"))
	person := personOf(t, e, "Carol")
	Must(e.SetPassphrase(t.Context(), &v1.SetPassphraseRequest{New: passphrase}))(t)
	open := unlock(t, e)
	hideChat(t, e, open, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}})
	setOptions(open, t, e, func(s *v1.Settings) { s.HiddenNotInSearch = true })
	if n := Must(e.SearchMessages(open, &v1.SearchMessagesRequest{Query: "plum", PersonId: person}))(t).MessagesTotal; n != 1 {
		t.Errorf("%d messages in the open chat", n)
	}
}

func TestEmptySearchTellsOnlyAboutItsChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	old, _ := receive(t, e, alice("an old plum"))
	ago(t, e, old, 100)
	receive(t, e, carol("a new plum"))
	nothing := func(person string) *v1.SearchMessagesResponse {
		t.Helper()
		return Must(e.SearchMessages(t.Context(), &v1.SearchMessagesRequest{Query: "zebra", PersonId: person}))(t)
	}
	person := personOf(t, e, "Carol")
	if at := nothing(person).Oldest.AsTime(); time.Since(at) > time.Hour {
		t.Errorf("the search tells the time of a message in a different chat: %v", at)
	}

	// An import is short here, so each try asks for a longer period.
	periods := []int32{5 * 365, 100 * 365}
	e.Eventually("the import", func() bool {
		if len(periods) > 0 {
			rules(t.Context(), t, e, "sms", &v1.NetworkRules{ImportDays: periods[0]})
			periods = periods[1:]
		}
		if len(nothing(person).Importing) != 0 {
			t.Error("the search tells about the import of a network without this chat")
		}
		return slices.Equal(nothing("").Importing, []string{"sms"})
	})
}

func TestAnAnswerToOnePersonIsInTheChatOfThisPerson(t *testing.T) {
	t.Parallel()
	e := startMail(t)
	ctx := t.Context()
	mail(t, e, &v1.ReceiveRequest{Subject: "Lease", Body: "Here is the lease.", Copy: []*v1.FakeContact{camille}}, ines)
	team := mailChats(t, e)[0].GetTeamId()
	file, _ := upload(t, e, "plum.pdf", "a")
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{
		TeamId: team, Body: "private plum", Receivers: []*v1.Receiver{{Address: ines.Address}},
		AttachmentIds: []string{file},
	}))(t)
	want := func(person string, n int) {
		t.Helper()
		facts := Must(e.GetChatFacts(ctx, &v1.GetChatFactsRequest{PersonId: person}))(t)
		files := Must(e.ListFiles(ctx, &v1.ListFilesRequest{PersonId: person}))(t).Messages
		if int(facts.Messages) != n || int(facts.Files) != n || len(files) != n {
			t.Errorf("facts = %v, files = %v, want %d", facts, files, n)
		}
		for _, query := range []string{"plum", "pl"} {
			found := Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: query, PersonId: person}))(t)
			if int(found.MessagesTotal) != n || int(found.FilesTotal) != n {
				t.Errorf("%q = %v, want %d", query, found, n)
			}
		}
	}
	person, other := personOf(t, e, ines.Name), personOf(t, e, camille.Name)
	want(person, 1)
	want(other, 0)
	hide(t, e, team)
	want(person, 0)
}
