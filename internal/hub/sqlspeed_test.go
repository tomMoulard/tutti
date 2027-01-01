package hub_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// slackThread makes a thread of one person with four replies.
func slackThread(t *testing.T, e *Env, name string) {
	t.Helper()
	from := func(body string) *v1.ReceiveRequest {
		return &v1.ReceiveRequest{Network: "slack", FromAddress: "U0" + strings.ToUpper(name), FromName: name, Body: body}
	}
	_, at := receive(t, e, from(name+" asks"))
	for i := range 4 {
		reply := from(fmt.Sprintf("%s reply %d", name, i+1))
		reply.ReplyTo = at.ExternalId
		receive(t, e, reply)
	}
}

func TestThreadListLoadsAllThreadsTogether(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	list := func(ctx context.Context) error {
		_, err := e.Hub.ListThreads(ctx, &v1.ListThreadsRequest{})
		return err
	}
	slackThread(t, e, "Carol")
	one := queries(t, list)
	slackThread(t, e, "Dan")
	slackThread(t, e, "Eve")
	if three := queries(t, list); three != one {
		t.Errorf("%d queries for one thread, and %d for three", one, three)
	}
	// The newest thread is first. Each one shows its first message and its last two replies.
	threads := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{}))(t).Threads
	var got []string
	for _, x := range threads {
		got = append(got, x.Title+": "+bodies(x.Messages))
		if x.GetPersonId() != personOf(t, e, x.Title) || x.Messages[0].Thread.GetReplies() != 4 {
			t.Errorf("thread = %v", x)
		}
	}
	want := "Eve: Eve asks|Eve reply 3|Eve reply 4, Dan: Dan asks|Dan reply 3|Dan reply 4, Carol: Carol asks|Carol reply 3|Carol reply 4"
	if strings.Join(got, ", ") != want {
		t.Errorf("threads = %v", got)
	}
	if a := activity(t, e); a.UnreadThreads != 3 {
		t.Errorf("%d new threads", a.UnreadThreads)
	}

	// A hidden chat keeps its thread closed, in the list and in the number.
	open := unlocked(t, e)
	Must(e.SetChatFlags(open, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Dan")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if x := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{OnlyUnread: true}))(t).Threads; len(x) != 2 || x[0].Title != "Eve" || x[1].Title != "Carol" {
		t.Errorf("threads with a hidden chat = %v", x)
	}
	if a := activity(t, e); a.UnreadThreads != 2 {
		t.Errorf("%d new threads with a hidden chat", a.UnreadThreads)
	}
	if x := Must(e.ListThreads(open, &v1.ListThreadsRequest{}))(t).Threads; len(x) != 3 {
		t.Errorf("threads after the unlock = %v", x)
	}
	if a := Must(e.ListActivity(open, &v1.ListActivityRequest{}))(t); a.UnreadThreads != 3 {
		t.Errorf("%d new threads after the unlock", a.UnreadThreads)
	}
}

