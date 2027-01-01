package hub_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// accountsOn returns the accounts of the user on these networks.
func accountsOn(t *testing.T, e *Env, networks ...string) []string {
	t.Helper()
	var out []string
	for _, n := range networks {
		var id string
		if err := e.Pool.QueryRow(t.Context(), "SELECT id FROM account WHERE network = $1 AND owner_id = $2", n, "me").Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func saveSpace(ctx context.Context, t *testing.T, e *Env, s *v1.Space) *v1.Space {
	t.Helper()
	return Must(e.SaveSpace(ctx, &v1.SaveSpaceRequest{Space: s}))(t).Space
}

// newSpaces makes a space of Slack and a space of WhatsApp and SMS.
func newSpaces(t *testing.T, e *Env) (work, private *v1.Space) {
	t.Helper()
	work = saveSpace(t.Context(), t, e, &v1.Space{Name: "Work", AccountIds: accountsOn(t, e, "slack")})
	private = saveSpace(t.Context(), t, e, &v1.Space{Name: "Private", AccountIds: accountsOn(t, e, "whatsapp", "sms")})
	return work, private
}

func openSpace(ctx context.Context, t *testing.T, e *Env, id string) {
	t.Helper()
	Must(e.OpenSpace(ctx, &v1.OpenSpaceRequest{SpaceId: id}))(t)
}

func spaces(ctx context.Context, t *testing.T, e *Env) *v1.ListSpacesResponse {
	t.Helper()
	return Must(e.ListSpaces(ctx, &v1.ListSpacesRequest{}))(t)
}

// read1 returns the answer of a method as text.
func read1[Req, Res any](ctx context.Context, method func(context.Context, *Req) (*Res, error), r *Req) func() (string, error) {
	return func() (string, error) {
		res, err := method(ctx, r)
		if err != nil {
			return "", err
		}
		text, err := protojson.Marshal(any(res).(proto.Message))
		return string(text), err
	}
}

// Each method that returns chats, messages, or numbers is in this test.
// "plum" is only in the space Private, so no answer of Work can have it.
func TestClosedSpaceIsInNoAnswer(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	changeSettings(t, e, func(s *v1.Settings) { s.CameraRoll = true })
	first := alice("plum")
	first.Files = []*v1.FakeFile{{Name: "plum.jpg", MediaType: "image/jpeg", Data: picture(t, 3)}}
	id, _ := receive(t, e, first)
	person := personOf(t, e, "Alice")
	file := last(t, e, person).Attachments[0].Id
	receive(t, e, carol("in Work"))
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "plum trip", Members: []*v1.FakeContact{{Address: "+33600000002", Name: "Alice"}}}))(t).GroupId
	inGroup, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", GroupId: group, Body: "plum for all"})
	team := chatOf(t, e, "plum trip").GetTeamId()
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "plum answer", ReplyTo: id}))(t)
	e.Eventually("the answer leaves", func() bool { return len(e.Sent()) == 1 })
	Must(e.StarMessage(ctx, &v1.StarMessageRequest{MessageId: id, Starred: true}))(t)
	Must(e.PinMessage(ctx, &v1.PinMessageRequest{MessageId: id, Pinned: true}))(t)
	call := Must(e.Fake.ReceiveCall(ctx, &v1.ReceiveCallRequest{Network: "whatsapp", FromAddress: "+33600000007", FromName: "plum caller"}))(t).CallId
	Must(e.Fake.MissCall(ctx, &v1.MissCallRequest{Network: "whatsapp", CallId: call}))(t)
	Must(e.Fake.ReceiveCall(ctx, &v1.ReceiveCallRequest{Network: "whatsapp", FromAddress: "+33600000007", FromName: "plum caller"}))(t)

	Must(e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "whatsapp", Address: "+33600000007", Blocked: true}))(t)

	e.Receive("whatsapp", "+33600000011", "plum twin", "one")
	e.Receive("sms", "+33600000012", "plum twin", "two")

	work, private := newSpaces(t, e)
	openSpace(ctx, t, e, private.Id)
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "plum?"}))(t)
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "What did I miss?"}))(t)
	Must(e.SaveSection(ctx, &v1.SaveSectionRequest{Section: &v1.Section{Name: "plum section"}}))(t)
	x := workflow(person, false, "say plum")
	x.Name, x.Network, x.WindowStartMinute, x.WindowEndMinute = "plum flow", "whatsapp", 0, 24*60
	saved := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: x}))(t).Workflow
	flow := saved.Id
	run := Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: flow}))(t).Run.Id

	// The answer of a search repeats its words.
	found := func(query string) func() (string, error) {
		return read1(ctx, func(ctx context.Context, r *v1.SearchMessagesRequest) (*v1.SearchMessagesResponse, error) {
			res, err := e.SearchMessages(ctx, r)
			res.Words = nil
			return res, err
		}, &v1.SearchMessagesRequest{Query: query})
	}
	answers := map[string]func() (string, error){
		"ListChats":             read1(ctx, e.ListChats, &v1.ListChatsRequest{}),
		"GetPersonChat":         read1(ctx, e.GetPersonChat, &v1.GetPersonChatRequest{PersonId: person}),
		"ListThreads":           read1(ctx, e.ListThreads, &v1.ListThreadsRequest{}),
		"SearchMessages":        found("plum"),
		"SearchMessages short":  found("pl"),
		"ListActivity":          read1(ctx, e.ListActivity, &v1.ListActivityRequest{}),
		"ListStarredMessages":   read1(ctx, e.ListStarredMessages, &v1.ListStarredMessagesRequest{}),
		"ListFiles":             read1(ctx, e.ListFiles, &v1.ListFilesRequest{PersonId: person}),
		"ListCameraRoll":        read1(ctx, e.ListCameraRoll, &v1.ListCameraRollRequest{}),
		"ListCalls":             read1(ctx, e.ListCalls, &v1.ListCallsRequest{}),
		"ListActiveCalls":       read1(ctx, e.ListActiveCalls, &v1.ListActiveCallsRequest{}),
		"ListBlocked":           read1(ctx, e.ListBlocked, &v1.ListBlockedRequest{}),
		"ListSections":          read1(ctx, e.ListSections, &v1.ListSectionsRequest{}),
		"ListWorkflows":         read1(ctx, e.ListWorkflows, &v1.ListWorkflowsRequest{}),
		"ListRuns":              read1(ctx, e.ListRuns, &v1.ListRunsRequest{}),
		"ListAssistantMessages": read1(ctx, e.ListAssistantMessages, &v1.ListAssistantMessagesRequest{}),
		"ListMergeSuggestions":  read1(ctx, e.ListMergeSuggestions, &v1.ListMergeSuggestionsRequest{}),
	}
	for name, read := range answers {
		if text := Must(read())(t); !strings.Contains(text, "plum") {
			t.Errorf("%s in its own space has nothing to test: %s", name, text)
		}
	}
	openSpace(ctx, t, e, work.Id)
	for name, read := range answers {
		if text := Must(read())(t); strings.Contains(text, "plum") || strings.Contains(text, "+33600000002") {
			t.Errorf("%s in Work = %s", name, text)
		}
	}
	if a := activity(t, e); a.UnreadCalls != 0 || a.UnreadThreads != 0 || a.Unread != 1 {
		t.Errorf("the numbers of Work = %d calls, %d threads, %d lines", a.UnreadCalls, a.UnreadThreads, a.Unread)
	}
	if s, _, _ := download(t, e, file, ""); strings.Contains(s, "PNG") || strings.Contains(s, "JFIF") {
		t.Error("the file of a closed space was open")
	}

	refused := map[string]func(context.Context) error{
		"GetTeamChat":         run1(e.GetTeamChat, &v1.GetTeamChatRequest{TeamId: team}),
		"SendTeamMessage":     run1(e.SendTeamMessage, &v1.SendTeamMessageRequest{TeamId: team, Body: "x"}),
		"SendMessage":         run1(e.SendMessage, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "x"}),
		"SendMessage from":    run1(e.SendMessage, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "x", AccountId: accountsOn(t, e, "whatsapp")[0]}),
		"StartChat":           run1(e.StartChat, &v1.StartChatRequest{Phone: "+33600000002", Network: "whatsapp"}),
		"StartCall":           run1(e.StartCall, &v1.StartCallRequest{PersonId: person, Network: "whatsapp"}),
		"SetTimer":            run1(e.SetTimer, &v1.SetTimerRequest{PersonId: person, Network: "whatsapp", AccountId: accountsOn(t, e, "whatsapp")[0], Seconds: 86400}),
		"SetTimer of a team":  run1(e.SetTimer, &v1.SetTimerRequest{TeamId: team, Network: "whatsapp", Seconds: 86400}),
		"SetBlocked":          run1(e.SetBlocked, &v1.SetBlockedRequest{Network: "whatsapp", Address: "+33600000002", Blocked: true}),
		"GetProfile":          run1(e.GetProfile, &v1.GetProfileRequest{AccountId: accountsOn(t, e, "whatsapp")[0]}),
		"SetProfile":          run1(e.SetProfile, &v1.SetProfileRequest{AccountId: accountsOn(t, e, "whatsapp")[0]}),
		"GetThread":           run1(e.GetThread, &v1.GetThreadRequest{MessageId: id}),
		"FollowThread":        run1(e.FollowThread, &v1.FollowThreadRequest{MessageId: id, Follow: true}),
		"GetThread of a team": run1(e.GetThread, &v1.GetThreadRequest{MessageId: inGroup}),
		"MarkRead":            run1(e.MarkRead, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: person}, LastMessageId: id}),
		"MarkUnread":          run1(e.MarkUnread, &v1.MarkUnreadRequest{MessageId: id}),
		"ForwardMessage":      run1(e.ForwardMessage, &v1.ForwardMessageRequest{MessageId: id, Targets: []*v1.ForwardTarget{{PersonId: person, Network: "whatsapp"}}}),
		"SetReaction":         run1(e.SetReaction, &v1.SetReactionRequest{MessageId: id, Emoji: "👍"}),
		"AnswerCard":          run1(e.AnswerCard, &v1.AnswerCardRequest{MessageId: id}),
		"EditMessage":         run1(e.EditMessage, &v1.EditMessageRequest{MessageId: id, Body: "x"}),
		"DeleteMessage":       run1(e.DeleteMessage, &v1.DeleteMessageRequest{MessageId: id}),
		"UndoDelete":          run1(e.UndoDelete, &v1.UndoDeleteRequest{MessageId: id}),
		"GetMention":          run1(e.GetMention, &v1.GetMentionRequest{MessageId: id}),
		"ListReceipts":        run1(e.ListReceipts, &v1.ListReceiptsRequest{MessageId: id}),
		"TranslateMessage":    run1(e.TranslateMessage, &v1.TranslateMessageRequest{MessageId: id}),
		"RunWorkflow":         run1(e.RunWorkflow, &v1.RunWorkflowRequest{WorkflowId: flow}),
		"ApproveRun":          run1(e.ApproveRun, &v1.ApproveRunRequest{RunId: run}),
		"DismissRun":          run1(e.DismissRun, &v1.DismissRunRequest{RunId: run}),
		"StopRun":             run1(e.StopRun, &v1.StopRunRequest{RunId: run}),
		"RetryRun":            run1(e.RetryRun, &v1.RetryRunRequest{RunId: run}),
		"ListTestMessages":    run1(e.ListTestMessages, &v1.ListTestMessagesRequest{Workflow: saved}),
		"TestWorkflow":        run1(e.TestWorkflow, &v1.TestWorkflowRequest{Workflow: saved, MessageId: id}),
	}
	for name, call := range refused {
		if err := call(ctx); err == nil || !strings.Contains(err.Error(), "another space") {
			t.Errorf("%s in Work: error = %v", name, err)
		}
	}
	if _, err := e.MarkChatsRead(ctx, &v1.MarkChatsReadRequest{TeamIds: []string{team}, Until: timestamppb.Now()}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("MarkChatsRead in Work: error = %v", err)
	}
	// The search of all the spaces is a question of the user. Two of the messages are from "plum twin".
	all := Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: "plum", AllSpaces: true}))(t)
	if len(all.Messages) != 5 {
		t.Errorf("all the spaces have %d messages", len(all.Messages))
	}
	here := Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t)
	every := Must(e.ListChats(ctx, &v1.ListChatsRequest{AllSpaces: true}))(t)
	if here.SpaceId == "" || every.SpaceId != "" || len(every.Chats) <= len(here.Chats) {
		t.Errorf("the space %q has %d chats, and all have %d", here.SpaceId, len(here.Chats), len(every.Chats))
	}
	// The same for one space that is not open.
	other := Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: "plum", SpaceId: private.Id}))(t)
	if len(other.Messages) != 5 {
		t.Errorf("Private has %d messages", len(other.Messages))
	}
	if chats := Must(e.ListChats(ctx, &v1.ListChatsRequest{SpaceId: private.Id}))(t); chats.SpaceId != private.Id || len(chats.Chats) == 0 {
		t.Errorf("the space %q has %d chats", chats.SpaceId, len(chats.Chats))
	}
	aliceThere := &v1.GetPersonChatRequest{PersonId: person, SpaceId: private.Id}
	if c := Must(e.GetPersonChat(ctx, aliceThere))(t); len(c.Messages) == 0 || c.DefaultAccounts["whatsapp"] == "" {
		t.Errorf("the chat with Alice in Private = %v", c)
	}
	for _, c := range every.Chats {
		if want := map[string]string{"Carol": work.Id, "Alice": private.Id, "plum trip": private.Id}[c.Title]; want != "" && c.SpaceId != want {
			t.Errorf("%s is in the space %q", c.Title, c.SpaceId)
		}
	}
	if len(e.Sent()) != 1 {
		t.Errorf("sent %v", e.Sent())
	}
	Must(e.MarkActivityRead(ctx, &v1.MarkActivityReadRequest{OnlyDot: true}))(t)
	Must(e.MarkActivityRead(ctx, &v1.MarkActivityReadRequest{}))(t)
	openSpace(ctx, t, e, private.Id)
	if a := activity(t, e); a.Unread == 0 || a.Dot == 0 {
		t.Errorf("Work marked the activity of Private as read: %d, %d", a.Unread, a.Dot)
	}
}

