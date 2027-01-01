package hub_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// older puts a message in the history of the SMS network.
func older(t *testing.T, e *Env, from, body string, days int32) {
	t.Helper()
	Must(e.Fake.Receive(t.Context(), &v1.ReceiveRequest{Network: "sms", FromAddress: from, Body: body, DaysAgo: days}))(t)
}

func rules(ctx context.Context, t *testing.T, e *Env, network string, r *v1.NetworkRules) {
	t.Helper()
	setOptions(ctx, t, e, func(s *v1.Settings) { s.NetworkRules = map[string]*v1.NetworkRules{network: r} })
}

func accountIn(t *testing.T, e *Env, id string) *v1.Account {
	t.Helper()
	for _, a := range Must(e.ListAccounts(t.Context(), &v1.ListAccountsRequest{}))(t).Accounts {
		if a.Id == id {
			return a
		}
	}
	t.Fatalf("no account %s", id)
	return nil
}

func TestNameAndNewChats(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	Must(e.Fake.AddAccount(ctx, &v1.AddAccountRequest{Network: "email", Address: "me@work.example"}))(t)
	home, office := accountOf(t, e, "email", ""), accountOf(t, e, "email", "me@work.example")
	if !accountIn(t, e, home).NewChats || accountIn(t, e, office).NewChats {
		t.Error("the oldest account is not the one for new chats")
	}
	name := " Work "
	Must(e.UpdateAccount(ctx, &v1.UpdateAccountRequest{AccountId: home, NewChats: true}))(t)
	Must(e.UpdateAccount(ctx, &v1.UpdateAccountRequest{AccountId: office, Name: &name, NewChats: true}))(t)
	check := func() {
		t.Helper()
		if a := accountIn(t, e, office); a.Name != "Work" || !a.NewChats || accountIn(t, e, home).NewChats {
			t.Errorf("account = %v", a)
		}
	}
	check()
	person := e.Receive("sms", "+33600000001", "Sam", "hi")
	mail := e.Receive("email", "sam@example.com", "Sam", "to home")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: mail}))(t)
	// A chat stays on the account that got its last message.
	if c := chat(t, e, person); c.DefaultAccounts["email"] != home {
		t.Errorf("accounts = %v", c.DefaultAccounts)
	}
	other := e.Receive("sms", "+33600000002", "Eve", "hi")
	if c := chat(t, e, other); c.DefaultAccounts["email"] != office {
		t.Errorf("accounts of a new chat = %v", c.DefaultAccounts)
	}
	for _, n := range Must(e.ListNetworks(ctx, &v1.ListNetworksRequest{}))(t).Networks {
		if n.Id == "email" && (n.Accounts[0].Id != office || n.Accounts[0].Name != "Work" || n.Accounts[1].Name != "") {
			t.Errorf("accounts = %v", n.Accounts)
		}
	}
	e.Restart()
	Must(e.Fake.AddAccount(ctx, &v1.AddAccountRequest{Network: "email", Address: "me@work.example"}))(t)
	check()
	none := ""
	Must(e.UpdateAccount(ctx, &v1.UpdateAccountRequest{AccountId: office, Name: &none}))(t)
	if a := accountIn(t, e, office); a.Name != "" || !a.NewChats {
		t.Errorf("account = %v", a)
	}
}

func TestWorkspaceOfAnAccount(t *testing.T) {
	t.Parallel()
	e := Start(t)
	want := map[string]string{"slack": "Northlight", "teams": "Halden AG"}
	for _, n := range Must(e.ListNetworks(t.Context(), &v1.ListNetworksRequest{}))(t).Networks {
		for _, a := range n.Accounts {
			if a.Workspace != want[n.Id] {
				t.Errorf("%s: workspace = %q, want %q", n.Id, a.Workspace, want[n.Id])
			}
			delete(want, n.Id)
		}
	}
	if len(want) != 0 {
		t.Errorf("no account of %v", want)
	}
}