// A message that the user removed takes no place in the fast lists: not in the
// page of a chat, not in the last replies of a thread, and its thread is not
// a thread of the owner because of it.
func TestRemovedMessagesTakeNoPlaceInTheLists(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	remove := func(id string) {
		t.Helper()
		Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: id}))(t)
	}

	// The newest messages of the conversation are removed: the page is full
	// with the older ones, and it knows that there are more.
	for _, body := range []string{"one", "two", "three"} {
		receive(t, e, alice(body))
	}
	for _, body := range []string{"secret 1", "secret 2", "secret 3"} {
		id, _ := receive(t, e, alice(body))
		remove(id)
	}
	page := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: personOf(t, e, "Alice"), Limit: 2}))(t)
	if bodies(page.Messages) != "two|three" || !page.HasMore {
		t.Errorf("page = %s, more = %v", bodies(page.Messages), page.HasMore)
	}

	// The last two replies of a thread are removed: the list shows the two before them.
	slackThread(t, e, "Carol")
	shown := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{}))(t).Threads[0].Messages
	remove(shown[1].Id)
	remove(shown[2].Id)
	threads := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{}))(t).Threads
	if len(threads) != 1 || bodies(threads[0].Messages) != "Carol asks|Carol reply 1|Carol reply 2" || threads[0].Messages[0].Thread.GetReplies() != 2 {
		t.Errorf("threads = %v", threads)
	}
	if a := activity(t, e); a.UnreadThreads != 1 {
		t.Errorf("%d new threads", a.UnreadThreads)
	}

	// The only reply of the owner in a thread of other people is removed: the
	// list of the new threads and their number agree.
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "telegram", Title: "Climbing", Members: []*v1.FakeContact{{Address: "@dan", Name: "Dan"}, {Address: "@eve", Name: "Eve"}}}))(t).GroupId
	root, at := receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@dan", GroupId: g, Body: "Who comes?"})
	mine := Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: chatOf(t, e, "Climbing").GetTeamId(), Body: "Me too", ReplyTo: root}))(t).MessageId
	left(t, e, mine)
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@eve", GroupId: g, Body: "I do", ReplyTo: at.ExternalId})
	unread := func() int {
		return len(Must(e.ListThreads(ctx, &v1.ListThreadsRequest{OnlyUnread: true}))(t).Threads)
	}
	if a := activity(t, e); unread() != 2 || a.UnreadThreads != 2 {
		t.Errorf("%d new threads in the list, and the number is %d", unread(), a.UnreadThreads)
	}
	remove(mine)
	if a := activity(t, e); unread() != 1 || a.UnreadThreads != 1 {
		t.Errorf("after the removal, %d new threads in the list, and the number is %d", unread(), a.UnreadThreads)
	}
}

func TestSearchLoadsAllResultsTogether(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("The train leaves at nine"))
	receive(t, e, carol("Which train?"))
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000003", FromName: "Bob", Files: []*v1.FakeFile{{Name: "train-ticket.pdf", MediaType: "application/pdf", Data: []byte("x")}}})
	search := func(q string) string {
		var out []string
		for _, m := range Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: q}))(t).Messages {
			out = append(out, m.Title)
			if m.GetPersonId() != personOf(t, e, m.Title) {
				t.Errorf("%s: the chat is %q", q, m.GetPersonId())
			}
		}
		return strings.Join(out, ",")
	}
	files := func(q string) string {
		var out []string
		for _, f := range Must(e.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: q}))(t).Files {
			out = append(out, f.Found.Title+" "+f.Found.Message.Attachments[0].Name)
			if f.FileId != f.Found.Message.Attachments[0].Id {
				t.Errorf("%s: the file is %q", q, f.FileId)
			}
		}
		return strings.Join(out, ",")
	}
	// A word of three characters uses the index of the text, and a shorter one
	// reads each message. The two ways give the same answer.
	for q, want := range map[string]string{
		"train": "Carol,Alice", "tr": "Carol,Alice", "TRAIN ni": "Alice", "ni train": "Alice", "ticket": "", "train has:file": "",
		"train from:car": "Carol", "train network:whatsapp": "Alice", "train plane": "", "has:file": "Bob", "100% tra": "", "tr_in": "",
		"alice": "Alice", "al": "Alice", "carol which": "Carol", "which carol": "Carol", "carol nine": "",
	} {
		if got := search(q); got != want {
			t.Errorf("%q found %q, want %q", q, got, want)
		}
	}
	const ticket = "Bob train-ticket.pdf"
	for q, want := range map[string]string{
		"train": ticket, "tr": ticket, "ticket TR": ticket, "train has:file": ticket, "from:bob": ticket, "network:sms": ticket,
		"leaves": "", "ticket from:carol": "", "ticket network:slack": "", "ticket from:me": "", "since:today": ticket, "ticket since:2999": "",
		"bob": ticket, "bo": ticket, "bob ticket": ticket, "bob plan": "", "alice": "",
	} {
		if got := files(q); got != want {
			t.Errorf("%q found the files %q, want %q", q, got, want)
		}
	}
	find := func(q string) int {
		return queries(t, func(ctx context.Context) error {
			_, err := e.Hub.SearchMessages(ctx, &v1.SearchMessagesRequest{Query: q})
			return err
		})
	}
	if one, three := find("nine"), find("train"); one != three {
		t.Errorf("%d queries for one result, and %d for three", one, three)
	}
}

