package hub_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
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
	// A word of three characters uses the index of the text, and a shorter one
	// reads each message. The two ways give the same answer.
	for q, want := range map[string]string{
		"train": "Bob,Carol,Alice", "tr": "Bob,Carol,Alice", "TRAIN ni": "Alice", "ni train": "Alice", "ticket": "Bob", "ticket tr": "Bob",
		"train has:file": "Bob", "train from:car": "Carol", "train network:whatsapp": "Alice", "train plane": "", "has:file": "Bob", "100% tra": "", "tr_in": "",
	} {
		if got := search(q); got != want {
			t.Errorf("%q found %q, want %q", q, got, want)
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

func listen(t *testing.T, e *Env) *events {
	t.Helper()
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
	client.take() // The networks start.
	for range 50 {
		e.Hub.TellChat("a")
	}
	e.Hub.TellChat("b")
	e.Hub.TellChat("a")
	// The first one leaves at once. The others wait, and equal ones become one.
	if got := kinds(client.take(), v1.ChangeKind_CHANGE_KIND_CHAT); !slices.Equal(got, []string{"a", "a", "b"}) {
		t.Errorf("events = %v", got)
	}
	e.Hub.TellChat("c")
	if got := kinds(client.take(), v1.ChangeKind_CHANGE_KIND_CHAT); !slices.Equal(got, []string{"c"}) {
		t.Errorf("events after the pause = %v", got)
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
