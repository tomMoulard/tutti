package hub_test

import (
	"cmp"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// The queries before they became faster. The new ones must give the same rows.
const (
	oldListThreads = `SELECT t.id FROM message t
JOIN LATERAL (
    SELECT max(m.sent_at) AS last_at, bool_or(m.unread) AS unread, bool_or(m.sender_identity_id IS NULL) AS mine
    FROM message m WHERE m.thread_id = t.id AND m.scheduled_at IS NULL
) x ON x.last_at IS NOT NULL
WHERE t.owner_id = $1 AND (NOT $2::boolean OR t.team_id IS NULL OR t.sender_identity_id IS NULL OR x.mine)
  AND (x.unread OR NOT $3::boolean)
ORDER BY x.last_at DESC LIMIT 50`

	oldListPersonChats = `SELECT p.id, p.name, coalesce(m.body, '')::text AS body, coalesce(m.network, '')::text AS network,
       coalesce(m.sent_at, p.created_at)::timestamptz AS last_at,
       (m.sent_at IS NOT NULL)::boolean AS has_messages, coalesce(m.from_me, false)::boolean AS from_me,
       coalesce(m.notice, false)::boolean AS notice, false AS is_gif
FROM person p
LEFT JOIN LATERAL (
    SELECT coalesce(nullif(msg.body, ''),
                    (SELECT a.name FROM attachment a WHERE a.message_id = msg.id ORDER BY a.id LIMIT 1), '') AS body,
           c.network, msg.sent_at, msg.sender_identity_id IS NULL AS from_me, msg.notice
    FROM identity i
    JOIN conversation c ON c.identity_id = i.id
    JOIN message msg ON msg.conversation_id = c.id AND msg.team_id IS NULL AND msg.scheduled_at IS NULL
    WHERE i.person_id = p.id
    ORDER BY msg.sent_at DESC, msg.id DESC LIMIT 1
) m ON true
WHERE p.owner_id = $1 AND p.merged_into IS NULL`

	oldListMergeCandidates = `SELECT a.person_id AS keep_id, b.person_id AS merge_id,
       CASE WHEN a.phone <> '' AND a.phone = b.phone THEN a.phone ELSE '' END::text AS phone,
       CASE WHEN a.email <> '' AND a.email = b.email THEN a.email ELSE '' END::text AS email,
       pa.name
FROM identity a
JOIN person pa ON pa.id = a.person_id
JOIN identity b ON b.owner_id = a.owner_id AND a.person_id < b.person_id
JOIN person pb ON pb.id = b.person_id
WHERE a.owner_id = $1
  AND ((a.phone <> '' AND a.phone = b.phone)
       OR (a.email <> '' AND a.email = b.email)
       OR lower(pa.name) = lower(pb.name))
  AND NOT EXISTS (SELECT 1 FROM merge_dismissal d
                  WHERE d.person_a = a.person_id AND d.person_b = b.person_id)
ORDER BY (a.phone <> '' AND a.phone = b.phone) OR (a.email <> '' AND a.email = b.email) DESC,
         a.id, b.id`
)

// rowsOf runs a query of before.
func rowsOf[T any](t *testing.T, e *Env, sql string, args ...any) []T {
	t.Helper()
	rows, err := e.Pool.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	return Must(pgx.CollectRows(rows, pgx.RowToStructByPos[T]))(t)
}

// firstReasons keeps the first row of each pair of persons, as the hub does. A
// phone wins over an email, and a text in place of a name is no reason.
func firstReasons(rows []db.ListMergeCandidatesRow) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rows {
		pair := r.KeepID + " " + r.MergeID
		if r.Phone != "" {
			r.Email = ""
		}
		if seen[pair] || (r.Phone+r.Email == "" && r.Name == "Telegram user") {
			continue
		}
		seen[pair] = true
		out = append(out, fmt.Sprintf("%s phone %q email %q name %q", pair, r.Phone, r.Email, r.Name))
	}
	return out
}