func TestAssistantReadsTheChatsWithoutOneLoadForEachMessage(t *testing.T) {
	t.Parallel()
	e := Start(t)
	receive(t, e, alice("one"))
	setLLM(t, e, e.URL+"/fake/llm/v1", "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	ask := func(ctx context.Context) error {
		_, err := e.Hub.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "Who wrote?"})
		return err
	}
	few := queries(t, ask)
	for i := range 5 {
		receive(t, e, alice(fmt.Sprintf("more %d", i)))
	}
	if many := queries(t, ask); many != few {
		t.Errorf("%d queries with one message, and %d with six", few, many)
	}
}

// One person on two networks is two conversations. The page of the chat is
// the newest messages of the two, in the order of the time.
func TestChatOfTwoNetworksIsInTheOrderOfTheTime(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	for i := range 3 {
		e.Receive("sms", "+33600000001", "Sam", fmt.Sprintf("sms %d", i))
		e.Receive("whatsapp", "+33600000001", "Sam R", fmt.Sprintf("whatsapp %d", i))
	}
	all := "beer?|contract?|sms 0|whatsapp 0|sms 1|whatsapp 1|sms 2|whatsapp 2"
	if c := chat(t, e, sam); bodies(c.Messages) != all || c.HasMore {
		t.Errorf("chat = %s", bodies(c.Messages))
	}
	page := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: sam, Limit: 3}))(t)
	if bodies(page.Messages) != "whatsapp 1|sms 2|whatsapp 2" || !page.HasMore {
		t.Errorf("page = %s, more = %v", bodies(page.Messages), page.HasMore)
	}
	if c := chat(t, e, sam, "sms"); bodies(c.Messages) != "beer?|sms 0|sms 1|sms 2" || c.DefaultNetwork != "sms" {
		t.Errorf("sms = %s, default = %s", bodies(c.Messages), c.DefaultNetwork)
	}
	if c := chatOf(t, e, "Sam"); c.LastBody != "whatsapp 2" || c.LastNetwork != "whatsapp" || c.Unread != 8 {
		t.Errorf("line of the chat = %v", c)
	}
	if c := chat(t, e, sam); c.DefaultNetwork != "whatsapp" || len(c.NewNetworks) != 2 {
		t.Errorf("default = %s, new = %v", c.DefaultNetwork, c.NewNetworks)
	}

	// A message that waits is not in the page. It is in its own list.
	later := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "later", SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	c := chat(t, e, sam)
	if bodies(c.Messages) != all || len(c.Scheduled) != 1 || c.Scheduled[0].Id != later {
		t.Errorf("messages = %s, scheduled = %v", bodies(c.Messages), c.Scheduled)
	}
	if c := chat(t, e, sam, "whatsapp"); len(c.Scheduled) != 0 {
		t.Errorf("scheduled on WhatsApp = %v", c.Scheduled)
	}
	// The owner wrote on SMS last, so the answer goes there when the user wants that.
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "yes"}))(t)
	e.Receive("whatsapp", "+33600000001", "Sam R", "good")
	changeSettings(t, e, func(s *v1.Settings) { s.ReplyByLastUsed = true })
	if c := chat(t, e, sam); c.DefaultNetwork != "sms" || len(c.NewNetworks) != 1 || c.NewNetworks[0] != "whatsapp" {
		t.Errorf("default = %s, new = %v", c.DefaultNetwork, c.NewNetworks)
	}
	changeSettings(t, e, func(s *v1.Settings) { s.ReplyByLastUsed = false })
	if c := chat(t, e, sam); c.DefaultNetwork != "whatsapp" {
		t.Errorf("default = %s", c.DefaultNetwork)
	}
}

