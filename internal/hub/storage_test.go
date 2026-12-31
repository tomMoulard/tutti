package hub_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const passphrase = "open sesame"

// unlocked sets a passphrase and returns a context that sees the hidden chats.
func unlocked(t *testing.T, e *Env) context.Context {
	t.Helper()
	Must(e.SetPassphrase(t.Context(), &v1.SetPassphraseRequest{New: passphrase}))(t)
	return unlock(t, e)
}

func unlock(t *testing.T, e *Env) context.Context {
	t.Helper()
	token := Must(e.Unlock(t.Context(), &v1.UnlockRequest{Passphrase: passphrase}))(t).Token
	ctx, info := connect.NewClientContext(t.Context())
	info.RequestHeader().Set(hub.UnlockHeader, token)
	return ctx
}

// setOptions changes the options with the token of an unlock.
func setOptions(ctx context.Context, t *testing.T, e *Env, change func(*v1.Settings)) {
	t.Helper()
	s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	change(s)
	Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s}))(t)
}

func count(t *testing.T, e *Env, sql string, args ...any) (n int) {
	t.Helper()
	if err := e.Pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSpaceOfTheFiles(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	id, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", FromName: "Sam", Body: "look", Files: []*v1.FakeFile{{Name: "a.txt", MediaType: "text/plain", Data: []byte("12345")}}})
	var file string
	if err := e.Pool.QueryRow(ctx, "SELECT id FROM attachment WHERE message_id = $1", id).Scan(&file); err != nil {
		t.Fatal(err)
	}
	space := func() [4]int64 {
		s := Must(e.GetStorage(ctx, &v1.GetStorageRequest{}))(t)
		return [4]int64{s.Messages, s.Files, s.FileBytes, s.FreeBytes}
	}
	if got := space(); got != [4]int64{1, 0, 0, 0} {
		t.Errorf("before the download = %v", got)
	}
	Must(e.Hub.FileData(ctx, file))(t)
	// A file that the user sends has no other copy.
	if _, err := e.Pool.Exec(ctx, "INSERT INTO blob (id, data) VALUES ('mine', '123')"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Pool.Exec(ctx, "INSERT INTO attachment (id, owner_id, name, media_type, size, blob_id) VALUES ('up', 'me', 'b', 'text/plain', 3, 'mine')"); err != nil {
		t.Fatal(err)
	}
	if got := space(); got != [4]int64{1, 2, 8, 5} {
		t.Errorf("after the download = %v", got)
	}
	if got := Must(e.CleanUpFiles(ctx, &v1.CleanUpFilesRequest{}))(t).Bytes; got != 5 {
		t.Errorf("%d bytes are free", got)
	}
	if got := space(); got != [4]int64{1, 1, 3, 0} {
		t.Errorf("after the clean-up = %v", got)
	}
	if n := count(t, e, "SELECT count(*) FROM blob"); n != 1 {
		t.Errorf("%d blobs", n)
	}
	if data := Must(e.Hub.FileData(ctx, file))(t); string(data) != "12345" {
		t.Errorf("the file after the clean-up = %q", data)
	}
	EachFault(t, func() func(context.Context) error { return run1(e.Hub.GetStorage, &v1.GetStorageRequest{}) })
	EachFault(t, func() func(context.Context) error {
		Must(e.Hub.FileData(ctx, file))(t)
		return run1(e.Hub.CleanUpFiles, &v1.CleanUpFilesRequest{})
	})
}

func TestOldMessagesGoAway(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	from := func(body string) string {
		id, _ := receive(t, e, &v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", FromName: "Carol", Body: body, Files: []*v1.FakeFile{{Name: "a.txt", MediaType: "text/plain", Data: []byte("a")}}})
		return id
	}
	age := func(id string, days int) {
		t.Helper()
		if _, err := e.Pool.Exec(ctx, "UPDATE message SET sent_at = now() - make_interval(days => $2) WHERE id = $1", id, days); err != nil {
			t.Fatal(err)
		}
	}
	old, pinned, thread, fresh := from("old"), from("pinned"), from("thread"), from("fresh")
	reply := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: personOf(t, e, "Carol"), Network: "slack", Body: "reply", ReplyTo: thread}))(t).MessageId
	mine := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: personOf(t, e, "Carol"), Network: "slack", Body: "mine"}))(t).MessageId
	e.Eventually("both are sent", func() bool { return len(e.Sent()) == 2 })
	e.Eventually("both are stored", func() bool { return count(t, e, "SELECT count(*) FROM delivery WHERE status = 'sent'") == 2 })
	Must(e.PinMessage(ctx, &v1.PinMessageRequest{MessageId: pinned, Pinned: true}))(t)
	var file string
	if err := e.Pool.QueryRow(ctx, "SELECT id FROM attachment WHERE message_id = $1", old).Scan(&file); err != nil {
		t.Fatal(err)
	}
	Must(e.Hub.FileData(ctx, file))(t)
	for _, id := range []string{old, pinned, thread, mine} {
		age(id, 100)
	}
	if err := e.Hub.DeleteOld(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, "SELECT count(*) FROM message"); n != 6 {
		t.Errorf("%d messages without the option", n)
	}
	setOptions(ctx, t, e, func(s *v1.Settings) { s.KeepDays = 90 })
	rows := Must(e.Pool.Query(ctx, "SELECT id FROM message"))(t)
	left := Must(pgx.CollectRows(rows, pgx.RowTo[string]))(t)
	want := []string{pinned, thread, fresh, reply}
	slices.Sort(left)
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left = %v, want %v", left, want)
	}
	if n := count(t, e, "SELECT count(*) FROM blob"); n != 0 {
		t.Errorf("%d files of a deleted message", n)
	}

	// The network sends its history again.
	carol := connector.Contact{Address: "U0CAROL", Name: "Carol"}
	event := func(id string, days int) connector.Event {
		return connector.MessageReceived{Conversation: connector.Conversation{ID: "direct:U0CAROL", Peer: &carol}, Sender: &carol, ExternalID: id, Body: id, At: time.Now().AddDate(0, 0, -days)}
	}
	for id, days := range map[string]int{"too old": 100, "not too old": 60} {
		if err := e.Hub.Ingest(ctx, "slack", event(id, days)); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, "SELECT count(*) FROM message WHERE body LIKE '%too old'"); n != 1 {
		t.Errorf("%d messages of the history, want 1", n)
	}
	if err := e.Hub.Ingest(WithFault(ctx, 1), "slack", event("problem", 100)); err == nil {
		t.Error("a database problem loses a message")
	}
	EachFault(t, func() func(context.Context) error {
		age(from("again"), 100)
		return e.Hub.DeleteOld
	})
}

