package hub_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

const (
	importDone    = v1.ImportState_IMPORT_STATE_DONE
	importRunning = v1.ImportState_IMPORT_STATE_RUNNING
	importPaused  = v1.ImportState_IMPORT_STATE_PAUSED
	importWaiting = v1.ImportState_IMPORT_STATE_WAITING
)

// importOf returns the import of a network, or nil when it is not in the list.
func importOf(ctx context.Context, t *testing.T, e *Env, network string) *v1.NetworkImport {
	t.Helper()
	for _, n := range Must(e.ListImports(ctx, &v1.ListImportsRequest{}))(t).Imports {
		if n.Network == network {
			return n
		}
	}
	return nil
}

func TestImportTellsItsProgressAndCanPause(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000001", "Sam", "new")
	older(t, e, "+33600000001", "old", 100)
	if n := importOf(ctx, t, e, "sms"); n.State != importDone || n.Label != "SMS" || n.Messages != 1 || n.Chats != 1 || n.ChatsDone != 1 {
		t.Errorf("at the start: %v", n)
	}
	period := func(days int32, pause bool) {
		t.Helper()
		setOptions(ctx, t, e, func(s *v1.Settings) {
			s.PauseImport, s.NetworkRules = pause, map[string]*v1.NetworkRules{"sms": {ImportDays: days}}
		})
	}
	period(100*365, true)
	time.Sleep(300 * time.Millisecond) // Longer than a complete import of a test.
	if n := importOf(ctx, t, e, "sms"); n.State != importPaused || n.Messages != 1 || n.Chats != 1 || n.ChatsDone != 0 {
		t.Errorf("while the import is paused: %v", n)
	}
	period(100*365, false)
	if n := importOf(ctx, t, e, "sms"); n.State != importRunning {
		t.Errorf("after the pause: %v", n)
	}
	e.Eventually("the end of the import", func() bool { return importOf(ctx, t, e, "sms").State == importDone })
	n := importOf(ctx, t, e, "sms")
	if age := time.Since(n.Oldest.AsTime()).Hours() / 24; n.Messages != 2 || n.ChatsDone != 1 || age < 99 || age > 101 {
		t.Errorf("at the end: %v, %f days", n, age)
	}
}

// readOnlyAMonth starts the hub again with the period of one month for some
// networks, and with the messages of one month.
func readOnlyAMonth(ctx context.Context, t *testing.T, e *Env, networks ...string) {
	t.Helper()
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{}
		for _, network := range networks {
			s.NetworkRules[network] = &v1.NetworkRules{ImportDays: 30}
		}
	})
	Must(e.Pool.Exec(ctx, "UPDATE account SET imported_days = 30 WHERE network = ANY($1)", networks))(t)
	e.Restart()
}

// A user who selects nothing gets the messages of a year.
func TestImportReadsAYearAtTheStart(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := e.Receive("sms", "+33600000001", "Sam", "new")
	older(t, e, "+33600000001", "100 days", 100)
	older(t, e, "+33600000001", "500 days", 500)
	readOnlyAMonth(ctx, t, e, "sms")
	period := func() int { return count(t, e, "SELECT imported_days FROM account WHERE network = 'sms'") }
	time.Sleep(300 * time.Millisecond) // Longer than a complete import of a test.
	if n := importOf(ctx, t, e, "sms"); n.State != importDone || n.Messages != 1 || period() != 30 {
		t.Errorf("with the period of a month: %v, %d days", n, period())
	}
	setOptions(ctx, t, e, func(s *v1.Settings) { s.NetworkRules = nil })
	e.Eventually("the end of the import", func() bool { return period() == 365 })
	if got := bodies(chat(t, e, sam).Messages); !strings.HasSuffix(got, "100 days|new") {
		t.Errorf("chat = %s", got)
	}
}

// Before the update, a user who selected nothing got a month.
func TestTheUpdateKeepsTheMonthOfAnAccount(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"sms": {Signature: "Tom"}, "telegram": {ImportDays: 90}}
	})
	migrateAgain(t, e, "import_month")
	rules := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings.NetworkRules
	for network, want := range map[string]int32{"sms": 30, "email": 30, "telegram": 90, "signal": 0} {
		if got := rules[network].GetImportDays(); got != want {
			t.Errorf("%s reads %d days, not %d", network, got, want)
		}
	}
	if rules["sms"].GetSignature() != "Tom" {
		t.Errorf("the update changed a different rule: %v", rules["sms"])
	}
}