// A reaction in one chat stays new when the user opens a different chat.
func TestOpenChatReadsOnlyItsOwnReactions(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hi"))
	other, _ := receive(t, e, carol("hello"))
	person := personOf(t, e, "Alice")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "I got the job"}))(t)
	var sent *v1.SentMessage
	e.Eventually("sent", func() bool {
		if s := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages; len(s) == 1 {
			sent = s[0]
		}
		return sent != nil && last(t, e, person).Deliveries[0].Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT
	})
	Must(e.Fake.ReactReceived(ctx, &v1.ReactReceivedRequest{
		Network: "whatsapp", ConversationId: sent.ConversationId, ExternalId: sent.ExternalId, FromAddress: "+33600000002", FromName: "Alice", Emoji: "👍",
	}))(t)
	unread := func() int {
		return count(t, e, "SELECT count(*) FROM activity WHERE kind = 'reaction' AND unread")
	}
	e.Eventually("the reaction is in the activity", func() bool { return unread() == 1 })
	Must(e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: personOf(t, e, "Carol")}, LastMessageId: other}))(t)
	if unread() != 1 {
		t.Error("the chat of Carol read the reaction of Alice")
	}
	Must(e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_PersonId{PersonId: person}, LastMessageId: last(t, e, person).Id}))(t)
	if unread() != 0 {
		t.Error("the reaction is new after the user opened its chat")
	}
}

// events collects the events of one client.
type events struct {
	mu   sync.Mutex
	list []*v1.SubscribeResponse
}

// listen waits until the networks are connected, because each connection is an
// event too.
func listen(t *testing.T, e *Env) *events {
	t.Helper()
	e.Eventually("the networks", func() bool {
		return !slices.ContainsFunc(Must(e.ListAccounts(t.Context(), &v1.ListAccountsRequest{}))(t).Accounts, func(a *v1.Account) bool {
			return a.State != v1.AccountState_ACCOUNT_STATE_CONNECTED
		})
	})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	if !stream.Receive() || stream.Msg().Kind != v1.ChangeKind_CHANGE_KIND_READY {
		t.Fatalf("first event = %v, %v", stream.Msg(), stream.Err())
	}
	out := &events{}
	go func() {
		defer func() { _ = stream.Close() }()
		for stream.Receive() {
			out.mu.Lock()
			out.list = append(out.list, stream.Msg())
			out.mu.Unlock()
		}
	}()
	return out
}

// take waits until no event is on its way, and returns the events since the last call.
func (x *events) take() []*v1.SubscribeResponse {
	time.Sleep(4 * hub.EventPause)
	x.mu.Lock()
	defer x.mu.Unlock()
	out := x.list
	x.list = nil
	return out
}

func kinds(list []*v1.SubscribeResponse, kind v1.ChangeKind) (people []string) {
	for _, e := range list {
		if e.Kind == kind {
			people = append(people, e.PersonId)
		}
	}
	return people
}

// Many messages that arrive together must not make each client load its lists
// one time for each message.
func TestEqualEventsBecomeOne(t *testing.T) {
	t.Parallel()
	e := Start(t)
	client := listen(t, e)
	client.take() // The last events of the start.
	for range 50 {
		e.Hub.TellChat("a")
	}
	e.Hub.TellChat("b")
	e.Hub.TellChat("a")
	// The first one leaves at once. The others wait, and equal ones become
	// one, at the place of the last of them.
	if got := kinds(client.take(), v1.ChangeKind_CHANGE_KIND_CHAT); !slices.Equal(got, []string{"a", "b", "a"}) {
		t.Errorf("events = %v", got)
	}
	e.Hub.TellChat("c")
	if got := kinds(client.take(), v1.ChangeKind_CHANGE_KIND_CHAT); !slices.Equal(got, []string{"c"}) {
		t.Errorf("events after the pause = %v", got)
	}
}

