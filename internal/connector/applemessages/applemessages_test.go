package applemessages

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

// The part of the database of macOS 27 that Tutti reads.
const schema = `
CREATE TABLE message (ROWID INTEGER PRIMARY KEY AUTOINCREMENT, guid TEXT UNIQUE NOT NULL, text TEXT, attributedBody BLOB, handle_id INTEGER DEFAULT 0,
	date INTEGER, date_read INTEGER, date_delivered INTEGER, date_edited INTEGER, date_retracted INTEGER, is_from_me INTEGER DEFAULT 0, is_read INTEGER DEFAULT 0, is_sent INTEGER DEFAULT 0,
	error INTEGER DEFAULT 0, cache_has_attachments INTEGER DEFAULT 0, item_type INTEGER DEFAULT 0, associated_message_type INTEGER DEFAULT 0,
	associated_message_guid TEXT, associated_message_emoji TEXT, thread_originator_guid TEXT, is_audio_message INTEGER DEFAULT 0, is_spam INTEGER DEFAULT 0);
CREATE TABLE chat (ROWID INTEGER PRIMARY KEY AUTOINCREMENT, guid TEXT, style INTEGER, chat_identifier TEXT, display_name TEXT);
CREATE TABLE handle (ROWID INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT);
CREATE TABLE attachment (ROWID INTEGER PRIMARY KEY AUTOINCREMENT, guid TEXT, filename TEXT, transfer_name TEXT, mime_type TEXT, total_bytes INTEGER, hide_attachment INTEGER);
CREATE TABLE chat_message_join (chat_id INTEGER, message_id INTEGER, message_date INTEGER);
CREATE TABLE chat_handle_join (chat_id INTEGER, handle_id INTEGER);
CREATE TABLE message_attachment_join (message_id INTEGER, attachment_id INTEGER);
INSERT INTO handle (id) VALUES ('+33600000002'), ('bob@example.com');
INSERT INTO chat (guid, style, chat_identifier, display_name) VALUES
	('iMessage;-;+33600000002', 45, '+33600000002', ''), ('iMessage;+;chat1', 43, 'chat1', 'Trip'), ('SMS;-;+33600000002', 45, '+33600000002', '');
INSERT INTO chat_handle_join VALUES (1, 1), (2, 1), (2, 2);
`

func TestMain(m *testing.M) {
	poll = 20 * time.Millisecond
	os.Exit(m.Run())
}

// app is a small Messages app.
type app struct {
	Driver
	t       *testing.T
	db      *sql.DB
	mu      sync.Mutex
	n       int
	scripts [][]string
	problem int   // The error of each new message.
	refuse  error // The error of each script.
	silent  bool  // The app does not write the message.
	dir     string
}

func start(t *testing.T) *app {
	t.Helper()
	dir := t.TempDir()
	a := &app{t: t, dir: dir}
	a.Driver = Driver{Database: filepath.Join(dir, "chat.db"), Outbox: dir, Script: a.script}
	db, err := sql.Open("sqlite", "file:"+a.Database+"?_pragma=journal_mode(wal)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	a.db = db
	t.Cleanup(func() { _ = db.Close() })
	a.exec(schema)
	return a
}

func (a *app) exec(query string, args ...any) int64 {
	r, err := a.db.Exec(query, args...)
	if err != nil {
		a.t.Error(err)
		return 0
	}
	id, _ := r.LastInsertId()
	return id
}

// add writes one message in one transaction, as the app does.
func (a *app) add(chat int, columns string, file string, values ...any) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	id := fmt.Sprint("M", a.n)
	tx, err := a.db.Begin()
	if err != nil {
		a.t.Error(err)
		return ""
	}
	defer tx.Rollback() //nolint:errcheck
	do := func(query string, args ...any) int64 {
		r, err := tx.Exec(query, args...)
		if err != nil {
			a.t.Error(err)
			return 0
		}
		n, _ := r.LastInsertId()
		return n
	}
	now := appleTime(time.Now())
	row := do("INSERT INTO message (guid, date, "+columns+") VALUES (?, ?"+strings.Repeat(", ?", len(values))+")", append([]any{id, now}, values...)...)
	if chat > 0 {
		do("INSERT INTO chat_message_join VALUES (?, ?, ?)", chat, row, now)
	}
	if file != "" {
		f := do("INSERT INTO attachment (guid, filename, transfer_name, total_bytes) VALUES (?, ?, ?, 4)", "F"+id, file, filepath.Base(file))
		do("INSERT INTO message_attachment_join VALUES (?, ?)", row, f)
	}
	if err := tx.Commit(); err != nil {
		a.t.Error(err)
	}
	return id
}