// A person with two networks is one chat, and each space shows its part.
func TestPersonInTwoSpaces(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	receive(t, e, carol("c"))
	if c := chat(t, e, sam); c.Elsewhere != nil {
		t.Errorf("without a space, elsewhere = %v", c.Elsewhere)
	}
	texts := saveSpace(ctx, t, e, &v1.Space{Name: "Texts", AccountIds: accountsOn(t, e, "sms")})
	work := saveSpace(ctx, t, e, &v1.Space{Name: "Work", AccountIds: accountsOn(t, e, "whatsapp", "slack")})
	openSpace(ctx, t, e, texts.Id)
	c := chat(t, e, sam)
	if bodies(c.Messages) != "beer?" || c.DefaultNetwork != "sms" || len(c.Person.Identities) != 1 || c.DefaultAccounts["whatsapp"] != "" {
		t.Errorf("the chat in Texts = %v", c)
	}
	if len(c.Elsewhere) != 1 || c.Elsewhere[0].Network != "whatsapp" || c.Elsewhere[0].SpaceName != "Work" || c.Elsewhere[0].SpaceId != work.Id {
		t.Errorf("elsewhere = %v", c.Elsewhere)
	}
	if n := Must(e.ListNetworks(ctx, &v1.ListNetworksRequest{}))(t).Networks; len(n) != 1 || n[0].Id != "sms" {
		t.Errorf("networks of Texts = %v", n)
	}
	if one := chatOf(t, e, "Sam"); one.LastBody != "beer?" || one.Unread != 1 || len(one.Networks) != 1 {
		t.Errorf("the line in Texts = %v", one)
	}
	Must(e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: sam}, LastMessageId: c.Messages[0].Id}))(t)
	Must(e.MarkChatsRead(ctx, &v1.MarkChatsReadRequest{PersonIds: []string{sam}, Until: timestamppb.Now()}))(t)
	openSpace(ctx, t, e, work.Id)
	if one := chatOf(t, e, "Sam"); one.LastBody != "contract?" || one.Unread != 1 {
		t.Errorf("the line in Work = %v", one)
	}
	openSpace(ctx, t, e, "")
	if c := chat(t, e, sam); bodies(c.Messages) != "beer?|contract?" || c.Elsewhere != nil {
		t.Errorf("Everything = %v", c)
	}
}