func TestOptionsOfTheHiddenChats(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	secret, _ := receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", FromName: "Sam", Body: "a secret"})
	sam := personOf(t, e, "Sam")
	bob := e.Receive("sms", "+33600000002", "Bob", "hi")
	open := unlocked(t, e)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: sam}, Flags: &v1.ChatFlags{Hidden: true}}))(t)

	// A person at an open screen cannot change the lock.
	s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings
	s.LockMinutes = 5
	_, err := e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s})
	wantCode(t, err, connect.CodePermissionDenied)
	Must(e.UpdateSettings(open, &v1.UpdateSettingsRequest{Settings: s}))(t)
	s.LockOnLeave = true
	_, err = e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s})
	wantCode(t, err, connect.CodePermissionDenied)
	s.LockOnLeave = false
	s.HidePreviews = true
	Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s}))(t)

	// "Never", and "At once", which the client does.
	for _, minutes := range []int32{-1, 0} {
		setOptions(open, t, e, func(s *v1.Settings) { s.AutoLockMinutes = minutes })
		if !Must(e.GetSettings(open, &v1.GetSettingsRequest{}))(t).Unlocked {
			t.Errorf("%d minutes lock the chats of a user who is here", minutes)
		}
	}

	forward := func(agreed bool) error {
		_, err := e.ForwardMessage(open, &v1.ForwardMessageRequest{MessageId: secret, FromHidden: agreed, Targets: []*v1.ForwardTarget{{PersonId: bob, Network: "sms"}}})
		return err
	}
	wantCode(t, forward(false), connect.CodeFailedPrecondition)
	if err := forward(true); err != nil {
		t.Error(err)
	}
	setOptions(open, t, e, func(s *v1.Settings) { s.HiddenForward = v1.HiddenForward_HIDDEN_FORWARD_ALWAYS })
	if err := forward(false); err != nil {
		t.Error(err)
	}
	setOptions(open, t, e, func(s *v1.Settings) { s.HiddenForward = v1.HiddenForward_HIDDEN_FORWARD_NEVER })
	wantCode(t, forward(true), connect.CodeFailedPrecondition)

	find := func() int {
		return len(Must(e.SearchMessages(open, &v1.SearchMessagesRequest{Query: "a secret from:sam"}))(t).Messages)
	}
	if n := find(); n != 1 {
		t.Errorf("%d results while it is open", n)
	}
	setOptions(open, t, e, func(s *v1.Settings) { s.HiddenNotInSearch = true })
	if n := find(); n != 0 {
		t.Errorf("%d results without the option", n)
	}

	// The translation of a hidden chat needs the option, and an unlock.
	setLLM(t, e, e.URL+"/fake/llm/v1", "sk-test")
	setOptions(open, t, e, func(s *v1.Settings) { s.AutoTranslate = true })
	translate := &v1.TranslateMessageRequest{MessageId: secret, Automatic: true}
	_, err = e.TranslateMessage(open, translate)
	wantCode(t, err, connect.CodePermissionDenied)
	setOptions(open, t, e, func(s *v1.Settings) { s.AssistantReadsHidden = true })
	Must(e.TranslateMessage(open, translate))(t)
	_, err = e.TranslateMessage(ctx, translate)
	wantCode(t, err, connect.CodePermissionDenied)

	// Only Bob tells the user.
	setOptions(open, t, e, func(s *v1.Settings) { s.HiddenSilent = true })
	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	stream.Receive()
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", Body: "psst"})
	receive(t, e, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000002", Body: "hello"})
	for stream.Receive() {
		if n := stream.Msg().Notification; n != nil {
			if n.Title != "Bob" {
				t.Errorf("notification = %v", n)
			}
			break
		}
	}
	_ = stream.Close()
}