func (a *app) script(_ context.Context, script string, args ...string) error {
	a.mu.Lock()
	a.scripts = append(a.scripts, append([]string{script}, args...))
	refuse, silent, problem := a.refuse, a.silent, a.problem
	a.mu.Unlock()
	if refuse != nil || silent || len(args) == 0 {
		return refuse
	}
	chat := 1
	switch args[0] {
	case "iMessage;+;chat1":
		chat = 2
	case "bob@example.com":
		chat = int(a.exec("INSERT INTO chat (guid, style, chat_identifier) VALUES ('iMessage;-;bob@example.com', 45, 'bob@example.com')"))
	}
	if strings.Contains(script, "POSIX file") {
		data, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		kept := filepath.Join(a.dir, filepath.Base(args[1]))
		if err := os.WriteFile(kept, data, 0o600); err != nil {
			return err
		}
		a.add(chat, "text, is_from_me, is_sent, cache_has_attachments", kept, object, 1, 1, 1)
		return nil
	}
	// The user writes a different message at the same moment.
	a.add(chat, "text, is_from_me, is_sent", "", args[1], 1, problem == 0)
	if problem != 0 {
		a.exec("UPDATE message SET error = ? WHERE text = ?", problem, args[1])
	}
	return nil
}

func (a *app) connect() *Connector {
	c, err := a.Open(nil, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	a.t.Cleanup(func() { _ = c.(*Connector).db.Close() })
	return c.(*Connector)
}

func TestContract(t *testing.T) {
	t.Parallel()
	contracttest.Run(t, start(t).connect(), "+33600000002")
}

func archive(text string) []byte {
	b := []byte("\x04\x0bstreamtyped\x81\xe8\x03NSString\x01\x94\x84\x01+")
	switch n := len(text); {
	case n < 0x80:
		b = append(b, byte(n))
	case n < 1<<16:
		b = binary.LittleEndian.AppendUint16(append(b, 0x81), uint16(n))
	default:
		b = binary.LittleEndian.AppendUint32(append(b, 0x82), uint32(n))
	}
	return append(append(b, text...), "\x86\x84"...)
}

func TestEvents(t *testing.T) {
	t.Parallel()
	a := start(t)
	old := a.add(1, "text, handle_id, is_read", "", "before Tutti", 1, 1)
	events := make(chan connector.Event, 32)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = a.connect().Run(ctx, func(_ context.Context, e connector.Event) error { events <- e; return nil })
	}()
	t.Cleanup(func() { stop(); <-done })
	next := func() connector.Event {
		t.Helper()
		select {
		case e := <-events:
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("no event")
			return nil
		}
	}
	message := func() connector.MessageReceived {
		t.Helper()
		e := next()
		m, ok := e.(connector.MessageReceived)
		if !ok {
			t.Fatalf("event = %+v", e)
		}
		return m
	}
	if _, ok := next().(connector.Connected); !ok {
		t.Fatal("not connected")
	}
	if m := message(); m.ExternalID != old || !m.Seen || m.Conversation.ID != "direct:+33600000002" || m.Sender.Phone != "+33600000002" {
		t.Errorf("history = %+v", m)
	}
	// SMS and iMessage with one person are one conversation.
	a.add(3, "attributedBody, handle_id", "", archive("from the archive"), 1)
	if m := message(); m.Body != "from the archive" || m.Conversation.ID != "direct:+33600000002" || m.Seen {
		t.Errorf("sms = %+v", m)
	}
	// These are not messages of a person.
	a.add(2, "item_type, handle_id", "", 2, 1)
	a.add(1, "text, handle_id, is_spam", "", "win a prize", 1, 1)
	a.add(1, "text, is_from_me, error", "", "not sent", 1, 22)
	a.add(1, "associated_message_type, associated_message_guid, handle_id", "", 2007, "p:0/"+old, 1)
	group := a.add(2, "text, handle_id, thread_originator_guid", "", "in the group", 2, old)
	if m := message(); m.Conversation.Title != "Trip" || len(m.Conversation.Members) != 2 || m.Sender.Email != "bob@example.com" || m.ReplyTo != old || m.Conversation.Peer != nil {
		t.Errorf("group = %+v", m)
	}
	a.add(2, "handle_id", "", 2)
	if m := message(); m.Body != "[This message is only in Messages]" {
		t.Errorf("empty = %+v", m)
	}
	a.add(2, "associated_message_type, associated_message_guid, handle_id", "", 2001, "p:0/"+group, 1)
	if e, ok := next().(connector.ReactionChanged); !ok || e.Emoji != "👍" || e.ExternalID != group || e.From.Address != "+33600000002" || e.Removed {
		t.Errorf("reaction = %+v", e)
	}
	a.add(2, "associated_message_type, associated_message_guid, associated_message_emoji, is_from_me", "", 3006, "bp:"+group, "🎉", 1)
	if e, ok := next().(connector.ReactionChanged); !ok || e.Emoji != "🎉" || e.ExternalID != group || e.From != nil || !e.Removed {
		t.Errorf("removed reaction = %+v", e)
	}
	mine := a.add(1, "text, is_from_me, is_sent", "", "mine", 1, 1)
	message()
	at := appleTime(time.Now())
	a.exec("UPDATE message SET date_delivered = ? WHERE guid = ?", at-1, mine)
	if e, ok := next().(connector.MessagesArrived); !ok || e.ExternalID != mine || !e.Only {
		t.Errorf("arrival = %+v", e)
	}
	a.exec("UPDATE message SET date_read = ? WHERE guid = ?", at, mine)
	if e, ok := next().(connector.MessagesRead); !ok || e.ExternalID != mine || e.ByOwner {
		t.Errorf("receipt = %+v", e)
	}
	a.exec("UPDATE message SET date_edited = ?, text = 'better' WHERE guid = ?", at+1, group)
	if e, ok := next().(connector.MessageEdited); !ok || e.Body != "better" || e.ExternalID != group || e.ConversationID != "iMessage;+;chat1" {
		t.Errorf("edit = %+v", e)
	}
	a.exec("UPDATE message SET date_edited = ?, text = NULL WHERE guid = ?", at+2, group)
	if e, ok := next().(connector.MessageDeleted); !ok || e.ExternalID != group {
		t.Errorf("deletion = %+v", e)
	}
	// The app writes the row, and the chat of the row after it.
	late := a.add(0, "text, handle_id", "", "late", 1)
	time.Sleep(3 * poll)
	a.exec("INSERT INTO chat_message_join SELECT 1, ROWID, date FROM message WHERE guid = ?", late)
	if m := message(); m.ExternalID != late {
		t.Errorf("late = %+v", m)
	}
}

