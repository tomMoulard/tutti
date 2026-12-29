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
	s.HidePreviews = true
	Must(e.UpdateSettings(ctx, &v1.UpdateSettingsRequest{Settings: s}))(t)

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