func TestDeleteMyData(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	e, ctx := w.Env, t.Context()
	first, second, id := setUp(t, e)
	ana := e.As(id)
	ana.Fake.Receive(ctx, &v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", FromName: "Sam", Body: "for Ana"}) //nolint:errcheck // See the wait.
	e.Eventually("Ana has a message", func() bool { return count(t, e, "SELECT count(*) FROM message WHERE owner_id = $1", id) == 1 })

	// Each table with the data of a user is in the list.
	rows := Must(e.Pool.Query(ctx, `SELECT table_name::text FROM information_schema.columns
		WHERE column_name = 'owner_id' AND table_schema = 'public' AND table_name <> 'session'`))(t)
	tables, listed := Must(pgx.CollectRows(rows, pgx.RowTo[string]))(t), slices.Clone(hub.OwnedTables())
	slices.Sort(tables)
	slices.Sort(listed)
	if !slices.Equal(tables, listed) {
		t.Errorf("tables = %v, and the list = %v", tables, listed)
	}

	_, err := first.DeleteMyData(ctx, &v1.DeleteMyDataRequest{Password: "wrong"})
	wantCode(t, err, connect.CodePermissionDenied)
	if n := len(Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats); n == 0 {
		t.Fatal("a wrong password deletes the data")
	}
	stream := Must(e.Subscribe(ctx, &v1.SubscribeRequest{}))(t)
	stream.Receive()
	Must(first.DeleteMyData(ctx, &v1.DeleteMyDataRequest{Password: password}))(t)
	for stream.Receive() { // The end of the old hub also ends its streams.
	}
	for _, table := range hub.OwnedTables() {
		if n := count(t, e, "SELECT count(*) FROM "+table+" WHERE owner_id = 'me'"); n != 0 {
			t.Errorf("%s has %d rows", table, n)
		}
	}
	if s := Must(first.GetSession(ctx, &v1.GetSessionRequest{}))(t); s.User.GetName() != "Tom" {
		t.Errorf("session = %v", s)
	}
	Must(second.GetSession(ctx, &v1.GetSessionRequest{}))(t)
	if n := len(Must(ana.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats); n != 1 {
		t.Errorf("Ana has %d chats", n)
	}

	// The account works again, as a new one.
	me := e.As(hub.FirstUser)
	if n := len(Must(me.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats); n != 0 {
		t.Errorf("%d chats", n)
	}
	me.Receive("sms", "+33600000009", "Eve", "hello again")
}

// A chat wins over its network, and a network wins over the general rule.
func TestOldMessagesByNetworkAndByChat(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	days := func(n int32) *int32 { return &n }
	old := func(r *v1.ReceiveRequest) string {
		id, _ := receive(t, e, r)
		if _, err := e.Pool.Exec(ctx, "UPDATE message SET sent_at = now() - interval '100 days' WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	left := func() (bodies []string) {
		rows := Must(e.Pool.Query(ctx, "SELECT body FROM message ORDER BY body"))(t)
		return Must(pgx.CollectRows(rows, pgx.RowTo[string]))(t)
	}
	want := func(names ...string) {
		t.Helper()
		if got := left(); !slices.Equal(got, names) {
			t.Errorf("left = %v, want %v", got, names)
		}
	}
	group := func(network, title, address string) string {
		return Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: network, Title: title, Members: []*v1.FakeContact{{Address: address, Name: "Sam"}}}))(t).GroupId
	}
	trip := group("whatsapp", "Trip", "+33600000001")
	file := []*v1.FakeFile{{Name: "a.txt", MediaType: "text/plain", Data: []byte("12345")}}
	sms := old(&v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000001", FromName: "Sam", Body: "1 Sam", Files: file})
	old(&v1.ReceiveRequest{Network: "sms", FromAddress: "+33600000002", FromName: "Bob", Body: "2 Bob"})
	old(&v1.ReceiveRequest{Network: "slack", FromAddress: "U0CAROL", FromName: "Carol", Body: "3 Carol"})
	old(&v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000001", FromName: "Sam", GroupId: trip, Body: "4 Trip"})
	var id string
	if err := e.Pool.QueryRow(ctx, "SELECT id FROM attachment WHERE message_id = $1", sms).Scan(&id); err != nil {
		t.Fatal(err)
	}
	Must(e.Hub.FileData(ctx, id))(t)
	bob, team := personOf(t, e, "Bob"), chatOf(t, e, "Trip").GetTeamId()

	check := func(r *v1.KeepRule) [2]int64 {
		t.Helper()
		s := Must(e.GetStorage(ctx, &v1.GetStorageRequest{Check: r}))(t)
		return [2]int64{s.OldMessages, s.OldBytes}
	}
	for name, x := range map[string]struct {
		rule *v1.KeepRule
		want [2]int64
	}{
		"all": {&v1.KeepRule{Days: days(90)}, [2]int64{4, 5}}, "long": {&v1.KeepRule{Days: days(365)}, [2]int64{}},
		"always": {&v1.KeepRule{}, [2]int64{}}, "a network": {&v1.KeepRule{Network: "sms", Days: days(90)}, [2]int64{2, 5}},
		"a person": {&v1.KeepRule{PersonId: bob, Days: days(90)}, [2]int64{1, 0}},
		"a team":   {&v1.KeepRule{TeamId: team, Days: days(90)}, [2]int64{1, 0}},
	} {
		if got := check(x.rule); got != x.want {
			t.Errorf("%s: %v, want %v", name, got, x.want)
		}
	}
	want("1 Sam", "2 Bob", "3 Carol", "4 Trip")

	keep := func(target *v1.SetChatOptionsRequest, n *int32) {
		target.Options = &v1.ChatOptions{KeepDays: n}
		Must(e.SetChatOptions(ctx, target))(t)
	}
	person := &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: bob}}
	keep(person, days(0))
	setOptions(ctx, t, e, func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{"sms": {KeepDays: days(90)}} })
	want("2 Bob", "3 Carol", "4 Trip")
	// Without the rule of Bob, his network has the next one.
	if got := check(&v1.KeepRule{PersonId: bob}); got[0] != 1 {
		t.Errorf("the check without a rule = %v", got)
	}
	keep(&v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: team}}, days(90))
	want("2 Bob", "3 Carol")

	// The network sends its history again. Each message follows its own rule.
	at := time.Now().AddDate(0, 0, -100)
	event := func(network, address, name, chat string) connector.Event {
		from := connector.Contact{Address: address, Name: name}
		in := connector.Conversation{ID: chat}
		if chat == "" {
			in = connector.Conversation{ID: "direct:" + address, Peer: &from}
		}
		return connector.MessageReceived{Conversation: in, Sender: &from, ExternalID: network + name, Body: "again " + name, At: at}
	}
	for _, x := range []struct {
		network string
		event   connector.Event
	}{
		{"sms", event("sms", "+33600000001", "Sam", "")},
		{"sms", event("sms", "+33600000002", "Bob", "")},
		{"sms", event("sms", "+33600000008", "New", "")},
		{"slack", event("slack", "U0CAROL", "Carol", "")},
		{"whatsapp", event("whatsapp", "+33600000001", "Sam", trip)},
	} {
		if err := e.Hub.Ingest(ctx, x.network, x.event); err != nil {
			t.Fatal(err)
		}
	}
	want("2 Bob", "3 Carol", "again Bob", "again Carol")
	for n := 1; n <= 4; n++ {
		for _, chat := range []string{"", trip} {
			if err := e.Hub.Ingest(WithFault(ctx, n), "whatsapp", event("whatsapp", "+33600000001", "Sam", chat)); err == nil {
				t.Errorf("the problem of query %d loses a message", n)
			}
		}
	}
	keep(person, nil)
	want("3 Carol", "again Carol")

	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.GetStorage, &v1.GetStorageRequest{Check: &v1.KeepRule{TeamId: team, Days: days(90)}})
	})
	EachFault(t, func() func(context.Context) error {
		keep(person, nil)
		return run1(e.Hub.SetChatOptions, &v1.SetChatOptionsRequest{Target: person.Target, Options: &v1.ChatOptions{KeepDays: days(90)}})
	})
	if _, err := e.Pool.Exec(ctx, "UPDATE chat_flags SET options = '[]'"); err != nil {
		t.Fatal(err)
	}
	if err := e.Hub.DeleteOld(ctx); err == nil {
		t.Error("options that nobody can read delete messages")
	}
}