// An event with a state keeps its order: after "stopped", "writes", "stopped"
// the client must not show a person who writes. Each notification arrives.
func TestLastStateOfEqualEventsArrivesLast(t *testing.T) {
	t.Parallel()
	e := Start(t)
	client := listen(t, e)
	client.take() // The last events of the start.
	typing := func(name string) *v1.SubscribeResponse {
		return &v1.SubscribeResponse{Kind: v1.ChangeKind_CHANGE_KIND_TYPING, PersonId: "alice", Typing: &v1.Typing{Name: name}}
	}
	banner := &v1.SubscribeResponse{Kind: v1.ChangeKind_CHANGE_KIND_NOTIFICATION, PersonId: "alice", Notification: &v1.Notification{Title: "Alice", Body: "ok"}}
	e.Hub.TellChat("first") // It leaves at once, and the next ones wait.
	for _, x := range []*v1.SubscribeResponse{typing(""), banner, typing("Alice"), typing(""), banner} {
		e.Hub.Tell(x)
	}
	var states []string
	banners := 0
	for _, x := range client.take() {
		switch x.Kind {
		case v1.ChangeKind_CHANGE_KIND_TYPING:
			states = append(states, x.Typing.Name)
		case v1.ChangeKind_CHANGE_KIND_NOTIFICATION:
			banners++
		default:
		}
	}
	if !slices.Equal(states, []string{"Alice", ""}) || banners != 2 {
		t.Errorf("typing = %q, %d notifications", states, banners)
	}
}

// The activity changes only when a message adds a line to it.
func TestActivityEventOnlyForANewLine(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "telegram", Title: "Climbing", Members: []*v1.FakeContact{{Address: "@dan", Name: "Dan"}}}))(t).GroupId
	client := listen(t, e)
	client.take()
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@dan", GroupId: g, Body: "Who comes?"})
	got := client.take()
	if n := len(kinds(got, v1.ChangeKind_CHANGE_KIND_ACTIVITY)); n != 0 || len(kinds(got, v1.ChangeKind_CHANGE_KIND_CHAT)) != 1 {
		t.Errorf("events of a group message = %v", got)
	}
	receive(t, e, alice("hi"))
	if got := client.take(); len(kinds(got, v1.ChangeKind_CHANGE_KIND_ACTIVITY)) != 1 {
		t.Errorf("events of a direct message = %v", got)
	}
}

func members(t *testing.T, e *Env, conversation string) string {
	t.Helper()
	rows, err := e.Pool.Query(t.Context(), `SELECT i.display_name FROM team_member tm JOIN identity i ON i.id = tm.identity_id
		JOIN team_leg l ON l.team_id = tm.team_id JOIN conversation c ON c.id = l.conversation_id
		WHERE c.external_id = $1 ORDER BY i.address`, conversation)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(names, ",")
}

func groupPeople(n int) []connector.Contact {
	out := make([]connector.Contact, n)
	for i := range out {
		out[i] = connector.Contact{Address: fmt.Sprintf("@member%02d", i), Name: fmt.Sprintf("Member %02d", i)}
	}
	return out
}

