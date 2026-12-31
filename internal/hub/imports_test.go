package hub_test

import (
	"context"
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

// holdImport makes the import wait at the end of the chat of an address, while
// a transaction has the lock 1.
const holdImport = `
CREATE FUNCTION hold() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
    IF EXISTS (SELECT 1 FROM identity WHERE id = NEW.identity_id AND address = '+33600000002') THEN
        PERFORM pg_advisory_xact_lock(1);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER hold BEFORE UPDATE OF older_done ON conversation FOR EACH ROW EXECUTE FUNCTION hold()`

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

	Must(e.Pool.Exec(ctx, holdImport))(t)
	held := Must(e.Pool.Begin(ctx))(t)
	defer held.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck // The test ended it already.
	Must(held.Exec(ctx, "SELECT pg_advisory_xact_lock(1)"))(t)
	setOptions(ctx, t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"sms": {ImportDays: 365}}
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

	if err := held.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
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
	setOptions(ctx, t, e, func(s *v1.Settings) { s.PauseImport = true })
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
		s.PauseImport, s.NetworkRules = true, map[string]*v1.NetworkRules{"sms": {ImportDays: 90}}
	})
	time.Sleep(400 * time.Millisecond) // Longer than a complete import of a test.
	if n := importOf(ctx, t, e, "sms"); n.State != importPaused {
		t.Errorf("the paused import: %v", n)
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
		s.PauseImport, s.NetworkRules = true, map[string]*v1.NetworkRules{"sms": {ImportDays: 365}}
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