// A message that the user wrote to a group has no conversation, so its networks
// are the ones of its deliveries.
func TestOldMessagesThatTheUserSentToAGroup(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	days := func(n int32) *int32 { return &n }
	relay := officeTeam(t, e).Id
	members := []*v1.TeamMemberInput{{PersonId: personOf(t, e, "Alice")}, {PersonId: e.Receive("whatsapp", "+33600000004", "Dan", "d")}}
	native := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: "Duo", Members: members}))(t).Team.Id
	for _, team := range []string{native, relay} {
		Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team, Body: "mine"}))(t)
	}
	e.Eventually("each delivery is sent", func() bool {
		return count(t, e, "SELECT count(*) FROM delivery d JOIN message m ON m.id = d.message_id WHERE m.body = 'mine' AND d.status = 'sent'") == 3
	})
	if _, err := e.Pool.Exec(ctx, "UPDATE message SET sent_at = now() - interval '100 days' WHERE body = 'mine'"); err != nil {
		t.Fatal(err)
	}
	left := func(team string) int {
		return count(t, e, "SELECT count(*) FROM message WHERE body = 'mine' AND team_id = $1", team)
	}
	rules := func(all int32, networks map[string]*int32) {
		setOptions(ctx, t, e, func(s *v1.Settings) {
			s.KeepDays, s.NetworkRules = all, map[string]*v1.NetworkRules{}
			for id, n := range networks {
				s.NetworkRules[id] = &v1.NetworkRules{KeepDays: n}
			}
		})
	}
	rules(90, map[string]*int32{"whatsapp": days(0)})
	if a, b := left(native), left(relay); a != 1 || b != 1 {
		t.Errorf("WhatsApp keeps all: %d and %d messages, want 1 and 1", a, b)
	}
	// The other network of the second group keeps its messages always.
	rules(0, map[string]*int32{"whatsapp": days(90)})
	if a, b := left(native), left(relay); a != 0 || b != 1 {
		t.Errorf("WhatsApp keeps 90 days: %d and %d messages, want 0 and 1", a, b)
	}
	rules(0, map[string]*int32{"whatsapp": days(90), "slack": days(90)})
	if b := left(relay); b != 0 {
		t.Errorf("the two networks keep 90 days: %d messages, want 0", b)
	}
}