func TestOrderAndHiddenNetworks(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := mergedFriend(t, e)
	first := chat(t, e, person)
	last := first.DefaultNetwork
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.NetworkOrder = []string{"slack", "sms"}
		s.NetworkRules = map[string]*v1.NetworkRules{last: {HideInComposer: true, Signature: " Sam "}}
	})
	networks := Must(e.ListNetworks(ctx, &v1.ListNetworksRequest{}))(t).Networks
	if networks[0].Id != "slack" || networks[1].Id != "sms" || networks[2].Id != "whatsapp" {
		t.Errorf("order = %v", networks)
	}
	if a := Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts; a[0].Network != "slack" || a[1].Network != "sms" {
		t.Errorf("order = %v", a)
	}
	i := slices.IndexFunc(networks, func(n *v1.Network) bool { return n.Id == last })
	if !networks[i].HideInComposer || networks[i].Signature != "Sam" {
		t.Errorf("network = %v", networks[i])
	}
	if got := chat(t, e, person).DefaultNetwork; got == last || got == "" {
		t.Errorf("the default network is %q", got)
	}
	if got := chat(t, e, person, last).DefaultNetwork; got != last {
		t.Errorf("with the filter, the default network is %q", got)
	}
	// Without a different network, the hidden one stays.
	only := e.Receive(last, "+33600000404", "Zoe", "hi")
	if got := chat(t, e, only).DefaultNetwork; got != last {
		t.Errorf("the only network is %q", got)
	}
}

func TestSignature(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	team, _, _ := relayTeam(t, e)
	sam := e.Receive("sms", "+33600000009", "Sam", "hello")
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"sms": {Signature: "Tom, Paris\n"}, "slack": {Signature: "Paris"}}
	})
	n := len(e.Sent())
	next := func() string {
		t.Helper()
		var all []string
		e.Eventually("a send", func() bool { all = e.Sent(); return len(all) > n })
		n++
		return all[n-1]
	}
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "yes"}))(t)
	if got := next(); !strings.HasSuffix(got, "yes\n\nTom, Paris") {
		t.Errorf("sent %q", got)
	}
	c := chat(t, e, sam)
	if bodies(c.Messages) != "hello|yes" {
		t.Errorf("chat = %s", bodies(c.Messages))
	}
	// A copy of the text of a different person has no signature.
	Must(e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: c.Messages[0].Id, Targets: []*v1.ForwardTarget{{PersonId: sam, Network: "sms"}}}))(t)
	if got := next(); strings.Contains(got, "Paris") {
		t.Errorf("forwarded %q", got)
	}
	// The user changes a message that waits.
	later := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Body: "a", SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: later, Body: "b", SendNow: true}))(t)
	if got := next(); !strings.HasSuffix(got, "b\n\nTom, Paris") {
		t.Errorf("sent %q", got)
	}
	// In a team, each network has its own signature. A copy of the message of a
	// member has none.
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Body: "to all"}))(t)
	for range 3 {
		if got := next(); strings.Contains(got, "Paris") == strings.HasPrefix(got, "whatsapp:") {
			t.Errorf("sent %q", got)
		}
	}
	e.Receive("sms", "+33600000003", "Bob", "#trip from Bob")
	for range 2 {
		if got := next(); strings.Contains(got, "Paris") {
			t.Errorf("a copy of the message of a member = %q", got)
		}
	}
}