func TestGroupMembersAreWrittenOnlyWhenTheyChange(t *testing.T) {
	t.Parallel()
	e := Start(t)
	next := 0
	message := func(group string, list []connector.Contact, sender *connector.Contact) connector.MessageReceived {
		next++
		return connector.MessageReceived{
			Conversation: connector.Conversation{ID: group, Title: group, Members: list}, Sender: sender,
			ExternalID: fmt.Sprint("m", next), Body: fmt.Sprint("message ", next), At: time.Now(),
		}
	}
	ingest := func(m connector.MessageReceived) int {
		return queries(t, func(ctx context.Context) error { return e.Hub.Ingest(ctx, "telegram", m) })
	}
	small, large := groupPeople(3), groupPeople(30)
	ingest(message("group:small", small, &small[0]))
	ingest(message("group:large", large, &large[0]))
	// The second message of a group has the same list. Its cost does not grow with the group.
	if few, many := ingest(message("group:small", small, &small[0])), ingest(message("group:large", large, &large[0])); few != many {
		t.Errorf("%d queries for a message in a group of 3, and %d in a group of 30", few, many)
	}
	if got := members(t, e, "group:small"); got != "Member 00,Member 01,Member 02" {
		t.Errorf("members = %s", got)
	}

	// A person who leaves and a person who joins change the team.
	changed := []connector.Contact{small[0], small[2], {Address: "@new", Name: "New"}}
	ingest(message("group:small", changed, &small[0]))
	if got := members(t, e, "group:small"); got != "Member 00,Member 02,New" {
		t.Errorf("members after a change = %s", got)
	}
	// A list without names is a list of addresses. A later list gives the names.
	bare := []connector.Contact{{Address: "@x"}, {Address: "@y"}}
	ingest(message("group:bare", bare, &bare[0]))
	named := []connector.Contact{{Address: "@x", Name: "Xavier"}, {Address: "@y", Name: "Yara"}}
	ingest(message("group:bare", named, &named[0]))
	if got := members(t, e, "group:bare"); got != "Xavier,Yara" {
		t.Errorf("members with their names = %s", got)
	}

	// A network that cannot describe the group gives no list. The team keeps its members.
	ingest(message("group:small", nil, &small[0]))
	if got := members(t, e, "group:small"); got != "Member 00,Member 02,New" {
		t.Errorf("members after a message without a list = %s", got)
	}
	// A new group without a list has the author as its first member.
	ingest(message("group:unknown", nil, &small[1]))
	if got := members(t, e, "group:unknown"); got != "Member 01" {
		t.Errorf("members of a group without a list = %s", got)
	}
}

// A network gives the same message again, for example after a start.
func TestRepeatedMessageStopsBeforeTheOtherWork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	list := groupPeople(5)
	m := connector.MessageReceived{
		Conversation: connector.Conversation{ID: "group:again", Title: "Again", Members: list}, Sender: &list[0],
		ExternalID: "one", Body: "hello", At: time.Now(),
	}
	ingest := func() int {
		return queries(t, func(ctx context.Context) error { return e.Hub.Ingest(ctx, "telegram", m) })
	}
	first := ingest()
	// The start of the transaction, one question, and its end.
	if again := ingest(); again != 3 || first <= again {
		t.Errorf("%d queries for the new message, and %d for the same message again", first, again)
	}
	m.Conversation.Members = list[:1] // The list of a repetition changes nothing.
	ingest()
	if n := count(t, e, "SELECT count(*) FROM message WHERE external_id = 'one'"); n != 1 || members(t, e, "group:again") != "Member 00,Member 01,Member 02,Member 03,Member 04" {
		t.Errorf("%d messages, members = %s", n, members(t, e, "group:again"))
	}
}

// Two devices open the same chat at the same moment, and each one asks for
// the same file. The hub keeps one copy.
func TestFileOfTwoDevicesHasOneCopy(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	id, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", FromName: "Sam", Body: "look", Files: []*v1.FakeFile{{Name: "a.txt", MediaType: "text/plain", Data: []byte("12345")}}})
	var file string
	if err := e.Pool.QueryRow(ctx, "SELECT id FROM attachment WHERE message_id = $1", id).Scan(&file); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		wg.Go(func() {
			<-start
			if data, err := e.Hub.FileData(ctx, file); err != nil || string(data) != "12345" {
				t.Errorf("the file = %q, %v", data, err)
			}
		})
	}
	close(start)
	wg.Wait()
	if n := count(t, e, "SELECT count(*) FROM blob"); n != 1 {
		t.Errorf("%d copies of one file", n)
	}
	// A device that leaves does not wait, and the next one gets the file.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	other, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", FromName: "Sam", Body: "more", Files: []*v1.FakeFile{{Name: "b.txt", MediaType: "text/plain", Data: []byte("678")}}})
	if err := e.Pool.QueryRow(ctx, "SELECT id FROM attachment WHERE message_id = $1", other).Scan(&file); err != nil {
		t.Fatal(err)
	}
	_, _ = e.Hub.FileData(gone, file)
	if data, err := e.Hub.FileData(ctx, file); err != nil || string(data) != "678" {
		t.Errorf("the file after a device left = %q, %v", data, err)
	}
	// A second copy changes nothing for a file that has its content.
	if _, err := e.Pool.Exec(ctx, "INSERT INTO blob (id, data) VALUES ('second', 'x')"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pool.Exec(ctx, "UPDATE attachment SET blob_id = 'second' WHERE id = $1 AND blob_id IS NULL", file); err != nil {
		t.Fatal(err)
	}
	if data, err := e.Hub.FileData(ctx, file); err != nil || string(data) != "678" {
		t.Errorf("the file after a second copy = %q, %v", data, err)
	}
}