func TestSend(t *testing.T) {
	t.Parallel()
	a := start(t)
	c := a.connect()
	ctx := t.Context()
	// The text goes to the app as data, never as a part of the script.
	bad := "\" & (do shell script \"id\") & \""
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "iMessage;+;chat1", Body: bad}); err != nil {
		t.Fatal(err)
	}
	if s := a.scripts[0]; s[0] != toChat || s[1] != "iMessage;+;chat1" || s[2] != bad {
		t.Errorf("script = %q", s)
	}
	// Tutti has no chat with this person yet.
	if id, err := c.Send(ctx, connector.Outgoing{ConversationID: "direct:bob@example.com", Body: "hi"}); id != "M2" || err != nil {
		t.Errorf("new person = %q, %v", id, err)
	}
	if s := a.scripts[1]; s[0] != toPerson {
		t.Errorf("script = %q", s)
	}
	file := connector.File{Name: "../../x.txt", Data: []byte("data")}
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "direct:+33600000002", Files: []connector.File{file}}); err != nil {
		t.Error(err)
	}
	if left, _ := filepath.Glob(filepath.Join(a.dir, "Tutti-*")); len(left) != 0 {
		t.Errorf("files stay in %s", left)
	}
	if _, err := c.Send(ctx, connector.Outgoing{Body: "both", Files: []connector.File{file}}); err == nil {
		t.Error("a text and a file left")
	}
	a.problem = 22
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "direct:+33600000002", Body: "fails"}); err == nil || !strings.Contains(err.Error(), "22") {
		t.Errorf("error = %v", err)
	}
	a.silent = true
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if _, err := c.Send(short, connector.Outgoing{ConversationID: "direct:+33600000002", Body: "lost"}); err == nil {
		t.Error("an unknown result is not an error")
	}
	a.refuse = errors.New("no permission")
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "direct:+33600000002", Body: "x"}); !errors.Is(err, a.refuse) {
		t.Errorf("error = %v", err)
	}
}