func TestEditKeepsTheSignature(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	write := func() string {
		return say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "at nien"}).Id
	}
	plain := write()
	rules(ctx, t, e, "whatsapp", &v1.NetworkRules{Signature: "Tom, Paris"})
	signed := write()
	rules(ctx, t, e, "whatsapp", &v1.NetworkRules{Signature: "Tom, Rome"})
	for _, id := range []string{plain, signed, signed} {
		Must(e.EditMessage(ctx, &v1.EditMessageRequest{MessageId: id, Body: "at nine"}))(t)
	}
	Must(e.EditMessage(ctx, &v1.EditMessageRequest{MessageId: signed, Body: "at ten"}))(t)
	const to = "whatsapp edit direct:+33600000002 "
	want := to + "at nine|" + to + "at nine\n\nTom, Paris|" + to + "at ten\n\nTom, Paris"
	if got := strings.Join(signals(t, e), "|"); got != want {
		t.Errorf("signals = %q", got)
	}
	if m := byID(t, e, signed); m.Body != "at ten" {
		t.Errorf("message = %v", m)
	}
}

// The user changes a message in the app of the network. Its signature stays
// out of Tutti, also after the option changed.
func TestNetworkEditKeepsTheSignature(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("whatsapp", "+33600000002", "Alice", "hi")
	rules(ctx, t, e, "whatsapp", &v1.NetworkRules{Signature: "Tom, Paris"})
	sent := sendTo(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "at nien"})
	rules(ctx, t, e, "whatsapp", &v1.NetworkRules{Signature: "Tom, Rome"})
	for _, c := range []struct{ body, want string }{
		{"at nine\n\nTom, Paris", "at nine"},
		{"at ten\n\nTom, Paris", "at ten"},
		{"at noon", "at noon"}, // The user removed it there.
		{"at one", "at one"},
	} {
		err := e.Hub.Ingest(ctx, "whatsapp", connector.MessageEdited{ConversationID: sent.ConversationId, ExternalID: sent.ExternalId, Body: c.body, At: time.Now()})
		if m := last(t, e, person); err != nil || m.Body != c.want || !m.Edited {
			t.Errorf("message = %v, %v", m, err)
		}
	}
}

func TestBrokenAccount(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	id := accountOf(t, e, "telegram", "")
	is := func(state v1.AccountState) func() bool {
		return func() bool { return accountIn(t, e, id).State == state }
	}
	const on, failed = v1.AccountState_ACCOUNT_STATE_CONNECTED, v1.AccountState_ACCOUNT_STATE_FAILED
	e.Eventually("a connection", is(on))
	Must(e.RetryAccount(ctx, &v1.RetryAccountRequest{AccountId: id}))(t) // It does nothing now.
	since := accountIn(t, e, id).LastSync.AsTime()
	if since.IsZero() || !accountIn(t, e, id).CanImport {
		t.Errorf("account = %v", accountIn(t, e, id))
	}
	e.Receive("telegram", "@sam", "Sam", "hi")
	if at := accountIn(t, e, id).LastSync.AsTime(); !at.After(since) {
		t.Errorf("last sync = %v, then %v", since, at)
	}
	set := func(problem string, out bool) {
		t.Helper()
		Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "telegram", LinkError: problem, SignedOut: out}))(t)
	}
	set("no answer", false)
	e.Eventually("a problem", is(failed))
	if a := accountIn(t, e, id); a.SignedOut || a.Error != "no answer" || a.LastSync == nil {
		t.Errorf("account = %v", a)
	}
	set("", false)
	Must(e.RetryAccount(ctx, &v1.RetryAccountRequest{AccountId: id}))(t)
	e.Eventually("a new connection", is(on))
	set("a new phone", true)
	e.Eventually("the end of the session", is(failed))
	if a := accountIn(t, e, id); !a.SignedOut {
		t.Errorf("account = %v", a)
	}
	set("", false)
	Must(e.RetryAccount(ctx, &v1.RetryAccountRequest{AccountId: id}))(t)
	e.Eventually("the connection after the login", is(on))
	if accountIn(t, e, id).SignedOut {
		t.Error("the account is still signed out")
	}
}