func TestSpacesTellWhatIsClosed(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	if s := spaces(ctx, t, e); len(s.Spaces) != 0 || s.OpenSpaceId != "" {
		t.Errorf("at the start, spaces = %v", s)
	}
	e.Receive("slack", "U0CAROL", "Carol", "one")
	muted := e.Receive("slack", "U0ERIN", "Erin", "silent")
	quiet := e.Receive("slack", "U0DAN", "Dan", "silent for an hour")
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: quiet}, Options: &v1.ChatOptions{MutedUntil: timestamppb.New(time.Now().Add(time.Hour))}}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: muted}, Flags: &v1.ChatFlags{Muted: true}}))(t)
	work, private := newSpaces(t, e)
	person := personOf(t, e, "Carol")
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "slack", SendError: "no network"}))(t)
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "fails"}))(t)
	e.Eventually("a failed message", func() bool { return chatOf(t, e, "Carol").Failed })
	if s := spaces(ctx, t, e); s.Spaces[0].Unread != 0 || len(s.NotSent) != 0 {
		t.Errorf("Everything has nothing closed: %v", s)
	}
	openSpace(ctx, t, e, private.Id)
	s := spaces(ctx, t, e)
	if s.OpenSpaceId != private.Id || s.Spaces[0].Unread != 1 || s.Spaces[1].Unread != 0 {
		t.Errorf("spaces = %v", s)
	}
	if len(s.NotSent) != 1 || s.NotSent[0].SpaceId != work.Id || s.NotSent[0].Network != "slack" || s.NotSent[0].Messages != 1 {
		t.Errorf("not sent = %v", s.NotSent)
	}
	// Without a space, the account is only in "Everything".
	work.AccountIds = nil
	saveSpace(ctx, t, e, work)
	if n := spaces(ctx, t, e).NotSent; len(n) != 1 || n[0].SpaceId != "" {
		t.Errorf("not sent from an account in no space = %v", n)
	}
	Must(e.DeleteSpace(ctx, &v1.DeleteSpaceRequest{SpaceId: private.Id}))(t)
	if s := spaces(ctx, t, e); s.OpenSpaceId != "" || len(s.Spaces) != 1 {
		t.Errorf("after the deletion of the open space: %v", s)
	}
	chatOf(t, e, "Carol")
}

// Each space has its own pins and sections. The other flags are the same.
func TestPinsAndSectionsOfASpace(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	e.Receive("whatsapp", "+33600000002", "Alice", "a")
	person := personOf(t, e, "Alice")
	section := func(name string) string {
		return Must(e.SaveSection(ctx, &v1.SaveSectionRequest{Section: &v1.Section{Name: name}}))(t).Section.Id
	}
	place := func(id string) {
		Must(e.SetChatSection(ctx, &v1.SetChatSectionRequest{Target: &v1.SetChatSectionRequest_PersonId{PersonId: person}, SectionId: id}))(t)
	}
	flag := func(f *v1.ChatFlags) {
		Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: f}))(t)
	}
	friends := section("Friends")
	place(friends)
	flag(&v1.ChatFlags{Pinned: true})
	_, private := newSpaces(t, e)
	openSpace(ctx, t, e, private.Id)
	if c := chatOf(t, e, "Alice"); c.Flags.Pinned || c.SectionByHand {
		t.Errorf("a new space has the places of Everything: %v", c)
	}
	family, club := section("Family"), section("Club")
	Must(e.OrderSections(ctx, &v1.OrderSectionsRequest{SectionIds: []string{club, "pinned", family}}))(t)
	list := Must(e.ListSections(ctx, &v1.ListSectionsRequest{}))(t)
	if len(list.Sections) != 2 || list.Sections[0].Id != club || list.PinnedAt != 1 {
		t.Errorf("the sections of Private = %v", list)
	}
	place(family)
	flag(&v1.ChatFlags{Pinned: true, Muted: true})
	if c := chatOf(t, e, "Alice"); !c.Flags.Pinned || c.SectionId != family {
		t.Errorf("Private = %v", c)
	}
	flag(&v1.ChatFlags{Muted: true})
	openSpace(ctx, t, e, "")
	list = Must(e.ListSections(ctx, &v1.ListSectionsRequest{}))(t)
	if c := chatOf(t, e, "Alice"); !c.Flags.Pinned || !c.Flags.Muted || c.SectionId != friends || len(list.Sections) != 1 {
		t.Errorf("Everything = %v, %v", c, list)
	}
	openSpace(ctx, t, e, private.Id)
	Must(e.DeleteSection(ctx, &v1.DeleteSectionRequest{SectionId: family}))(t)
	if c := chatOf(t, e, "Alice"); c.SectionByHand {
		t.Errorf("after the deletion of the section: %v", c)
	}
}