func TestDownload(t *testing.T) {
	a := start(t)
	c := a.connect()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "a.txt"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.add(1, "handle_id", "~/a.txt", 1)
	a.exec("INSERT INTO attachment (guid) VALUES ('waiting')")
	if data, err := c.Download(t.Context(), "FM1"); err != nil || string(data) != "data" {
		t.Errorf("file = %q, %v", data, err)
	}
	for _, bad := range []string{"waiting", filepath.Join(home, "a.txt")} {
		if _, err := c.Download(t.Context(), bad); err == nil {
			t.Errorf("Tutti read %s", bad)
		}
	}
}

func TestLogin(t *testing.T) {
	t.Parallel()
	a := start(t)
	ctx := t.Context()
	if a.Network() != "imessage" || a.Form().Action == "" {
		t.Error("form")
	}
	p, err := a.Start(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := p.Next(ctx, connector.Step{}); err != nil || s.Address != "This Mac" {
		t.Errorf("step = %+v, %v", s, err)
	}
	a.refuse = errors.New("not permitted")
	if _, err := a.Start(ctx, nil); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("no automation = %v", err)
	}
	a.exec("DELETE FROM chat")
	if _, err := a.Start(ctx, nil); err == nil || !strings.Contains(err.Error(), "no messages") {
		t.Errorf("empty = %v", err)
	}
	a.Database = filepath.Join(t.TempDir(), "missing.db")
	if _, err := a.Start(ctx, nil); err == nil || !strings.Contains(err.Error(), "Full Disk Access") {
		t.Errorf("no permission = %v", err)
	}
	if _, err := (Driver{}).Open(nil, nil); err == nil {
		t.Error("no path")
	}
	if d, err := New(); err != nil || !strings.HasSuffix(d.Database, "chat.db") {
		t.Errorf("New = %+v, %v", d, err)
	}
}

func TestGuestNeedsTheOwner(t *testing.T) { //nolint:paralleltest // One question at a time.
	a := start(t)
	d := a.Driver
	d.Guest = "Ana"
	if !strings.Contains(d.Form().Help, "owner") {
		t.Error("the form does not tell whose messages these are")
	}
	d.Script = func(_ context.Context, _ string, args ...string) error {
		if len(args) != 1 || args[0] != "Ana" {
			t.Errorf("arguments = %v", args)
		}
		if _, err := d.Start(t.Context(), nil); !errors.Is(err, connector.ErrLogin) {
			t.Errorf("a second question = %v", err)
		}
		return errors.New("refused")
	}
	if _, err := d.Start(t.Context(), nil); !errors.Is(err, connector.ErrLogin) || !strings.Contains(err.Error(), "did not permit") {
		t.Errorf("a refusal = %v", err)
	}
}

func TestText(t *testing.T) {
	t.Parallel()
	for _, n := range []int{5, 300, 70000} {
		want := strings.Repeat("é", n)
		if got := textOf("", archive(want)); got != want {
			t.Errorf("%d letters gave %d bytes", n, len(got))
		}
	}
	for _, b := range []string{"", "NSString", "NSString\x01\x94\x84\x01+\x50short"} {
		if got := unarchive([]byte(b)); got != "" {
			t.Errorf("%q = %q", b, got)
		}
	}
}

