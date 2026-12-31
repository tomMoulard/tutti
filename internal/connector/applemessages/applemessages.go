package applemessages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	maxHistory  = 3000
	longHistory = 20000 // When the user wants older messages.
	pageSize    = 100
	sendTimeout = 30 * time.Second
	// direct starts the ID of a direct conversation. iMessage and SMS with the
	// same person are one conversation, as in the Messages app.
	direct = "direct:"
)

// poll is the time between two looks at the database.
var poll = time.Second

// epoch is the zero of the clock of Apple. The database counts nanoseconds.
var epoch = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

func timeOf(ns int64) time.Time { return epoch.Add(time.Duration(ns)) }
func appleTime(t time.Time) int64 {
	return int64(t.Sub(epoch))
}

// Connector is the Messages app of this Mac.
type Connector struct {
	connector.Period

	driver Driver
	db     *sql.DB
	send   sync.Mutex // One send at a time, so that Tutti finds its message.
}

var (
	_ connector.Connector = (*Connector)(nil)
	_ connector.Historian = (*Connector)(nil)
)

// Network implements connector.Connector.
func (*Connector) Network() string { return "imessage" }

// Capabilities implements connector.Connector. Tutti shows the reactions, the
// replies, and the receipts of Messages, but an app cannot send them.
func (*Connector) Capabilities() connector.Capabilities {
	return connector.Capabilities{History: true, Files: true, OneFile: true, NoCaption: true, TellsReceived: true, TellsRead: true, Numbers: true}
}

// FindNumber implements connector.Finder. Messages does not tell if a number
// uses iMessage: the message fails then.
func (*Connector) FindNumber(_ context.Context, phone string) (connector.Contact, error) {
	return connector.Contact{Address: phone, Phone: phone}, nil
}

// CreateGroup implements connector.Connector.
func (*Connector) CreateGroup(context.Context, string, []string) (string, error) {
	return "", connector.ErrUnsupported
}

// React implements connector.Connector.
func (*Connector) React(context.Context, connector.Reaction) error { return connector.ErrUnsupported }

// MarkRead implements connector.Connector.
func (*Connector) MarkRead(context.Context, string, string) error { return connector.ErrUnsupported }

// Typing implements connector.Connector.
func (*Connector) Typing(context.Context, string) error { return connector.ErrUnsupported }

// PlaceCall implements connector.Connector.
func (*Connector) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

// AnswerCall implements connector.Connector.
func (*Connector) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

// EndCall implements connector.Connector.
func (*Connector) EndCall(context.Context, string) error { return connector.ErrUnsupported }

// OpenDirect implements connector.Connector.
func (*Connector) OpenDirect(_ context.Context, address string) (string, error) {
	return direct + address, nil
}

// The text and the target are arguments, so they can never be a part of the
// script.
const (
	toChat = `on run argv
	tell application "Messages"
		send (item 2 of argv) to chat id (item 1 of argv)
	end tell
end run`
	toPerson = `on run argv
	tell application "Messages"
		set service to first account whose service type is iMessage and enabled is true
		send (item 2 of argv) to participant (item 1 of argv) of service
	end tell
end run`
)

// Send implements connector.Connector.
func (c *Connector) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	c.send.Lock()
	defer c.send.Unlock()
	if len(m.Files) > 1 || (len(m.Files) == 1 && m.Body != "") {
		return "", errors.New("the Messages app sends one file or one text at a time")
	}
	script, target, where := toChat, m.ConversationID, "c.guid = ?"
	if address, ok := strings.CutPrefix(m.ConversationID, direct); ok {
		where, target = "c.style = 45 AND c.chat_identifier = ?", address
		err := c.db.QueryRowContext(ctx, `SELECT c.guid FROM chat c LEFT JOIN chat_message_join j ON j.chat_id = c.ROWID
			WHERE c.style = 45 AND c.chat_identifier = ? GROUP BY c.ROWID ORDER BY max(j.message_date) DESC LIMIT 1`, address).Scan(&target)
		if errors.Is(err, sql.ErrNoRows) {
			script = toPerson
		} else if err != nil {
			return "", err
		}
	}
	text := m.Body
	if len(m.Files) == 1 {
		dir, err := os.MkdirTemp(c.driver.Outbox, "Tutti-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(dir) //nolint:errcheck // The message left already.
		name := filepath.Base(m.Files[0].Name)
		if name == "." || name == ".." || name == "/" {
			name = "file"
		}
		text = filepath.Join(dir, name)
		if err := os.WriteFile(text, m.Files[0].Data, 0o600); err != nil {
			return "", err
		}
		script = strings.Replace(script, "send (item 2 of argv)", "send (POSIX file (item 2 of argv))", 1)
	}
	var last int64
	if err := c.db.QueryRowContext(ctx, "SELECT coalesce(max(ROWID), 0) FROM message").Scan(&last); err != nil {
		return "", err
	}
	if err := c.driver.Script(ctx, script, target, text); err != nil {
		return "", err
	}
	key := strings.TrimPrefix(m.ConversationID, direct)
	ctx, stop := context.WithTimeout(ctx, sendTimeout)
	defer stop()
	for {
		id, done, err := c.sent(ctx, where, key, last, m)
		if done || err != nil {
			return id, err
		}
		select {
		case <-ctx.Done():
			return "", errors.New("the Messages app does not tell if the message left: look there before you send it again")
		case <-time.After(poll / 4):
		}
	}
}