func TestFasterQueriesGiveTheSameRows(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	q := db.New(e.Pool)

	// Threads: one in a direct chat with a reply of the owner, one in a team
	// without the owner, one in a team with the owner, and one that is read.
	root, at := receive(t, e, carol("Which date?"))
	person := personOf(t, e, "Carol")
	sendTo(t, e, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "Monday", ReplyTo: root})
	answer := carol("Good")
	answer.ReplyTo = at.ExternalId
	receive(t, e, answer)
	g := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "slack", Title: "Launch", Members: []*v1.FakeContact{
		{Address: "U0CAROL", Name: "Carol"}, {Address: "U0DAN", Name: "Dan"},
	}}))(t).GroupId
	inGroup := func(address, name, body, replyTo string) (string, string) {
		id, at := receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: address, FromName: name, Body: body, GroupId: g, ReplyTo: replyTo})
		return id, at.ExternalId
	}
	_, first := inGroup("U0CAROL", "Carol", "Who tests?", "")
	inGroup("U0DAN", "Dan", "Not me", first)
	second, secondAt := inGroup("U0DAN", "Dan", "Who ships?", "")
	inGroup("U0CAROL", "Carol", "Tom?", secondAt)
	team := chatOf(t, e, "Launch").GetTeamId()
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: "Yes", ReplyTo: second}))(t)
	third, thirdAt := inGroup("U0CAROL", "Carol", "Lunch?", "")
	reply, _ := inGroup("U0DAN", "Dan", "Yes", thirdAt)
	Must(e.MarkRead(ctx, &v1.MarkReadRequest{Target: &v1.MarkReadRequest_ThreadId{ThreadId: third}, LastMessageId: reply}))(t)
	for _, mine := range []bool{false, true} {
		for _, unread := range []bool{false, true} {
			if unread && !mine {
				continue // The unread threads are always the ones of the owner.
			}
			want := rowsOf[struct{ ID string }](t, e, oldListThreads, hub.FirstUser, mine, unread)
			var got []string
			for _, x := range Must(q.ListThreads(ctx, db.ListThreadsParams{OwnerID: hub.FirstUser, OnlyChats: []string{}, Hidden: []string{}, Closed: []string{}}))(t) {
				if (!mine || x.Mine) && (!unread || x.Unread) {
					got = append(got, x.ID)
				}
			}
			ids := make([]string, len(want))
			for i, w := range want {
				ids[i] = w.ID
			}
			if len(ids) == 0 || !slices.Equal(got, ids) {
				t.Errorf("threads (mine %v, unread %v) = %v, before %v", mine, unread, got, ids)
			}
		}
	}
	if all := Must(q.ListThreads(ctx, db.ListThreadsParams{OwnerID: hub.FirstUser, OnlyChats: []string{}, Hidden: []string{}, Closed: []string{}}))(t); len(all) != 4 {
		t.Errorf("%d threads", len(all))
	}

	// Chats: a person on two networks, a person with a file only, a person
	// with only a message for later, and a message for a team in a direct chat.
	sam := mergedFriend(t, e)
	in := alice("")
	in.Files = []*v1.FakeFile{{Name: "a.png", MediaType: "image/png", Data: []byte("png")}}
	receive(t, e, in)
	zoe := e.Receive("telegram", "@zoe", "Zoe", "first")
	sendTo(t, e, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "tonight"})
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: zoe, Network: "telegram", Body: "later", SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t)
	e.Receive("sms", "+33600000003", "Bob", "b")
	e.Receive("sms", "+33600000003", "Bob", "for the team")
	if _, err := e.Pool.Exec(ctx, "UPDATE message SET team_id = $1 WHERE body = 'for the team'", team); err != nil {
		t.Fatal(err)
	}
	byID := func(a, b db.ListPersonChatsRow) int { return cmp.Compare(a.ID, b.ID) }
	want := rowsOf[db.ListPersonChatsRow](t, e, oldListPersonChats, hub.FirstUser)
	got := Must(q.ListPersonChats(ctx, db.ListPersonChatsParams{OwnerID: hub.FirstUser, Closed: []string{}}))(t)
	slices.SortFunc(want, byID)
	slices.SortFunc(got, byID)
	if len(want) < 5 || !slices.EqualFunc(got, want, func(a, b db.ListPersonChatsRow) bool {
		return a.LastAt.Equal(b.LastAt) && a.ID == b.ID && a.Name == b.Name && a.Body == b.Body && a.Network == b.Network && a.HasMessages == b.HasMessages && a.FromMe == b.FromMe
	}) {
		t.Errorf("chats = %+v\nbefore  %+v", got, want)
	}
	for _, c := range got {
		if (c.ID == sam && c.Body != "tonight") || (c.ID == zoe && c.Body != "first") || (c.Name == "Alice" && c.Body != "a.png") || (c.Name == "Bob" && c.Body != "b") {
			t.Errorf("chat = %+v", c)
		}
	}

	// Persons to merge: the same phone, the same email, the same phone and
	// email, the same name, and the same text in place of a name.
	for i, r := range []*v1.ReceiveRequest{
		{Network: "signal", FromAddress: "+33600000002", FromName: "Alice S"},
		{Network: "email", FromAddress: "dan@example.com", FromName: "Daniel"},
		{Network: "teams", FromAddress: "dan@example.com", FromName: "Dan T"},
		{Network: "telegram", FromAddress: "@eve", FromName: "Eve", FromPhone: "+33600000009", FromEmail: "eve@example.com"},
		{Network: "linkedin", FromAddress: "eve", FromName: "Eve L", FromPhone: "+33600000009", FromEmail: "eve@example.com"},
		{Network: "telegram", FromAddress: "@carol", FromName: "CAROL"},
		{Network: "telegram", FromAddress: "1001", FromName: "Telegram user"},
		{Network: "telegram", FromAddress: "1002", FromName: "Telegram user"},
		{Network: "instagram", FromAddress: "zoe", FromName: "Zoe"},
		{Network: "linkedin", FromAddress: "zoe", FromName: "zoe"},
	} {
		r.Body = fmt.Sprint("merge ", i)
		receive(t, e, r)
	}
	persons := map[string]string{}
	for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
		persons[c.Title] = c.GetPersonId()
	}
	Must(e.DismissMergeSuggestion(ctx, &v1.DismissMergeSuggestionRequest{PersonId: persons["Zoe"], OtherPersonId: persons["zoe"]}))(t)
	before := firstReasons(rowsOf[db.ListMergeCandidatesRow](t, e, oldListMergeCandidates, hub.FirstUser))
	now := firstReasons(Must(q.ListMergeCandidates(ctx, db.ListMergeCandidatesParams{OwnerID: hub.FirstUser, NoNames: []string{"Telegram user"}}))(t))
	if len(before) < 5 || !slices.Equal(now, before) {
		t.Errorf("persons to merge = %q\nbefore %q", now, before)
	}

	// The number of queries does not grow with the number of suggestions.
	list := func() (int, int) {
		counted, count := Counted(ctx)
		s := Must(e.Hub.ListMergeSuggestions(counted, &v1.ListMergeSuggestionsRequest{}))(t).Suggestions
		for _, x := range s {
			if x.Keep.GetName() == "" || x.Merge.GetName() == "" || len(x.Keep.Identities) == 0 || x.Reason == "" {
				t.Errorf("suggestion = %v", x)
			}
		}
		return len(s), count()
	}
	many, queries := list()
	for _, s := range Must(e.ListMergeSuggestions(ctx, &v1.ListMergeSuggestionsRequest{}))(t).Suggestions[1:] {
		Must(e.DismissMergeSuggestion(ctx, &v1.DismissMergeSuggestionRequest{PersonId: s.Keep.Id, OtherPersonId: s.Merge.Id}))(t)
	}
	if one, same := list(); many < 5 || one != 1 || same != queries {
		t.Errorf("%d suggestions need %d queries, and %d needs %d", many, queries, one, same)
	}
}