// holdImport makes the import wait at the end of the chat with the number 2,
// while a transaction has the lock 1. The chat with the number 3 fails.
const holdImport = `
CREATE FUNCTION hold() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
    CASE (SELECT address FROM identity WHERE id = NEW.identity_id)
        WHEN '+33600000002' THEN PERFORM pg_advisory_xact_lock(1);
        WHEN '+33600000003' THEN RAISE 'the network is busy';
        ELSE
    END CASE;
    RETURN NEW;
END $$;
CREATE TRIGGER hold BEFORE UPDATE OF older_done ON conversation FOR EACH ROW EXECUTE FUNCTION hold()`

// hold starts holdImport, and returns the end of the wait.
func hold(ctx context.Context, t *testing.T, e *Env) (goOn func()) {
	t.Helper()
	Must(e.Pool.Exec(ctx, holdImport))(t)
	held := Must(e.Pool.Begin(ctx))(t)
	Must(held.Exec(ctx, "SELECT pg_advisory_xact_lock(1)"))(t)
	goOn = sync.OnceFunc(func() { _ = held.Rollback(context.WithoutCancel(ctx)) })
	t.Cleanup(goOn)
	return goOn
}

func TestFailedChatTellsNoTime(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000002", "Bob", "new")
	e.Receive("sms", "+33600000003", "Zoe", "newer")
	older(t, e, "+33600000002", "old", 100)
	older(t, e, "+33600000003", "old", 100)
	goOn := hold(ctx, t, e)
	rules(ctx, t, e, "sms", &v1.NetworkRules{ImportDays: 100 * 365})
	e.Eventually("the second chat", func() bool {
		return count(t, e, `SELECT count(*) FROM pg_locks l JOIN pg_database d ON d.oid = l.database
			WHERE d.datname = current_database() AND l.locktype = 'advisory' AND NOT l.granted`) == 1
	})
	if n := importOf(ctx, t, e, "sms"); n.ChatsDone != 0 || n.MinutesLeft != 0 {
		t.Errorf("after a failed chat: %v", n)
	}
	goOn()
	e.Eventually("the end of the import", func() bool { return importOf(ctx, t, e, "sms").State == importDone })
}

func TestImportTellsTheTimeAndTheSpaceThatAreLeft(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	// The import begins with the chat that has the newer messages.
	e.Receive("sms", "+33600000002", "Bob", "new")
	e.Receive("sms", "+33600000001", "Sam", "newer")
	older(t, e, "+33600000002", "old", 100)
	older(t, e, "+33600000001", "old", 100)
	e.Receive("telegram", "@zoe", "Zoe", "hello")
	imports := func() *v1.ListImportsResponse { return Must(e.ListImports(ctx, &v1.ListImportsRequest{}))(t) }
	if r := imports(); r.BytesAbout == 0 {
		t.Errorf("no space at the start: %v", r)
	}

	goOn := hold(ctx, t, e)
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"sms": {ImportDays: 100 * 365}}
	})
	if r := imports(); r.BytesAbout != 0 {
		t.Errorf("a space without a complete chat: %v", r)
	}
	e.Eventually("the first complete chat", func() bool { return importOf(ctx, t, e, "sms").MinutesLeft == 1 })
	r := imports()
	last := r.Imports[len(r.Imports)-1]
	if last.Network != "sms" || last.ChatsDone != 1 || last.MessagesAbout != 4 || r.BytesAbout == 0 {
		t.Errorf("after one chat: %v", r)
	}

	goOn()
	e.Eventually("the end of the import", func() bool { return importOf(ctx, t, e, "sms").State == importDone })
	if n := importOf(ctx, t, e, "sms"); n.MinutesLeft != 0 || n.MessagesAbout != 4 {
		t.Errorf("at the end: %v", n)
	}
}