// sent looks for the message that Tutti gave to the app after the row last.
func (c *Connector) sent(ctx context.Context, where, key string, last int64, m connector.Outgoing) (string, bool, error) {
	//nolint:gosec // The part where is a constant of this package.
	rows, err := c.db.QueryContext(ctx, `SELECT m.guid, coalesce(m.text, ''), m.attributedBody, m.is_sent, m.error, m.cache_has_attachments
		FROM message m JOIN chat_message_join j ON j.message_id = m.ROWID JOIN chat c ON c.ROWID = j.chat_id
		WHERE m.ROWID > ? AND m.is_from_me = 1 AND m.associated_message_type = 0 AND `+where+` ORDER BY m.ROWID`, last, key)
	if err != nil {
		return "", false, err
	}
	defer rows.Close() //nolint:errcheck // The rows are only read.
	for rows.Next() {
		var id, text string
		var archive []byte
		var left, hasFile bool
		var problem int
		if err := rows.Scan(&id, &text, &archive, &left, &problem, &hasFile); err != nil {
			return "", false, err
		}
		if hasFile != (len(m.Files) > 0) || textOf(text, archive) != strings.TrimSpace(m.Body) {
			continue // The user wrote it in the Messages app at the same time.
		}
		if problem != 0 {
			return "", true, fmt.Errorf("Messages did not send it (error %d). The person can be without iMessage, or the iPhone can be out of reach", problem) //nolint:staticcheck // The name of the app has a capital.
		}
		return id, left, nil
	}
	return "", false, rows.Err()
}

// Download implements connector.Connector. The remote is the ID of a file in
// the database, so nobody can ask for a different file of this Mac.
func (c *Connector) Download(ctx context.Context, remote string) ([]byte, error) {
	var path sql.NullString
	if err := c.db.QueryRowContext(ctx, "SELECT filename FROM attachment WHERE guid = ?", remote).Scan(&path); err != nil {
		return nil, err
	}
	name := path.String
	if rest, ok := strings.CutPrefix(name, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		name = filepath.Join(home, rest)
	}
	if name == "" {
		return nil, errors.New("this Mac did not get the file yet: open it in Messages")
	}
	return os.ReadFile(name) //nolint:gosec // The path comes from the database of the app.
}

