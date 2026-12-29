package hub_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// oldThreads is the query of ListThreads before it started from the answers.
const oldThreads = `SELECT t.id FROM message t
JOIN LATERAL (
    SELECT max(m.sent_at) AS last_at, bool_or(m.unread) AS unread, bool_or(m.sender_identity_id IS NULL) AS mine
    FROM message m WHERE m.thread_id = t.id AND m.scheduled_at IS NULL
) x ON x.last_at IS NOT NULL
WHERE t.owner_id = $1 AND (NOT $2::boolean OR t.team_id IS NULL OR t.sender_identity_id IS NULL OR x.mine)
  AND (x.unread OR NOT $3::boolean)
ORDER BY x.last_at DESC LIMIT 50`

// queries returns the number of the queries of one call.
func queries(t *testing.T, call func(ctx context.Context) error) int {
	t.Helper()
	ctx, count := Counted(t.Context())
	if err := call(ctx); err != nil {
		t.Fatal(err)
	}
	return count()
}

// answered receives a question and an answer to it, which is a new thread.
func answered(t *testing.T, e *Env, from func(string) *v1.ReceiveRequest, question, answer string) string {
	t.Helper()
	root, at := receive(t, e, from(question))
	r := from(answer)
	r.ReplyTo = at.ExternalId
	receive(t, e, r)
	return root
}

func TestListOfThreadsIsTheSameWithFewQueries(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	// A thread on Slack with an answer of the owner and three of Carol.
	root, at := receive(t, e, carol("Which date?"))
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: personOf(t, e, "Carol"), Network: "slack", Body: "Monday", ReplyTo: root}))(t)
	for _, body := range []string{"Good", "At nine", "In the office"} {
		r := carol(body)
		r.ReplyTo = at.ExternalId
		receive(t, e, r)
	}
	// A thread of other people in a group, and one where the owner wrote.
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "telegram", Title: "Climbing", Members: []*v1.FakeContact{{Address: "@dan", Name: "Dan"}, {Address: "@eve", Name: "Eve"}}}))(t).GroupId
	dan := func(body string) *v1.ReceiveRequest {
		return &v1.ReceiveRequest{Network: "telegram", FromAddress: "@dan", GroupId: g, Body: body}
	}
	answered(t, e, dan, "Who comes?", "Nobody?")
	mine := answered(t, e, dan, "Who drives?", "Not me")
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: chatOf(t, e, "Climbing").GetTeamId(), Body: "Me", ReplyTo: mine}))(t)
	answered(t, e, alice, "Dinner?", "Or lunch?")
	// An answer that waits for its time is not a thread.
	later := e.Receive("sms", "+33600000003", "Bob", "Later?")
	var question string
	if err := e.Pool.QueryRow(ctx, "SELECT id FROM message WHERE body = 'Later?'").Scan(&question); err != nil {
		t.Fatal(err)
	}
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: later, Network: "sms", Body: "Tomorrow", ReplyTo: question, SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t)

	same := func() {
		t.Helper()
		for _, r := range []*v1.ListThreadsRequest{{}, {OnlyMine: true}, {OnlyUnread: true}} {
			rows, err := e.Pool.Query(ctx, oldThreads, hub.FirstUser, r.OnlyMine || r.OnlyUnread, r.OnlyUnread)
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				want = append(want, id)
			}
			got := Must(e.ListThreads(ctx, r))(t).Threads
			var ids []string
			for _, thread := range got {
				ids = append(ids, thread.Messages[0].Id)
				// Each thread is the first message and the last two answers of GetThread.
				all := Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: thread.Messages[0].Id}))(t)
				if n := len(all.Messages); n > 3 {
					all.Messages = append(all.Messages[:1:1], all.Messages[n-2:]...)
				}
				if !proto.Equal(thread, all) {
					t.Errorf("thread = %v, want %v", thread, all)
				}
			}
			if !slices.Equal(ids, want) || len(want) == 0 {
				t.Errorf("%v: threads = %v, want %v", r, ids, want)
			}
		}
	}
	same()
	list := Must(e.ListThreads(ctx, &v1.ListThreadsRequest{}))(t).Threads
	if len(list) != 4 || bodies(list[3].Messages) != "Which date?|At nine|In the office" || list[3].Title != "Carol" || list[1].Title != "Climbing" {
		t.Errorf("threads = %v", list)
	}
	if a := activity(t, e); a.UnreadThreads != 3 {
		t.Errorf("%d unread threads, want the ones of Carol, of Alice, and of the owner in the group", a.UnreadThreads)
	}

	// A hidden chat has no thread in the list, and the list needs no query
	// for each thread.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Alice")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	calls := map[string]func(ctx context.Context) error{
		"ListThreads": func(ctx context.Context) error {
			_, err := e.Hub.ListThreads(ctx, &v1.ListThreadsRequest{})
			return err
		},
		"ListActivity": func(ctx context.Context) error {
			_, err := e.Hub.ListActivity(ctx, &v1.ListActivityRequest{})
			return err
		},
	}
	before := map[string]int{}
	for name, call := range calls {
		before[name] = queries(t, call)
	}
	for _, body := range []string{"One?", "Two?", "Three?", "Four?", "Five?"} {
		answered(t, e, carol, body, "Yes")
		answered(t, e, dan, body, "No")
	}
	for name, call := range calls {
		if after := queries(t, call); after != before[name] {
			t.Errorf("%s: %d queries with 3 threads, and %d with 13", name, before[name], after)
		}
	}
	list = Must(e.ListThreads(ctx, &v1.ListThreadsRequest{}))(t).Threads
	if len(list) != 13 || slices.ContainsFunc(list, func(x *v1.GetThreadResponse) bool { return x.Title == "Alice" }) {
		t.Errorf("%d threads with a hidden chat: %v", len(list), list)
	}
	if a := activity(t, e); a.UnreadThreads != 7 {
		t.Errorf("%d unread threads with a hidden chat", a.UnreadThreads)
	}
	// Each query of the list tells its problem.
	EachFault(t, func() func(context.Context) error { return calls["ListThreads"] })
}

func TestAssistantReadsTheChatsWithFewQueries(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	var prompt atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		prompt.Store(string(data))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Yes."}}]}`))
	}))
	defer server.Close()
	receive(t, e, alice("The code word is lemon"))
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "telegram", Title: "Climbing", Members: []*v1.FakeContact{{Address: "@dan", Name: "Dan"}}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@dan", GroupId: g, Body: "Who has the rope?"})
	setLLM(t, e, server.URL, "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	ask := func(ctx context.Context) error {
		_, err := e.Hub.AskAssistant(ctx, &v1.AskAssistantRequest{Body: "What is new?"})
		return err
	}
	before := queries(t, ask)
	// Each message is with its own chat.
	p := prompt.Load().(string)
	_, afterAlice, _ := strings.Cut(p, "Chat: Alice")
	_, afterTeam, _ := strings.Cut(p, "Chat: Climbing")
	lemon, rope := strings.Index(afterAlice, "lemon"), strings.Index(afterTeam, "rope")
	if lemon < 0 || rope < 0 || strings.Contains(afterAlice[:lemon], "Chat: ") || strings.Contains(afterTeam[:rope], "Chat: ") {
		t.Errorf("prompt = %s", p)
	}
	for _, body := range []string{"one", "two", "three", "four", "five", "six"} {
		receive(t, e, alice(body))
	}
	if after := queries(t, ask); after != before {
		t.Errorf("%d queries with 2 messages, and %d with 8", before, after)
	}
}