// The connector gives the first messages, so nobody knows how many chats come,
// and a pause does not stop them.
func TestFirstMessagesAreAnImport(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Receive("sms", "+33600000001", "Sam", "new")
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms", LinkError: "off"}))(t)
	if _, err := e.Pool.Exec(ctx, "UPDATE account SET imported_days = 0 WHERE network = 'sms'"); err != nil {
		t.Fatal(err)
	}
	e.Restart()
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.PauseImport, s.NetworkRules = true, map[string]*v1.NetworkRules{"sms": {ImportDays: 30}}
	})
	e.Eventually("the wait for the network", func() bool { return importOf(ctx, t, e, "sms").State == importWaiting })
	if n := importOf(ctx, t, e, "sms"); n.Messages != 1 || n.Chats != 0 {
		t.Errorf("without a connection: %v", n)
	}
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "sms"}))(t)
	e.Eventually("the end of the first messages", func() bool { return importOf(ctx, t, e, "sms").State == importDone })
	if days := count(t, e, "SELECT imported_days FROM account WHERE network = 'sms'"); days != 30 {
		t.Errorf("Tutti has %d days", days)
	}
}

// Without a chat, nothing is left to ask for. The period is still not complete.
func TestPausedImportWithoutAChatIsNotDone(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.PauseImport, s.NetworkRules = true, map[string]*v1.NetworkRules{"sms": {ImportDays: 100 * 365}}
	})
	time.Sleep(400 * time.Millisecond) // Longer than a complete import of a test.
	if n := importOf(ctx, t, e, "sms"); n.State != importPaused {
		t.Errorf("the paused import: %v", n)
	}
}

func TestStartValuesOfANewUser(t *testing.T) {
	t.Parallel()
	e := StartNew(t)
	s := Must(e.GetSettings(t.Context(), &v1.GetSettingsRequest{}))(t).Settings
	if !s.EnterIsSend || s.PhoneEnterSends || !s.AskFirst || s.UndoSendSeconds != 5 || s.ArchiveAfterDays != 30 {
		t.Errorf("the options of a new user: %v", s)
	}
	// The hub accepts its own start values.
	setOptions(t.Context(), t, e, func(s *v1.Settings) { s.KeepOrder = false })
}

// Before the update, a phone and a computer had one option for the Return key.
func TestTheUpdateKeepsTheReturnKeyOfAPhone(t *testing.T) {
	t.Parallel()
	for _, sends := range []bool{true, false} {
		e, ctx := Start(t), t.Context()
		setOptions(ctx, t, e, func(s *v1.Settings) { s.EnterIsSend = sends })
		migrateAgain(t, e, "start_values")
		if s := Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).Settings; s.PhoneEnterSends != sends {
			t.Errorf("the key sent: %v, and after the update: %v", sends, s.PhoneEnterSends)
		}
	}
}

func TestImportOfANewAccount(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	server, login := mailServer(t)
	if err := server.Receive("Sam Rivera <sam@example.com>", "Lunch", "Are you free?", ""); err != nil {
		t.Fatal(err)
	}
	Must(e.ConnectAccount(ctx, login))(t)
	e.Eventually("the end of the first messages", func() bool {
		n := importOf(ctx, t, e, "email")
		return n != nil && n.State == importDone && n.Messages > 0
	})
}

func TestImportHidesClosedChats(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	sam := e.Receive("sms", "+33600000001", "Sam", "secret")
	e.Receive("telegram", "@zoe", "Zoe", "hello")
	older(t, e, "+33600000001", "old", 100)
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.PauseImport, s.NetworkRules = true, map[string]*v1.NetworkRules{"sms": {ImportDays: 100 * 365}}
	})
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: sam}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if n := importOf(ctx, t, e, "sms"); n.Messages != 0 || n.Oldest != nil || n.Chats != 0 || n.ChatsDone != 0 {
		t.Errorf("the hidden chat shows: %v", n)
	}
	if n := importOf(unlock(t, e), t, e, "sms"); n.Messages != 1 || n.Chats != 1 || n.ChatsDone != 0 {
		t.Errorf("the open chat does not show: %v", n)
	}
	_, private := newSpaces(t, e)
	openSpace(ctx, t, e, private.Id)
	if n := importOf(ctx, t, e, "telegram"); n != nil {
		t.Errorf("the space shows a network of a different one: %v", n)
	}
}