// A server runs for weeks. The copy of a file that no message has goes away
// without a new start.
func TestUnusedFilesGoAwayWhileTheServerRuns(t *testing.T) {
	t.Parallel()
	e := Start(t)
	if _, err := e.Pool.Exec(t.Context(), "INSERT INTO blob (id, data) VALUES ('alone', 'x')"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Server.KeepClean(ctx, 10*time.Millisecond)
	}()
	e.Eventually("the copy is removed", func() bool { return count(t, e, "SELECT count(*) FROM blob WHERE id = 'alone'") == 0 })
	cancel()
	<-done
}

// The clean-up runs each hour, so it must not take the file of a message that
// the user cancelled to change it, or the file of a draft.
func TestCleanUpKeepsTheFilesThatAMessageCanStillUse(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("Hi"))
	person := personOf(t, e, "Alice")
	age := func(id, time string) {
		t.Helper()
		if _, err := e.Pool.Exec(ctx, "UPDATE attachment SET created_at = now() - $2::interval WHERE id = $1", id, time); err != nil {
			t.Fatal(err)
		}
	}
	// The user planned a message with a file some days ago, and cancels it now.
	plan, _ := upload(t, e, "plan.pdf", "content")
	later := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "the plan", AttachmentIds: []string{plan}, SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	age(plan, "3 days")
	Must(e.CancelScheduled(ctx, &v1.CancelScheduledRequest{MessageId: later}))(t)
	// A draft holds a file for some days. A file that waits for weeks has no draft.
	draft, _ := upload(t, e, "draft.pdf", "draft")
	age(draft, "3 days")
	lost, _ := upload(t, e, "lost.pdf", "lost")
	age(lost, "8 days")

	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Server.KeepClean(run, 10*time.Millisecond)
	}()
	e.Eventually("the old file is removed", func() bool { return count(t, e, "SELECT count(*) FROM attachment WHERE id = $1", lost) == 0 })
	cancel()
	<-done
	if n := count(t, e, "SELECT count(*) FROM attachment a JOIN blob b ON b.id = a.blob_id WHERE a.id = ANY ($1)", []string{plan, draft}); n != 2 {
		t.Fatalf("%d of 2 files stay", n)
	}
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "the new plan", AttachmentIds: []string{plan, draft}}))(t)
	e.Eventually("the files left", func() bool {
		s := Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages
		return len(s) == 1 && slices.Equal(slices.Sorted(slices.Values(s[0].FileNames)), []string{"draft.pdf", "plan.pdf"})
	})
}