func TestOlderMessages(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	const number = "+33600000001"
	sam := e.Receive("sms", number, "Sam", "new")
	for i, body := range []string{"6", "5", "4", "3", "2", "1"} {
		older(t, e, number, body, int32(40+i)) //nolint:gosec // A small number.
	}
	before := Must(e.ListActivity(ctx, &v1.ListActivityRequest{}))(t).String()
	load := func(want string, more bool) {
		t.Helper()
		Must(e.LoadOlderMessages(ctx, &v1.LoadOlderMessagesRequest{PersonId: sam}))(t)
		c := chat(t, e, sam)
		if bodies(c.Messages) != want || c.HasOlder != more {
			t.Errorf("chat = %s, more %v", bodies(c.Messages), c.HasOlder)
		}
		for _, m := range c.Messages[:len(c.Messages)-1] {
			if m.Unread {
				t.Errorf("the old message %q is unread", m.Body)
			}
		}
	}
	if !chat(t, e, sam).HasOlder {
		t.Error("the chat has no older messages")
	}
	load("4|5|6|new", true)
	load("1|2|3|4|5|6|new", false)
	load("1|2|3|4|5|6|new", false)
	if after := Must(e.ListActivity(ctx, &v1.ListActivityRequest{}))(t).String(); after != before {
		t.Errorf("the activity changed: %s", after)
	}

	// The user keeps the messages of 30 days, so an older one does not come back.
	eve := e.Receive("sms", "+33600000002", "Eve", "new")
	older(t, e, "+33600000002", "old", 60)
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", LinkError: "off"}))(t)
	_, err := e.LoadOlderMessages(ctx, &v1.LoadOlderMessagesRequest{PersonId: eve})
	wantCode(t, err, connect.CodeUnavailable)
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms"}))(t)
	if _, err := e.Pool.Exec(ctx, "UPDATE conversation SET older_at = now() - interval '50 days'"); err != nil {
		t.Fatal(err)
	}
	setOptions(ctx, t, e, func(s *v1.Settings) { s.KeepDays = 40 })
	if chat(t, e, eve).HasOlder {
		t.Error("the chat offers messages that the user does not keep")
	}
	// The time of a chat wins over the time for all.
	always := int32(0)
	Must(e.SetChatOptions(ctx, &v1.SetChatOptionsRequest{Target: &v1.SetChatOptionsRequest_PersonId{PersonId: eve}, Options: &v1.ChatOptions{KeepDays: &always}}))(t)
	if !chat(t, e, eve).HasOlder {
		t.Error("the chat does not offer the messages that it keeps")
	}
}

// An old message of a relay team never leaves again.
func TestOlderMessagesOfATeamStay(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	team, _, _ := relayTeam(t, e)
	n := len(e.Sent())
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "Club", Members: []*v1.FakeContact{{Address: "+33600000005", Name: "Lea"}}}))(t).GroupId
	say := func(body string, days int32) {
		Must(e.Fake.Receive(ctx, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000005", FromName: "Lea", GroupId: group, Body: body, DaysAgo: days}))(t)
	}
	say("new", 0)
	say("old", 90)
	var id string
	e.Eventually("the group", func() bool {
		return e.Pool.QueryRow(ctx, "SELECT id FROM team WHERE name = 'Club'").Scan(&id) == nil
	})
	if c := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: id}))(t); !c.HasOlder {
		t.Error("the group has no older messages")
	}
	// The group gets a second leg, as a relay has.
	for _, q := range []string{
		"UPDATE team SET mode = 'relay' WHERE id = $1",
		"INSERT INTO team_leg (owner_id, team_id, conversation_id) SELECT owner_id, $1, conversation_id FROM team_leg WHERE team_id = '" + team.Id + "'",
	} {
		if _, err := e.Pool.Exec(ctx, q, id); err != nil {
			t.Fatal(err)
		}
	}
	Must(e.LoadOlderMessages(ctx, &v1.LoadOlderMessagesRequest{TeamId: id}))(t)
	c := Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: id}))(t)
	if bodies(c.Messages) != "old|new" || c.HasOlder {
		t.Errorf("chat = %s, more %v", bodies(c.Messages), c.HasOlder)
	}
	if copies := count(t, e, "SELECT count(*) FROM delivery d JOIN message m ON m.id = d.message_id WHERE m.body = 'old'"); copies != 0 || len(e.Sent()) != n {
		t.Errorf("%d copies of an old message, sent %v", copies, e.Sent()[n:])
	}
}