// Without their own rules, the networks follow the general one. The check tells
// what goes away.
func TestCheckWithoutTheRulesOfTheNetworks(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	always := int32(0)
	receive(t, e, carol("old"))
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.KeepDays, s.NetworkRules = 90, map[string]*v1.NetworkRules{"slack": {KeepDays: &always}}
	})
	if _, err := e.Pool.Exec(ctx, "UPDATE message SET sent_at = now() - interval '100 days'"); err != nil {
		t.Fatal(err)
	}
	for reset, want := range map[bool]int64{false: 0, true: 1} {
		r := &v1.KeepRule{ResetNetworks: reset, Network: "slack", Days: &always}
		if got := Must(e.GetStorage(ctx, &v1.GetStorageRequest{Check: r}))(t).OldMessages; got != want {
			t.Errorf("reset %v: %d messages, want %d", reset, got, want)
		}
	}
}

// A merge and its undo never give a message a shorter time.
func TestMergeKeepsTheOldMessages(t *testing.T) {
	t.Parallel()
	never, short, long := int32(0), int32(90), int32(365)
	for name, x := range map[string]struct {
		all         int32
		slack       *int32
		kept, moved *int32
		want        *int32
	}{
		"the moved chat has always":     {90, nil, nil, &never, &never},
		"the kept chat has 90 days":     {0, nil, &short, nil, &never},
		"the network of the moved chat": {90, &long, &short, nil, &long},
		"the longest of two":            {0, nil, &short, &long, &long},
		"no rule":                       {90, &long, nil, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, ctx := Start(t), t.Context()
			kept := e.Receive("sms", "+33600000001", "Sam", "one")
			moved := e.Receive("slack", "U0SAM", "Sam at work", "two")
			options := func(person string) *v1.ChatOptions {
				return Must(e.Hub.ChatOptions(ctx, person))(t)
			}
			keep := func(person string, days *int32) {
				o := options(person)
				o.KeepDays = days
				Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: person}, Options: o}))(t)
			}
			Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: kept}, Options: &v1.ChatOptions{TextPx: 22}}))(t)
			keep(kept, x.kept)
			keep(moved, x.moved)
			setOptions(ctx, t, e, func(s *v1.Settings) {
				s.KeepDays, s.NetworkRules = x.all, map[string]*v1.NetworkRules{}
				if x.slack != nil {
					s.NetworkRules["slack"] = &v1.NetworkRules{KeepDays: x.slack}
				}
			})
			same := func(when, person string, want *int32) {
				t.Helper()
				if got := options(person).KeepDays; (got == nil) != (want == nil) || got != nil && *got != *want {
					t.Errorf("%s: the days = %v, want %v", when, got, want)
				}
			}
			merge := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: moved}))(t).MergeId
			same("after the merge", kept, x.want)
			if px := options(kept).TextPx; px != 22 {
				t.Errorf("the size of the text = %d", px)
			}
			// The undo gives the rule of today, not the one from before the merge.
			keep(kept, &long)
			Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: merge}))(t)
			same("after the undo", kept, &long)
			same("after the undo", moved, &long)
		})
	}
}