// A closed space is silent, but a message that was not sent always tells.
func TestNotificationsOfAClosedSpace(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	next := notifications(t, e)
	receive(t, e, carol("first"))
	for len(next()) == 0 {
	}
	work, private := newSpaces(t, e)
	person := personOf(t, e, "Carol")
	changeSettings(t, e, func(s *v1.Settings) {
		s.Notifications = &v1.NotificationSettings{Ways: map[string]*v1.NotifyWay{"reaction": {Banner: true}}}
	})
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "slack", SendError: "no network"}))(t)
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "fails", SendAt: timestamppb.New(time.Now().Add(2 * time.Second))}))(t)
	openSpace(ctx, t, e, private.Id)
	receive(t, e, carol("in the closed space"))
	e.Eventually("a failed message", func() bool { return len(spaces(ctx, t, e).NotSent) == 1 })
	n := next(1)
	if len(n) != 1 || n[0].Notification.Title != "Not sent" || strings.Contains(n[0].Notification.Body, "fails") {
		t.Errorf("a closed space sent %v", n)
	}
	openSpace(ctx, t, e, work.Id)
	receive(t, e, carol("in the open space"))
	if n := next(1); len(n) != 1 || n[0].Notification.Title != "Carol" {
		t.Errorf("the open space sent %v", n)
	}
}

// One person of the team got the message, so nobody has to send it again.
func TestAMessageThatSomebodyGotIsNotCountedAsNotSent(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	e.Receive("slack", "U0CAROL", "Carol", "one")
	e.Receive("sms", "+33611111111", "Bob", "two")
	_, private := newSpaces(t, e)
	team := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Move", Members: []*v1.TeamMemberInput{
		{PersonId: personOf(t, e, "Carol"), Network: "slack"}, {PersonId: personOf(t, e, "Bob"), Network: "sms"},
	}, AcceptRelay: true}))(t).Team
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "slack", SendError: "no network"}))(t)
	left(t, e, Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "We move at 9"}))(t).MessageId)
	openSpace(ctx, t, e, private.Id)
	if n := spaces(ctx, t, e).NotSent; len(n) != 0 {
		t.Errorf("not sent = %v", n)
	}
}

func TestSpaceThatAsksForThePasskey(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	next := notifications(t, e)
	receive(t, e, carol("secret"))
	carolID := personOf(t, e, "Carol")
	for len(next()) == 0 {
	}
	work, private := newSpaces(t, e)
	work.AskPasskey = true
	_, err := e.SaveSpace(ctx, &v1.SaveSpaceRequest{Space: work})
	wantCode(t, err, connect.CodeFailedPrecondition)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: passphrase}))(t)
	saveSpace(ctx, t, e, work)
	unlocked := unlock(t, e)

	titles := func(ctx context.Context) (out []string) {
		for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
			out = append(out, c.Title)
		}
		return out
	}
	if locked, open := titles(ctx), titles(unlocked); len(locked) != 0 || len(open) != 1 {
		t.Errorf("Everything = %v without the passkey, and %v with it", locked, open)
	}
	receive(t, e, carol("a secret text"))
	if n := next(1); len(n) != 1 || n[0].Notification.Title != "Tutti" || n[0].Notification.Body != "New message" || n[0].PersonId != "" {
		t.Errorf("the locked space sent %v", n)
	}
	openSpace(ctx, t, e, private.Id)
	if s := spaces(ctx, t, e); s.Spaces[0].Unread != 0 {
		t.Errorf("a locked space tells its number: %v", s)
	}
	inWork := &v1.SearchMessagesRequest{Query: "secret", SpaceId: work.Id}
	if locked, open := Must(e.SearchMessages(ctx, inWork))(t), Must(e.SearchMessages(unlocked, inWork))(t); len(locked.Messages) != 0 || len(open.Messages) != 2 {
		t.Errorf("a search in the space found %d messages without the passkey, and %d with it", len(locked.Messages), len(open.Messages))
	}
	carolThere := &v1.GetPersonChatRequest{PersonId: carolID, SpaceId: work.Id}
	if locked, open := Must(e.GetPersonChat(ctx, carolThere))(t), Must(e.GetPersonChat(unlocked, carolThere))(t); len(locked.Messages) != 0 || len(open.Messages) != 2 {
		t.Errorf("the chat has %d messages without the passkey, and %d with it", len(locked.Messages), len(open.Messages))
	}
	if s := spaces(unlocked, t, e); s.Spaces[0].Unread != 2 {
		t.Errorf("an unlocked space = %v", s)
	}
	for name, call := range map[string]func(context.Context) error{
		"OpenSpace":   run1(e.OpenSpace, &v1.OpenSpaceRequest{SpaceId: work.Id}),
		"DeleteSpace": run1(e.DeleteSpace, &v1.DeleteSpaceRequest{SpaceId: work.Id}),
		"SaveSpace":   run1(e.SaveSpace, &v1.SaveSpaceRequest{Space: &v1.Space{Id: private.Id, Name: "Private", AccountIds: work.AccountIds}}),
	} {
		if err := call(ctx); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("%s without the passkey: error = %v", name, err)
		}
	}
	openSpace(unlocked, t, e, work.Id)
	if locked, open := titles(ctx), titles(unlocked); len(locked) != 0 || len(open) != 1 {
		t.Errorf("Work = %v without the passkey, and %v with it", locked, open)
	}
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "x"}))
	if m := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages; len(m) != 0 {
		t.Errorf("a locked space shows the assistant: %v", m)
	}
}