func TestImportOlderMessages(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := e.Receive("sms", "+33600000001", "Sam", "new")
	for _, days := range []int32{80, 100, 200, 300, 340, 500, 600, 700, 800} {
		older(t, e, "+33600000001", time.Duration(days).String(), days)
	}
	older(t, e, "+33600000003", "a chat that ended", 200)
	has := func(want string) func() bool {
		return func() bool { return bodies(chat(t, e, sam).Messages) == want }
	}
	readOnlyAMonth(ctx, t, e, "sms")
	time.Sleep(100 * time.Millisecond)
	if !has("new")() {
		t.Fatal("the old messages came without the option")
	}
	id := accountOf(t, e, "sms", "")
	rules(ctx, t, e, "sms", &v1.NetworkRules{ImportDays: 365})
	// The page that has the first day of the period comes completely. Where it
	// ends depends on the messages that the network gave before the import.
	period := func() bool {
		got := bodies(chat(t, e, sam).Messages)
		return strings.HasSuffix(got, "|500ns|340ns|300ns|200ns|100ns|80ns|new") || got == "500ns|340ns|300ns|200ns|100ns|80ns|new"
	}
	e.Eventually("the old messages", period)
	e.Eventually("the end of the import", func() bool { return count(t, e, "SELECT imported_days FROM account WHERE id = $1", id) == 365 })
	if n := len(Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats); n != 2 {
		t.Errorf("%d chats", n)
	}
	before := bodies(chat(t, e, sam).Messages)
	if strings.Contains(before, "800ns") {
		t.Errorf("a page after the period came: %s", before)
	}
	e.Restart() // The import does not start again.
	time.Sleep(100 * time.Millisecond)
	if !has(before)() {
		t.Errorf("chat = %s", bodies(chat(t, e, sam).Messages))
	}
}

func TestImportStopsAfterProblems(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000001", "Sam", "new")
	older(t, e, "+33600000001", "the database refuses this \x00", 100)
	readOnlyAMonth(ctx, t, e, "sms")
	id := accountOf(t, e, "sms", "")
	rules(ctx, t, e, "sms", &v1.NetworkRules{ImportDays: 90})
	e.Eventually("the end of the import", func() bool {
		return count(t, e, "SELECT imported_days FROM account WHERE id = $1", id) == 90
	})
}