// Two groups can become one chat after a merge of their people.
func TestMergeOfTwoGroupsKeepsTheOldMessages(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	never, short := int32(0), int32(90)
	kept := e.Receive("whatsapp", "+33600000001", "Sam", "one")
	moved := e.Receive("slack", "U0SAM", "Sam at work", "two")
	bob := e.Receive("whatsapp", "+33600000003", "Bob", "three")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: bob, MergePersonId: e.Receive("slack", "U0BOB", "Bob at work", "four")}))(t)
	team := func(name, person, network string, days *int32) string {
		members := []*v1.TeamMemberInput{{PersonId: person, Network: network}, {PersonId: bob, Network: network}}
		id := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: name, Members: members}))(t).Team.Id
		Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: id}, Options: &v1.ChatOptions{KeepDays: days}}))(t)
		return id
	}
	teams := []string{team("First", kept, "whatsapp", &short), team("Second", moved, "slack", &never)}
	same := func(when string) {
		t.Helper()
		for _, id := range teams {
			if got := Must(e.Hub.ChatOptions(ctx, id))(t).KeepDays; got == nil || *got != 0 {
				t.Errorf("%s: the days = %v, want 0", when, got)
			}
		}
	}
	merge := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: moved}))(t).MergeId
	same("after the merge")
	Must(e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: merge}))(t)
	same("after the undo")

	EachFault(t, func() func(context.Context) error {
		return func(ctx context.Context) error {
			r, err := e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: moved})
			if err != nil {
				return err
			}
			_, err = e.UndoMerge(t.Context(), &v1.UndoMergeRequest{MergeId: r.MergeId})
			return err
		}
	})
	EachFault(t, func() func(context.Context) error {
		id := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: kept, MergePersonId: moved}))(t).MergeId
		return func(ctx context.Context) error {
			err := run1(e.UndoMerge, &v1.UndoMergeRequest{MergeId: id})(ctx)
			if err != nil {
				Must(e.UndoMerge(t.Context(), &v1.UndoMergeRequest{MergeId: id}))(t)
			}
			return err
		}
	})
}