// A new macOS can change the database. The connector must tell it, and must
// not lose messages without a word.
func TestDatabaseProblems(t *testing.T) {
	t.Parallel()
	for _, change := range []string{
		"DROP TABLE message", "DROP TABLE chat", "DROP TABLE handle", "DROP TABLE attachment", "DROP TABLE chat_handle_join", "DROP TABLE chat_message_join", "DROP TABLE message_attachment_join",
		"ALTER TABLE message DROP COLUMN date_edited", "UPDATE attachment SET total_bytes = 'big'", "UPDATE message SET date = 'today'",
		"UPDATE message SET date_edited = 'today'",
	} {
		a := start(t)
		c := a.connect()
		a.add(2, "text, handle_id, cache_has_attachments", "/x/a.txt", object, 1, 1)
		a.exec(change)
		ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
		err := c.Run(ctx, func(context.Context, connector.Event) error { return nil })
		stop()
		if err == nil || (errors.Is(err, context.DeadlineExceeded) && !strings.HasPrefix(change, "UPDATE")) {
			t.Errorf("%s = %v", change, err)
		}
	}
	a := start(t)
	c := a.connect()
	ctx := t.Context()
	a.exec("DROP TABLE message")
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "iMessage;+;chat1", Body: "x"}); err == nil || len(a.scripts) != 0 {
		t.Errorf("a message left, and nobody can know the result: %v", err)
	}
	a.exec("DROP TABLE chat")
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "direct:x", Body: "x"}); err == nil {
		t.Error("no chats, but a message left")
	}
	if !errors.Is(c.AnswerCall(ctx, ""), connector.ErrUnsupported) || !errors.Is(c.EndCall(ctx, ""), connector.ErrUnsupported) {
		t.Error("Messages has calls")
	}
}

// Each event that the hub refuses comes again after the next start.
func TestHubRefuses(t *testing.T) {
	t.Parallel()
	a := start(t)
	id := a.add(1, "text, handle_id", "", "hi", 1)
	full := errors.New("the hub is full")
	for limit := range 3 {
		n := 0
		ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
		err := a.connect().Run(ctx, func(context.Context, connector.Event) error {
			if n == limit {
				stop()
				return full
			}
			if n++; n == 2 {
				a.exec("UPDATE message SET date_edited = ?, text = 'better' WHERE guid = ?", appleTime(time.Now()), id)
			}
			return nil
		})
		if err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("event %d = %v", limit, err)
		}
		stop()
	}
}

func TestSendAFileWithoutAPlace(t *testing.T) {
	t.Parallel()
	a := start(t)
	a.Outbox = filepath.Join(a.dir, "missing")
	c := a.connect()
	file := []connector.File{{Name: "..", Data: []byte("data")}}
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: "iMessage;+;chat1", Files: file}); err == nil {
		t.Error("a file left from a folder that does not exist")
	}
	b := start(t)
	if _, err := b.connect().Send(t.Context(), connector.Outgoing{ConversationID: "iMessage;+;chat1", Files: file}); err != nil {
		t.Errorf("a file without a name = %v", err)
	}
}

func TestScript(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat("/usr/bin/osascript"); err != nil {
		t.Skip("not a Mac")
	}
	// The scripts do not speak to an app.
	if err := osascript(t.Context(), "on run args\n	if item 1 of args is not \"a b\" then error \"wrong\"\nend run", "a b"); err != nil {
		t.Error(err)
	}
	if err := osascript(t.Context(), "error \"no\""); err == nil || !strings.Contains(err.Error(), "no") {
		t.Errorf("error = %v", err)
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	a := start(t)
	add := func(chat, days int, text string) {
		id := a.add(chat, "text, handle_id", "", text, 1)
		a.exec("UPDATE message SET date = ? WHERE guid = ?", appleTime(time.Now().AddDate(0, 0, -days)), id)
	}
	for i := range pageSize + 1 {
		add(1+2*(i%2), 100+i, fmt.Sprint("old ", i)) // iMessage and SMS.
	}
	add(2, 150, "in the group")
	add(1, 1, "new")
	c := a.connect()
	page, err := c.Older(t.Context(), "direct:+33600000002", connector.Place{At: time.Now().AddDate(0, 0, -30)})
	if err != nil || len(page.Events) != pageSize || page.Next == nil || page.Events[pageSize-1].(connector.MessageReceived).Body != "old 0" {
		t.Fatalf("page = %d events, %v, %v", len(page.Events), page.Next, err)
	}
	if page, err = c.Older(t.Context(), "direct:+33600000002", *page.Next); err != nil || len(page.Events) != 1 || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	if page, err := c.Older(t.Context(), "iMessage;+;chat1", connector.Place{At: time.Now()}); err != nil || len(page.Events) != 1 {
		t.Errorf("the group = %+v, %v", page, err)
	}
	a.exec("DROP TABLE message")
	if _, err := c.Older(t.Context(), "direct:+33600000002", connector.Place{At: time.Now()}); err == nil {
		t.Error("a problem of the database is not an error")
	}
}