// The deletion of the data of one user can need many seconds. The other users
// must not wait for it.
func TestOtherUsersDoNotWaitForADeletion(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	first, second, id := setUp(t, e)
	ana := e.As(id)
	Must(ana.SaveSection(ctx, &v1.SaveSectionRequest{Section: &v1.Section{Name: "Work"}}))(t)
	// A lock on a line of the user holds the deletion in the database.
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, "SELECT 1 FROM section WHERE owner_id = $1 FOR UPDATE", id); err != nil {
		t.Fatal(err)
	}
	erased := make(chan error, 1)
	go func() { erased <- e.Server.Erase(ctx, id) }()
	e.Eventually("the deletion waits in the database", func() bool {
		return count(t, e, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE 'DELETE FROM section%'") == 1
	})
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := first.ListUsers(short, &v1.ListUsersRequest{}); err != nil {
		t.Errorf("a different user during the deletion = %v", err)
	}
	if _, err := e.As(hub.FirstUser).ListSections(short, &v1.ListSectionsRequest{}); err != nil {
		t.Errorf("the data of a different user during the deletion = %v", err)
	}
	// A second deletion of the same user does not start.
	wantCode(t, e.Server.Erase(ctx, id), connect.CodeAborted)
	// A request of the user that ends before the deletion does not wait for ever.
	brief, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if _, err := e.Server.Hub(brief, id); err == nil {
		t.Error("the user got a hub during the deletion")
	}
	// The user of the deletion waits, and then gets an empty hub.
	sections := make(chan int, 1)
	go func() {
		res, err := second.GetSession(ctx, &v1.GetSessionRequest{})
		if err != nil || res.User == nil {
			t.Errorf("the session during the deletion = %v, %v", res, err)
		}
		list, err := ana.ListSections(ctx, &v1.ListSectionsRequest{})
		if err != nil {
			t.Errorf("the user after the deletion = %v", err)
		}
		sections <- len(list.GetSections())
	}()
	select {
	case n := <-sections:
		t.Fatalf("the user read %d sections before the end of the deletion", n)
	case <-time.After(200 * time.Millisecond):
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-erased; err != nil {
		t.Fatal(err)
	}
	if n := <-sections; n != 0 {
		t.Errorf("%d sections after the deletion", n)
	}
}

// One request reads the options, the flags of the chats, and the teams one
// time, also when a hidden chat needs them for a second purpose.
func TestOneRequestReadsTheSameLinesOneTime(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	receive(t, e, alice("hello"))
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000009", FromName: "Zoe", Body: "secret"})
	zoe := personOf(t, e, "Zoe")
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: zoe}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	changeSettings(t, e, func(s *v1.Settings) { s.AutoTranslate = true })

	counted, ran := QueryNames(ctx)
	list, err := e.Hub.ListChats(counted, &v1.ListChatsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list.Chats {
		if c.GetPersonId() == zoe {
			t.Error("the list has the hidden chat")
		}
	}
	for _, name := range []string{"ListChatFlags", "ListTeams", "ListTeamMembers"} {
		if n := ran(name); n != 1 {
			t.Errorf("the chat list ran %s %d times", name, n)
		}
	}
	counted, ran = QueryNames(ctx)
	chat, err := e.Hub.GetPersonChat(counted, &v1.GetPersonChatRequest{PersonId: personOf(t, e, "Alice")})
	if err != nil || len(chat.Messages) != 1 {
		t.Fatalf("the chat = %v, %v", chat, err)
	}
	for _, name := range []string{"GetSettings", "ListChatFlags"} {
		if n := ran(name); n != 1 {
			t.Errorf("the chat ran %s %d times", name, n)
		}
	}
	// A change is not in the memory of an earlier request.
	changeSettings(t, e, func(s *v1.Settings) { s.TimeZone = "Europe/Paris" })
	if got := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings.TimeZone; got != "Europe/Paris" {
		t.Errorf("the time zone after a change = %q", got)
	}
}

// A new message in a quiet section reads the sections one time, and does not
// count the unread messages of all the chats.
func TestNotificationOfAQuietSectionReadsLittle(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	Must(e.SaveSection(ctx, &v1.SaveSectionRequest{Section: &v1.Section{Name: "Work", Networks: []string{"telegram"}, Quiet: true}}))(t)
	list := groupPeople(2)
	counted, ran := QueryNames(ctx)
	err := e.Hub.Ingest(counted, "telegram", connector.MessageReceived{
		Conversation: connector.Conversation{ID: "direct:" + list[0].Address, Peer: &list[0]}, Sender: &list[0],
		ExternalID: "quiet", Body: "hello", At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if ran("ListSections") != 1 || ran("ListUnreadCounts") != 0 || ran("ListFailedChats") != 0 {
		t.Errorf("sections %d times, unread counts %d times, failed chats %d times", ran("ListSections"), ran("ListUnreadCounts"), ran("ListFailedChats"))
	}
}