// A part of a chat keeps the time of the chat, and a group that joins another
// chat keeps the longest one.
func TestSplitAndTeamChangeKeepTheOldMessages(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	never, short := int32(0), int32(90)
	keep := func(o *v1.SetChatOptionsRequest, days *int32) {
		o.Options = &v1.ChatOptions{KeepDays: days}
		Must(e.SetChatOptions(ctx, o))(t)
	}
	same := func(when, chat string) {
		t.Helper()
		if got := Must(e.Hub.ChatOptions(ctx, chat))(t).KeepDays; got == nil || *got != never {
			t.Errorf("%s: the days = %v, want %d", when, got, never)
		}
	}
	sam := e.Receive("whatsapp", "+33600000001", "Sam", "one")
	work := e.Receive("slack", "U0SAM", "Sam at work", "two")
	person := func(id string) *v1.SetChatOptionsRequest {
		return &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: id}}
	}
	keep(person(work), &short)
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: sam, MergePersonId: work}))(t)
	keep(person(sam), &never)
	split := &v1.SplitPersonRequest{PersonId: sam, IdentityId: identity(t, e, sam, "slack")}
	same("the person of a merge", Must(e.SplitPerson(ctx, split))(t).PersonId)

	bob := e.Receive("whatsapp", "+33600000003", "Bob", "three")
	lea := e.Receive("whatsapp", "+33600000005", "Lea", "four")
	team := func(name string, days *int32, people ...string) string {
		var members []*v1.TeamMemberInput
		for _, id := range people {
			members = append(members, &v1.TeamMemberInput{PersonId: id, Network: "whatsapp"})
		}
		id := Must(e.CreateTeam(ctx, &v1.CreateTeamRequest{Name: name, Members: members}))(t).Team.Id
		keep(&v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_TeamId{TeamId: id}}, days)
		return id
	}
	pair, all := team("Pair", &short, sam, bob), team("All", &never, sam, bob, lea)
	Must(e.ChangeTeam(ctx, &v1.ChangeTeamRequest{TeamId: all, Change: &v1.ChangeTeamRequest_RemoveIdentityId{RemoveIdentityId: identity(t, e, lea, "whatsapp")}}))(t)
	same("the first group", pair)
	same("the group that joined it", all)
}