// askPasskey makes a space wait for the passkey.
func askPasskey(t *testing.T, e *Env, s *v1.Space) {
	t.Helper()
	Must(e.SetPassphrase(t.Context(), &v1.SetPassphraseRequest{New: passphrase}))(t)
	s.AskPasskey = true
	saveSpace(t.Context(), t, e, s)
}

// "Everything" shows no text that comes from a space with the passkey, also not
// the text that a workflow or the assistant wrote before the lock.
func TestLockedSpaceIsNotInTheWorkOfEverything(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	receive(t, e, carol("hello"))
	receive(t, e, alice("open"))
	person := personOf(t, e, "Carol")
	x := workflow(person, false, "answer")
	x.Network, x.WindowStartMinute, x.WindowEndMinute = "slack", 0, 24*60
	x.Plan = &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_MESSAGE}
	flow := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: x}))(t).Workflow.Id
	work, _ := newSpaces(t, e)
	askPasskey(t, e, work)
	unlocked := unlock(t, e)
	runs := func(ctx context.Context) []*v1.WorkflowRun {
		return Must(e.ListRuns(ctx, &v1.ListRunsRequest{}))(t).Runs
	}
	recent := func(ctx context.Context) []*v1.WorkflowRun {
		return Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows[0].RecentRuns
	}
	receive(t, e, carol("secret"))
	e.Eventually("the run", func() bool { return len(runs(unlocked)) == 1 })
	Must(e.RunWorkflow(unlocked, &v1.RunWorkflowRequest{WorkflowId: flow}))(t) // This run has no source message.
	if a, b := runs(ctx), recent(ctx); len(a) != 0 || len(b) != 0 {
		t.Errorf("without the passkey, runs = %v, recent runs = %v", a, b)
	}
	if a, b := runs(unlocked), recent(unlocked); len(a) != 2 || len(b) != 2 {
		t.Errorf("with the passkey, runs = %v, recent runs = %v", a, b)
	}
	waits := runs(unlocked)[0].Id
	for name, call := range map[string]func(context.Context) error{
		"RunWorkflow": run1(e.RunWorkflow, &v1.RunWorkflowRequest{WorkflowId: flow}),
		"ApproveRun":  run1(e.ApproveRun, &v1.ApproveRunRequest{RunId: waits}),
		"DismissRun":  run1(e.DismissRun, &v1.DismissRunRequest{RunId: waits}),
	} {
		wantCode(t, call(ctx), connect.CodeFailedPrecondition)
		if len(runs(unlocked)) != 2 {
			t.Errorf("%s worked without the passkey", name)
		}
	}

	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	Must(e.AskAssistant(unlocked, &v1.AskAssistantRequest{Body: "What did Carol say?"}))(t)
	answers := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages
	if len(answers) != 2 || answers[1].Body != "Fake answer from 1 messages." {
		t.Errorf("the assistant of Everything read a space with the passkey: %v", answers)
	}
	openSpace(unlocked, t, e, work.Id)
	Must(e.AskAssistant(unlocked, &v1.AskAssistantRequest{Body: "What did Carol say?"}))(t)
	answers = Must(e.ListAssistantMessages(unlocked, &v1.ListAssistantMessagesRequest{}))(t).Messages
	if len(answers) != 2 || answers[1].Body != "Fake answer from 2 messages." {
		t.Errorf("the assistant of Work does not read Work: %v", answers)
	}
}

func TestDigestAndEmptySearchOfASpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	prompt, _ := digestServer(t, e, `{"changed": "", "waiting": [], "promised": []}`)
	permitDrafts(t, e)
	old, _ := receive(t, e, alice("plum"))
	receive(t, e, carol("secret of Work"))
	work, _ := newSpaces(t, e)
	openSpace(ctx, t, e, work.Id)
	digest(t, e, v1.DigestPeriod_DIGEST_PERIOD_WEEK)
	if p := prompt(); strings.Contains(p, "plum") || !strings.Contains(p, "secret of Work") {
		t.Errorf("the digest of Work read %s", p)
	}
	ago(t, e, old, 100)
	if r := Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: "zebra"}))(t); time.Since(r.Oldest.AsTime()) > time.Hour {
		t.Errorf("Work tells the time of a message in Private: %v", r.Oldest.AsTime())
	}

	// The digest stays on the screen after the lock.
	receive(t, e, alice("pear"))
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: passphrase}))(t)
	work.AskPasskey = true
	saveSpace(ctx, t, e, work)
	openSpace(ctx, t, e, "")
	Must(e.GetDigest(unlock(t, e), &v1.GetDigestRequest{Period: v1.DigestPeriod_DIGEST_PERIOD_WEEK}))(t)
	if p := prompt(); strings.Contains(p, "secret of Work") || !strings.Contains(p, "pear") {
		t.Errorf("the digest of Everything read a space with the passkey: %s", p)
	}
}

// A text for the user is in the conversation of the space, and its notification
// too.
func TestTextOfAWorkflowStaysInItsSpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	var read atomic.Value
	script(t, e, func(_, prompt string) string { read.Store(prompt); return "A summary" })
	assistantReads(t, e)
	next := notifications(t, e)
	receive(t, e, alice("plum"))
	receive(t, e, carol("secret of Work"))
	next(2)
	work, private := newSpaces(t, e)
	summary := func() string {
		w := workflow("", true, "Write a summary")
		w.Target, w.Network = nil, ""
		return allDay(t, e, w, &v1.WorkflowPlan{Result: toMe}).Id
	}
	start := func(flow string) string {
		t.Helper()
		at := time.Now().Add(-time.Second).Truncate(time.Millisecond)
		if _, err := e.Pool.Exec(ctx, "UPDATE workflow SET next_run_at = $2 WHERE id = $1", flow, at); err != nil {
			t.Fatal(err)
		}
		if err := e.Hub.WorkWorkflow(ctx, flow, at); err != nil {
			t.Fatal(err)
		}
		return read.Swap("").(string)
	}
	told := func() int {
		return len(Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages)
	}

	openSpace(ctx, t, e, work.Id)
	flow := summary()
	openSpace(ctx, t, e, private.Id)
	if p := start(flow); strings.Contains(p, "plum") || !strings.Contains(p, "secret of Work") {
		t.Errorf("the summary of Work read %q", p)
	}
	if n := next(); told() != 0 || len(runs(t, e)) != 0 || len(n) != 0 {
		t.Errorf("Private shows the summary of Work: %d texts, %d runs, %v", told(), len(runs(t, e)), n)
	}
	openSpace(ctx, t, e, work.Id)
	start(flow)
	if n := next(1); told() != 2 || len(runs(t, e)) != 2 || len(n) != 1 || n[0].Notification.Body != "A summary" {
		t.Errorf("Work does not show its summary: %d texts, %d runs, %v", told(), len(runs(t, e)), n)
	}

	// The conversation of "Everything" is always visible.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: passphrase}))(t)
	work.AskPasskey = true
	saveSpace(ctx, t, e, work)
	openSpace(ctx, t, e, "")
	if p := start(summary()); strings.Contains(p, "secret of Work") || !strings.Contains(p, "plum") {
		t.Errorf("the summary of Everything read %q", p)
	}
	if told() != 1 || len(runs(t, e)) != 1 {
		t.Errorf("Everything shows %d texts and %d runs", told(), len(runs(t, e)))
	}
}