// Run implements connector.Connector.
func (c *Connector) Run(ctx context.Context, sink connector.Sink) error {
	// Without a new message, start after the last one. This is one query,
	// because a message can arrive between two of them.
	var row int64
	err := c.db.QueryRowContext(ctx, `SELECT coalesce(
			(SELECT min(ROWID) - 1 FROM (SELECT ROWID FROM message WHERE date > ? ORDER BY ROWID DESC LIMIT ?)),
			(SELECT max(ROWID) FROM message), 0)`,
		appleTime(time.Now().Add(-c.Age())), c.Limit(maxHistory, longHistory)).Scan(&row)
	if err != nil {
		return fmt.Errorf("read the messages of this Mac: %w", err)
	}
	since := appleTime(time.Now().Add(-c.Age()))
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	for {
		if row, err = c.newMessages(ctx, sink, row); err != nil {
			return err
		}
		if since, err = c.changes(ctx, sink, since); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

type message struct {
	row, date                    int64
	id, text, sender, replyTo    string
	mine, seen                   bool
	kind, item                   int
	target, emoji                string
	chat, chatTitle, chatAddress string
	style                        int
	archive                      []byte
	problem                      int
	voice, spam                  bool
	files                        []connector.File
}

// newMessages gives the messages after a row, and returns the last row.
func (c *Connector) newMessages(ctx context.Context, sink connector.Sink, after int64) (int64, error) {
	list, err := c.read(ctx, "m.ROWID > ? GROUP BY m.ROWID ORDER BY m.ROWID LIMIT 200", after)
	if err != nil {
		return after, err
	}
	for _, m := range list {
		if m.chat == "" && time.Since(timeOf(m.date)) < 10*time.Second {
			return after, nil // The app still writes this message.
		}
		e, err := c.event(ctx, m)
		if err != nil {
			return after, err
		}
		if e != nil {
			if err := connector.Deliver(ctx, sink, e); err != nil {
				return after, err
			}
		}
		after = m.row
	}
	return after, nil
}

// Older implements connector.Historian.
func (c *Connector) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	list, err := c.read(ctx, `m.date < ? AND (c.guid = ? OR (c.style = 45 AND ? || c.chat_identifier = ?))
		GROUP BY m.ROWID ORDER BY m.date DESC LIMIT ?`, appleTime(before.At), conversationID, direct, conversationID, pageSize)
	if err != nil {
		return out, err
	}
	for _, m := range slices.Backward(list) { // The oldest first.
		e, err := c.event(ctx, m)
		if err != nil {
			return out, err
		}
		if e != nil {
			out.Events = append(out.Events, e)
		}
	}
	if len(list) == pageSize {
		last := list[len(list)-1]
		out.Next = &connector.Place{ID: last.id, At: timeOf(last.date)}
	}
	return out, nil
}

// read returns the messages that a condition selects.
func (c *Connector) read(ctx context.Context, where string, args ...any) ([]message, error) {
	//nolint:gosec // A condition is a constant of this file.
	rows, err := c.db.QueryContext(ctx, `SELECT m.ROWID, m.guid, coalesce(m.text, ''), m.attributedBody, coalesce(m.date, 0), m.is_from_me, m.is_read,
			coalesce(m.associated_message_type, 0), coalesce(m.item_type, 0), coalesce(m.associated_message_guid, ''), coalesce(m.associated_message_emoji, ''),
			coalesce(m.thread_originator_guid, ''), coalesce(m.error, 0), coalesce(m.is_audio_message, 0), coalesce(m.is_spam, 0), coalesce(h.id, ''),
			coalesce(c.guid, ''), coalesce(c.display_name, ''), coalesce(c.chat_identifier, ''), coalesce(c.style, 0)
		FROM message m
		LEFT JOIN handle h ON h.ROWID = m.handle_id
		LEFT JOIN chat_message_join j ON j.message_id = m.ROWID
		LEFT JOIN chat c ON c.ROWID = j.chat_id
		WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // The rows are only read.
	var list []message
	for rows.Next() {
		var m message
		if err := rows.Scan(&m.row, &m.id, &m.text, &m.archive, &m.date, &m.mine, &m.seen, &m.kind, &m.item, &m.target, &m.emoji,
			&m.replyTo, &m.problem, &m.voice, &m.spam, &m.sender, &m.chat, &m.chatTitle, &m.chatAddress, &m.style); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].files, err = c.files(ctx, list[i]); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (c *Connector) files(ctx context.Context, m message) ([]connector.File, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT a.guid, coalesce(a.transfer_name, a.filename, 'file'), coalesce(a.mime_type, ''), coalesce(a.total_bytes, 0)
		FROM attachment a JOIN message_attachment_join j ON j.attachment_id = a.ROWID
		WHERE j.message_id = ? AND coalesce(a.hide_attachment, 0) = 0 ORDER BY a.ROWID`, m.row)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // The rows are only read.
	var files []connector.File
	for rows.Next() {
		f := connector.File{Voice: m.voice}
		if err := rows.Scan(&f.Remote, &f.Name, &f.MediaType, &f.Size); err != nil {
			return nil, err
		}
		f.Name = filepath.Base(f.Name)
		if f.MediaType == "" {
			f.MediaType = "application/octet-stream"
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

func contact(address string) connector.Contact {
	p := connector.Contact{Address: address, Name: address}
	if strings.Contains(address, "@") {
		p.Email = address
	} else if strings.HasPrefix(address, "+") {
		p.Phone = address
	}
	return p
}

func conversationID(style int, guid, address string) string {
	if style == 45 {
		return direct + address
	}
	return guid
}

func (c *Connector) event(ctx context.Context, m message) (connector.Event, error) {
	if m.chat == "" || m.item != 0 || m.spam || m.problem != 0 || (!m.mine && m.sender == "") {
		return nil, nil // For example a new name of a group.
	}
	id := conversationID(m.style, m.chat, m.chatAddress)
	var sender *connector.Contact
	if !m.mine {
		p := contact(m.sender)
		sender = &p
	}
	if m.kind >= 2000 {
		emoji, removed, ok := tapback(m.kind, m.emoji)
		if !ok {
			return nil, nil
		}
		// The target is "p:0/ID" for a part of a message, or "bp:ID".
		target := m.target[strings.LastIndexAny(m.target, ":/")+1:]
		return connector.ReactionChanged{ConversationID: id, ExternalID: target, From: sender, Emoji: emoji, Removed: removed, At: timeOf(m.date)}, nil
	}
	conv := connector.Conversation{ID: id}
	if m.style == 45 {
		p := contact(m.chatAddress)
		conv.Peer = &p
	} else {
		conv.Title = m.chatTitle
		members, err := c.members(ctx, m.chat)
		if err != nil {
			return nil, err
		}
		conv.Members = members
	}
	body := textOf(m.text, m.archive)
	if body == "" && len(m.files) == 0 {
		body = "[This message is only in Messages]"
	}
	return connector.MessageReceived{
		Conversation: conv, Sender: sender, ExternalID: m.id, Body: body, At: timeOf(m.date),
		ReplyTo: m.replyTo, Files: m.files, Seen: m.seen,
	}, nil
}

func (c *Connector) members(ctx context.Context, chat string) ([]connector.Contact, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT DISTINCT h.id FROM chat c JOIN chat_handle_join j ON j.chat_id = c.ROWID
		JOIN handle h ON h.ROWID = j.handle_id WHERE c.guid = ? ORDER BY h.id`, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // The rows are only read.
	var list []connector.Contact
	for rows.Next() {
		var address string
		if err := rows.Scan(&address); err != nil {
			return nil, err
		}
		list = append(list, contact(address))
	}
	return list, rows.Err()
}

// changes gives the edits, the deletions, and the receipts after a time, and
// returns the time of the last one.
func (c *Connector) changes(ctx context.Context, sink connector.Sink, since int64) (int64, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT m.guid, coalesce(m.text, ''), m.attributedBody, coalesce(m.date_edited, 0), coalesce(m.date_retracted, 0),
			CASE WHEN m.is_from_me THEN coalesce(m.date_delivered, 0) ELSE 0 END,
			CASE WHEN m.is_from_me THEN coalesce(m.date_read, 0) ELSE 0 END, c.guid, c.chat_identifier, c.style
		FROM message m JOIN chat_message_join j ON j.message_id = m.ROWID JOIN chat c ON c.ROWID = j.chat_id
		WHERE m.date > ?1 - ?2 AND (m.date_edited > ?1 OR m.date_retracted > ?1 OR (m.is_from_me AND (m.date_delivered > ?1 OR m.date_read > ?1)))
		GROUP BY m.ROWID ORDER BY m.ROWID`, since, int64(c.Age()))
	if err != nil {
		return since, err
	}
	defer rows.Close() //nolint:errcheck // The rows are only read.
	var events []connector.Event
	next := since
	for rows.Next() {
		var id, text, chat, address string
		var archive []byte
		var edited, removed, arrived, read int64
		var style int
		if err := rows.Scan(&id, &text, &archive, &edited, &removed, &arrived, &read, &chat, &address, &style); err != nil {
			return since, err
		}
		conv := conversationID(style, chat, address)
		body := textOf(text, archive)
		switch {
		case removed > since, edited > since && body == "":
			// The app removes the text of a message that the person took back.
			events = append(events, connector.MessageDeleted{ConversationID: conv, ExternalID: id, At: timeOf(max(removed, edited))})
		case edited > since:
			events = append(events, connector.MessageEdited{ConversationID: conv, ExternalID: id, Body: body, At: timeOf(edited)})
		}
		if arrived > since {
			events = append(events, connector.MessagesArrived{ConversationID: conv, ExternalID: id, Only: true, At: timeOf(arrived)})
		}
		if read > since {
			events = append(events, connector.MessagesRead{ConversationID: conv, ExternalID: id, At: timeOf(read)})
		}
		next = max(next, edited, removed, arrived, read)
	}
	if err := rows.Err(); err != nil {
		return since, err
	}
	for _, e := range events {
		if err := connector.Deliver(ctx, sink, e); err != nil {
			return since, err
		}
	}
	return next, nil
}