// Each open window counts the messages again and again during an import.
func TestCountOfAnImportLooksForNoFileOfEachMessage(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	first, _ := receive(t, e, carol("hello"))
	Must(e.Pool.Exec(ctx, `INSERT INTO message (id, owner_id, conversation_id, sender_identity_id, body, sent_at)
		SELECT 'copy' || n, owner_id, conversation_id, sender_identity_id, body, sent_at FROM message, generate_series(1, 500) n WHERE id = $1`, first))(t)
	account := accountOf(t, e, "slack", "")

	tx := Must(e.Pool.Begin(ctx))(t) // Postgres counts the scans of one transaction.
	defer tx.Rollback(ctx)           //nolint:errcheck // The test changes nothing.
	rows := Must(db.New(tx).CountImported(ctx, db.CountImportedParams{OwnerID: "me", Accounts: []string{account}, Hidden: []string{}, LeftIds: []string{}}))(t)
	if len(rows) != 1 || rows[0].Messages != 501 || rows[0].MessagesDone != 501 {
		t.Errorf("rows = %v", rows)
	}
	var scans int
	if err := tx.QueryRow(ctx, "SELECT seq_scan + idx_scan FROM pg_stat_xact_user_tables WHERE relname = 'attachment'").Scan(&scans); err != nil {
		t.Fatal(err)
	}
	if scans > 10 {
		t.Errorf("%d scans of the files for 501 messages", scans)
	}
}