// The same person can write to two accounts of one network.
func TestRunWaitsInItsSpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	script(t, e, says("Tuesday"))
	Must(e.Fake.AddAccount(ctx, &v1.AddAccountRequest{Network: "email", Address: "me@work.example"}))(t)
	saveSpace(ctx, t, e, &v1.Space{Name: "Work", AccountIds: []string{accountOf(t, e, "email", "me@work.example")}})
	private := saveSpace(ctx, t, e, &v1.Space{Name: "Private", AccountIds: []string{accountOf(t, e, "email", "")}})
	receive(t, e, eve("email", "hello"))
	openSpace(ctx, t, e, private.Id)
	w := workflow(personOf(t, e, "Eve"), true, "See you there")
	w.Network = "email"
	flow := allDay(t, e, w, askForADate(3)).Id
	receive(t, e, eve("email", "Can we meet?"))
	run := onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED).Id

	other, _ := receive(t, e, eve(work, "Tuesday at the office"))
	if err := e.Hub.WorkResumeEarly(ctx, run, resumeAt(t, e, run), other); err != nil {
		t.Fatal(err)
	}
	if err := e.Hub.WorkTrigger(ctx, flow, other); err != nil {
		t.Fatal(err)
	}
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_PAUSED)
	receive(t, e, eve("email", "Tuesday at home"))
	onlyRun(t, e, v1.RunStatus_RUN_STATUS_SENT)

	w = workflow(personOf(t, e, "Eve"), true, "See you there")
	w.Network = "email"
	flow = allDay(t, e, w, &v1.WorkflowPlan{Steps: []*v1.WorkflowStep{{Kind: wait, Wait: durationpb.New(time.Hour)}}}).Id
	Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: flow}))(t)
	Must(e.DeleteSpace(ctx, &v1.DeleteSpaceRequest{SpaceId: private.Id}))(t)
	if r := runs(t, e)[0]; r.Status != v1.RunStatus_RUN_STATUS_STOPPED {
		t.Errorf("after the deletion of its space, the run = %v", r)
	}
}

func TestDraftOfAWorkflowStaysInItsSpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	script(t, e, says("x"))
	receive(t, e, carol("hello"))
	person := personOf(t, e, "Carol")
	work, private := newSpaces(t, e)
	openSpace(ctx, t, e, work.Id)
	w := workflow(person, true, "a draft")
	w.Network = "slack"
	flow := allDay(t, e, w, &v1.WorkflowPlan{Result: toDraft}).Id
	Must(e.RunWorkflow(ctx, &v1.RunWorkflowRequest{WorkflowId: flow}))(t)
	take := func() string {
		return Must(e.TakeDraft(ctx, &v1.TakeDraftRequest{Target: &v1.TakeDraftRequest_PersonId{PersonId: person}}))(t).Body
	}
	openSpace(ctx, t, e, private.Id)
	if got := take(); got != "" || len(Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Drafts) != 0 {
		t.Errorf("Private has the draft %q", got)
	}
	openSpace(ctx, t, e, work.Id)
	if got := take(); got != "a draft" {
		t.Errorf("Work has the draft %q", got)
	}
}

func TestTopicsOfASpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	m := newTopicModel(t, e)
	receive(t, e, alice("plum"))
	receive(t, e, carol("The flat is free"))
	person := personOf(t, e, "Alice")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: personOf(t, e, "Carol")}))(t)
	work, private := newSpaces(t, e)
	openSpace(ctx, t, e, private.Id)
	permitDrafts(t, e)

	// A sort in the background reads the space of the new message.
	m.answer.Store(`{"Flat visit": [1, 2]}`)
	receive(t, e, carol("The plan of the flat"))
	laterSortNow(t, e)
	if p := m.asked(); strings.Contains(p, "plum") || !strings.Contains(p, "The flat is free") {
		t.Errorf("the sort of Work read %q", p)
	}
	chat := read1(ctx, e.GetPersonChat, &v1.GetPersonChatRequest{PersonId: person})
	hides := func(when string) {
		t.Helper()
		if text, err := chat(); err != nil || strings.Contains(text, "Flat visit") {
			t.Errorf("%s, the chat of Private = %s, %v", when, text, err)
		}
		if got := topicLine(t, e, person); got != "other 1 0" {
			t.Errorf("%s, the topics of Private = %s", when, got)
		}
	}
	hides("after a sort of Work")
	sortNow(t, e, person)
	if p := m.asked(); !strings.Contains(p, "plum") || strings.Contains(strings.ToLower(p), "flat") {
		t.Errorf("the sort of Private read %q", p)
	}
	openSpace(ctx, t, e, work.Id)
	if got := topicLine(t, e, person); got != "Flat visit 2 0, other 0 0" {
		t.Errorf("the topics of Work = %s", got)
	}

	Must(e.SetTopicRule(ctx, &v1.SetTopicRuleRequest{PersonId: person, Network: "slack", TopicId: topicID(t, e, person, "Flat visit")}))(t)
	openSpace(ctx, t, e, private.Id)
	hides("after a rule for Slack")
}

// A suggestion gives an address and a quote of a message, so it obeys the space.
func TestSuggestionsOfASpace(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	unknown := e.Receive("slack", "U0NEW", "", "It is Noor.")
	noor := e.Receive("whatsapp", "+33600000008", "Noor Haddad", "hey")
	quote := "Noor Haddad < U0NEW: Noor wrote: “It is Noor.”"
	if got := pairs(t, e, ""); got != quote {
		t.Fatalf("Everything = %q", got)
	}
	// The network Slack gives the phone number of Sam, and only WhatsApp shows it.
	receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0SAM", FromName: "Sam", FromPhone: "+33600000001", Body: "a"})
	e.Receive("whatsapp", "+33600000001", "Sam R", "b")
	work, private := newSpaces(t, e)
	openSpace(ctx, t, e, private.Id)
	for _, person := range []string{"", noor, unknown} {
		if got := pairs(t, e, person); got != "" {
			t.Errorf("Private tells %q", got)
		}
	}
	// With SMS, Sam has an address in Private, but the reason is still in Work.
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000077", FromName: "Sammy", Body: "c"})
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: personOf(t, e, "Sammy"), MergePersonId: inEverything(t, e, "Sam")}))(t)
	if got := pairs(t, e, ""); got != "" {
		t.Errorf("Private tells a number of Work: %q", got)
	}
	openSpace(ctx, t, e, "")
	if got := pairs(t, e, ""); !strings.Contains(got, "+33 6 00 00 00 01") || !strings.Contains(got, quote) {
		t.Errorf("Everything = %q", got)
	}
	openSpace(ctx, t, e, work.Id)
	if got := pairs(t, e, unknown); got != "" {
		t.Errorf("Work tells %q", got)
	}
}