// The user selects a long period by mistake, and changes it before the end.
func TestImportFollowsAShorterPeriod(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	link := func(problem string) {
		for _, network := range []string{"sms", "telegram"} {
			Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: network, LinkError: problem}))(t)
		}
	}
	set := func(sms, telegram int32) {
		setOptions(ctx, t, e, func(s *v1.Settings) {
			s.NetworkRules = map[string]*v1.NetworkRules{"sms": {ImportDays: sms}, "telegram": {ImportDays: telegram}}
		})
	}
	sam, zoe := e.Receive("sms", "+33600000001", "Sam", "new"), e.Receive("telegram", "@zoe", "Zoe", "new")
	older(t, e, "+33600000001", "80 days", 80)
	older(t, e, "+33600000001", "400 days", 400)
	Must(e.Fake.Receive(ctx, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@zoe", Body: "old", DaysAgo: 400}))(t)
	readOnlyAMonth(ctx, t, e, "sms", "telegram")
	link("off")
	set(5*365, 5*365)
	set(90, 30)
	link("")
	id := accountOf(t, e, "sms", "")
	e.Eventually("the end of the import", func() bool { return count(t, e, "SELECT imported_days FROM account WHERE id = $1", id) > 30 })
	if n := count(t, e, "SELECT imported_days FROM account WHERE id = $1", id); n != 90 {
		t.Errorf("the import read %d days", n)
	}
	if got := bodies(chat(t, e, sam).Messages); !strings.HasSuffix(got, "80 days|new") {
		t.Errorf("chat = %s", got)
	}
	telegram := accountOf(t, e, "telegram", "")
	e.Eventually("the connection", func() bool { return accountIn(t, e, telegram).State == v1.AccountState_ACCOUNT_STATE_CONNECTED })
	time.Sleep(100 * time.Millisecond)
	if got := bodies(chat(t, e, zoe).Messages); got != "new" {
		t.Errorf("chat = %s", got)
	}
}

// An old reaction is only a part of the history.
func TestOldReactionIsQuiet(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := e.Receive("telegram", "@sam", "Sam", "hi")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "telegram", Body: "yes"}))(t)
	e.Eventually("a send", func() bool { return len(e.Sent()) == 1 })
	var conv, id string
	e.Eventually("the ID of the message", func() bool {
		return e.Pool.QueryRow(ctx, "SELECT c.external_id, d.external_id FROM delivery d JOIN conversation c ON c.id = d.conversation_id WHERE d.external_id IS NOT NULL").Scan(&conv, &id) == nil
	})
	react := func(emoji string, days int) {
		t.Helper()
		if err := e.Hub.Ingest(ctx, "telegram", connector.ReactionChanged{
			ConversationID: conv, ExternalID: id, From: &connector.Contact{Address: "@sam", Name: "Sam"}, Emoji: emoji, At: time.Now().AddDate(0, 0, -days),
		}); err != nil {
			t.Fatal(err)
		}
	}
	const activity = "SELECT count(*) FROM activity WHERE kind = 'reaction'"
	react("👍", 60)
	if n := count(t, e, activity); n != 0 {
		t.Errorf("%d activities for an old reaction", n)
	}
	if m := last(t, e, sam); len(m.Reactions) != 1 {
		t.Errorf("reactions = %v", m.Reactions)
	}
	react("🎉", 1)
	if n := count(t, e, activity); n != 1 {
		t.Errorf("%d activities for a new reaction", n)
	}
}

// The text of a different person never gets the signature of the user, also
// when the forward does not name the author.
func TestForwardStaysWithoutSignature(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	eve := mergedFriend(t, e)
	sam := e.Receive("sms", "+33600000009", "Sam", "from Sam")
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.UndoSendSeconds = 10
		s.NetworkRules = map[string]*v1.NetworkRules{"sms": {Signature: strings.Repeat("é", 250)}, "whatsapp": {Signature: "Paris"}}
	})
	source := chat(t, e, sam).Messages[0].Id
	forward := func(network string) {
		t.Helper()
		Must(e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: source, Targets: []*v1.ForwardTarget{{PersonId: eve, Network: network}}}))(t)
	}
	forward("sms")
	var waits string
	if err := e.Pool.QueryRow(ctx, "SELECT id FROM message WHERE scheduled_at IS NOT NULL").Scan(&waits); err != nil {
		t.Fatal(err)
	}
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: waits, Body: "changed", SendNow: true}))(t)
	e.Eventually("the changed text", func() bool { return slices.Equal(e.Sent(), []string{"sms:changed"}) })

	setOptions(ctx, t, e, func(s *v1.Settings) { s.UndoSendSeconds = 0 })
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "whatsapp", SendError: "offline"}))(t)
	forward("whatsapp")
	e.Eventually("failure", func() bool {
		return last(t, e, eve).Deliveries[0].Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED
	})
	Must(e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: last(t, e, eve).Deliveries[0].Id, Network: "sms"}))(t)
	e.Eventually("the same text", func() bool { return len(e.Sent()) == 2 })
	if got := e.Sent()[1]; got != "sms:from Sam" {
		t.Errorf("sent %q", got)
	}
}