// inEverything returns the person of a chat in any space.
func inEverything(t *testing.T, e *Env, title string) string {
	t.Helper()
	for _, c := range Must(e.ListChats(t.Context(), &v1.ListChatsRequest{AllSpaces: true}))(t).Chats {
		if c.Title == title {
			return c.GetPersonId()
		}
	}
	t.Fatalf("no chat %q", title)
	return ""
}

// Without its space, a workflow can write from more accounts, and everybody can
// read what the assistant told.
func TestDeletedSpaceStopsItsWork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	receive(t, e, carol("hello"))
	person := personOf(t, e, "Carol")
	save := func(name string) {
		x := workflow(person, true, "say hi")
		x.Name, x.Network = name, "slack"
		Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: x}))(t)
	}
	save("of Everything")
	work, _ := newSpaces(t, e)
	openSpace(ctx, t, e, work.Id)
	save("of Work")
	Must(e.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "What did Carol say?"}))(t)
	Must(e.DeleteSpace(ctx, &v1.DeleteSpaceRequest{SpaceId: work.Id}))(t)
	flows := Must(e.ListWorkflows(ctx, &v1.ListWorkflowsRequest{}))(t).Workflows
	if len(flows) != 2 {
		t.Fatalf("workflows = %v", flows)
	}
	for _, w := range flows {
		if on := w.Name == "of Everything"; w.Enabled != on || (w.NextRunAt != nil) != on {
			t.Errorf("after the deletion, %s = %v", w.Name, w)
		}
	}
	if m := Must(e.ListAssistantMessages(ctx, &v1.ListAssistantMessagesRequest{}))(t).Messages; len(m) != 0 {
		t.Errorf("Everything has the conversation of the space: %v", m)
	}
}

// An answer of the assistant leaves from the account that got the question.
func TestAnswerLeavesFromItsSpace(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	Must(e.Fake.AddAccount(ctx, &v1.AddAccountRequest{Network: "email", Address: "me@work.example"}))(t)
	saveSpace(ctx, t, e, &v1.Space{Name: "Work", AccountIds: []string{accountOf(t, e, "email", "me@work.example")}})
	private := saveSpace(ctx, t, e, &v1.Space{Name: "Private", AccountIds: []string{accountOf(t, e, "email", "")}})
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ASK})
	receive(t, e, eve(work, "to work"))
	e.Eventually("the answer", func() bool { return len(waiting(t, e)) == 1 })
	run := waiting(t, e)[0].Id
	setAssistant(t, e, &v1.AssistantSettings{})
	receive(t, e, eve("email", "to home"))

	openSpace(ctx, t, e, private.Id)
	_, err := e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run})
	wantCode(t, err, connect.CodeFailedPrecondition)
	openSpace(ctx, t, e, "")
	Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: run}))(t)
	var sent []*v1.SentMessage
	e.Eventually("the send", func() bool {
		sent = Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages
		return len(sent) == 1
	})
	if sent[0].Network != work {
		t.Errorf("the answer left from %q", sent[0].Network)
	}
}

func TestInvalidSpaces(t *testing.T) {
	t.Parallel()
	e := Start(t)
	for name, c := range map[string]struct {
		code connect.Code
		call func(context.Context) error
	}{
		"no name":            {connect.CodeInvalidArgument, run1(e.SaveSpace, &v1.SaveSpaceRequest{Space: &v1.Space{Name: " "}})},
		"unknown account":    {connect.CodeInvalidArgument, run1(e.SaveSpace, &v1.SaveSpaceRequest{Space: &v1.Space{Name: "Work", AccountIds: []string{"x"}}})},
		"unknown space":      {connect.CodeNotFound, run1(e.SaveSpace, &v1.SaveSpaceRequest{Space: &v1.Space{Id: "x", Name: "Work"}})},
		"same start and end": {connect.CodeInvalidArgument, run1(e.SaveSpace, &v1.SaveSpaceRequest{Space: &v1.Space{Name: "Work", Hours: &v1.SpaceHours{Weekdays: []int32{1}}}})},
		"no such day":        {connect.CodeInvalidArgument, run1(e.SaveSpace, &v1.SaveSpaceRequest{Space: &v1.Space{Name: "Work", Hours: &v1.SpaceHours{Weekdays: []int32{7}, EndMinute: 60}}})},
		"open unknown":       {connect.CodeNotFound, run1(e.OpenSpace, &v1.OpenSpaceRequest{SpaceId: "x"})},
		"delete an unknown":  {connect.CodeNotFound, run1(e.DeleteSpace, &v1.DeleteSpaceRequest{SpaceId: "x"})},
	} {
		if err := c.call(t.Context()); connect.CodeOf(err) != c.code {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	for range 20 {
		saveSpace(t.Context(), t, e, &v1.Space{Name: "Work"})
	}
	_, err := e.SaveSpace(t.Context(), &v1.SaveSpaceRequest{Space: &v1.Space{Name: "One more"}})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

// A database problem in a space must reach the user. An empty list looks as if
// the space has no chat.
func TestSpacesTellADatabaseProblem(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	h, ctx := w.Hub, t.Context()
	open := saveSpace(ctx, t, w.Env, &v1.Space{Name: "Private", AccountIds: accountsOn(t, w.Env, "sms", "whatsapp")})
	work := saveSpace(ctx, t, w.Env, &v1.Space{Name: "Work", AccountIds: accountsOn(t, w.Env, "slack")})
	openSpace(ctx, t, w.Env, open.Id)
	sam := &v1.SetChatFlagsRequest_PersonId{PersonId: w.sam}
	section := Must(w.SaveSection(ctx, &v1.SaveSectionRequest{Section: &v1.Section{Name: "Family"}}))(t).Section.Id
	w.newWorkflow(false)
	for name, call := range map[string]func(context.Context) error{
		"ListSpaces":            run1(h.ListSpaces, &v1.ListSpacesRequest{}),
		"SaveSpace":             run1(h.SaveSpace, &v1.SaveSpaceRequest{Space: work}),
		"OpenSpace":             run1(h.OpenSpace, &v1.OpenSpaceRequest{SpaceId: open.Id}),
		"ListChats":             run1(h.ListChats, &v1.ListChatsRequest{}),
		"ListChats of all":      run1(h.ListChats, &v1.ListChatsRequest{AllSpaces: true}),
		"ListMergeSuggestions":  run1(h.ListMergeSuggestions, &v1.ListMergeSuggestionsRequest{}),
		"ListNetworks":          run1(h.ListNetworks, &v1.ListNetworksRequest{}),
		"ListImports":           run1(h.ListImports, &v1.ListImportsRequest{}),
		"GetPersonChat":         run1(h.GetPersonChat, &v1.GetPersonChatRequest{PersonId: w.sam}),
		"SearchMessages":        run1(h.SearchMessages, &v1.SearchMessagesRequest{Query: "Hello", AllSpaces: true}),
		"ListActivity":          run1(h.ListActivity, &v1.ListActivityRequest{}),
		"MarkActivityRead":      run1(h.MarkActivityRead, &v1.MarkActivityReadRequest{}),
		"ListSections":          run1(h.ListSections, &v1.ListSectionsRequest{}),
		"SaveSection":           run1(h.SaveSection, &v1.SaveSectionRequest{Section: &v1.Section{Id: section, Name: "Family"}}),
		"OrderSections":         run1(h.OrderSections, &v1.OrderSectionsRequest{SectionIds: []string{section, "pinned"}}),
		"SetChatFlags":          run1(h.SetChatFlags, &v1.SetChatFlagsRequest{Target: sam, Flags: &v1.ChatFlags{Pinned: true}}),
		"SetChatSection":        run1(h.SetChatSection, &v1.SetChatSectionRequest{Target: &v1.SetChatSectionRequest_PersonId{PersonId: w.sam}, SectionId: section}),
		"PreviewTeam":           run1(h.PreviewTeam, &v1.PreviewTeamRequest{Name: "New", Members: []*v1.TeamMemberInput{{PersonId: w.sam}, {PersonId: w.alice}}}),
		"ListActiveCalls":       run1(h.ListActiveCalls, &v1.ListActiveCallsRequest{}),
		"ListWorkflows":         run1(h.ListWorkflows, &v1.ListWorkflowsRequest{}),
		"ListAssistantMessages": run1(h.ListAssistantMessages, &v1.ListAssistantMessagesRequest{}),
	} {
		t.Run(name, func(t *testing.T) {
			EachFault(t, func() func(context.Context) error { return call })
		})
	}
	EachFault(t, func() func(context.Context) error {
		s := saveSpace(ctx, t, w.Env, &v1.Space{Name: "Old"})
		return run1(h.DeleteSpace, &v1.DeleteSpaceRequest{SpaceId: s.Id})
	})
}

// A workflow and the assistant read one space at a time.
func TestWorkInASpace(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	sam := mergedFriend(t, e)
	texts := saveSpace(ctx, t, e, &v1.Space{Name: "Texts", AccountIds: accountsOn(t, e, "sms")})
	saveSpace(ctx, t, e, &v1.Space{Name: "Work", AccountIds: accountsOn(t, e, "whatsapp")})
	openSpace(ctx, t, e, texts.Id)
	x := workflow(sam, true, "say hi")
	x.WindowStartMinute, x.WindowEndMinute = 0, 24*60
	x.Plan = &v1.WorkflowPlan{Trigger: v1.TriggerKind_TRIGGER_KIND_MESSAGE}
	flow := Must(e.SaveWorkflow(ctx, &v1.SaveWorkflowRequest{Workflow: x}))(t).Workflow.Id
	runs := func() int {
		return len(Must(e.ListRuns(ctx, &v1.ListRunsRequest{}))(t).Runs)
	}
	// The user opened "Everything", and the workflow stays in its space.
	openSpace(ctx, t, e, "")
	other, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "at work"})
	if err := e.Hub.WorkTrigger(ctx, flow, other); err != nil || runs() != 0 {
		t.Errorf("a message of a different space started %d runs (%v)", runs(), err)
	}
	e.Receive("sms", "+33600000001", "Sam", "a text")
	e.Eventually("the run", func() bool { return runs() == 1 })
	e.Eventually("the message of the workflow", func() bool { return len(e.Sent()) == 1 })
	if s := e.Sent()[0]; !strings.HasPrefix(s, "sms") {
		t.Errorf("the workflow of the texts sent %q", s)
	}

	// The assistant answers alone, but not in a space that waits for the passkey.
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ASK})
	question, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", Body: "a question"})
	e.Eventually("the answer", func() bool { return runs() == 2 })
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: passphrase}))(t)
	work := spaces(ctx, t, e).Spaces[1]
	work.AskPasskey = true
	saveSpace(ctx, t, e, work)
	if err := e.Hub.Answer(ctx, question); err != nil {
		t.Error(err)
	}
	if n := len(Must(e.ListRuns(unlock(t, e), &v1.ListRunsRequest{}))(t).Runs); n != 2 {
		t.Errorf("the assistant read a locked space: %d runs", n)
	}
}

// The timers, the blocks, and the news of who is online belong to an account.
func TestSafetyOfASpace(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "dana", FromName: "Dana", Body: "a"})
	receive(t, e, &v1.ReceiveRequest{Network: "signal", FromAddress: "+33600000021", FromName: "Dana S", Body: "b"})
	dana := personOf(t, e, "Dana")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: dana, MergePersonId: personOf(t, e, "Dana S")}))(t)
	Must(e.Fake.SetPresence(ctx, &v1.SetPresenceRequest{Network: "telegram", Address: "dana", Online: true}))(t)
	presences := func() int {
		return len(Must(e.GetPresence(ctx, &v1.GetPresenceRequest{PersonId: dana}))(t).Presences)
	}
	if timers := chat(t, e, dana).Timers; len(timers) != 2 || presences() != 1 {
		t.Fatalf("without a space: timers = %v, %d presences", timers, presences())
	}
	work := saveSpace(ctx, t, e, &v1.Space{Name: "Work", AccountIds: accountsOn(t, e, "signal")})
	openSpace(ctx, t, e, work.Id)
	if timers := chat(t, e, dana).Timers; len(timers) != 1 || timers[0].Network != "signal" || presences() != 0 {
		t.Errorf("in Work: timers = %v, %d presences", timers, presences())
	}

	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	defer func() { _ = stream.Close() }()
	stream.Receive()
	Must(e.Fake.SetPresence(ctx, &v1.SetPresenceRequest{Network: "telegram", Address: "dana"}))(t)
	receive(t, e, &v1.ReceiveRequest{Network: "signal", FromAddress: "+33600000021", FromName: "Dana S", Body: "c"})
	for stream.Receive() {
		if stream.Msg().Presence != nil {
			t.Error("a closed account told who is online")
		}
		if stream.Msg().Kind == v1.ChangeKind_CHANGE_KIND_CHAT {
			return
		}
	}
}
