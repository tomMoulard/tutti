package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/bridges/internal/files"
)

// store keeps what signal-cli forgets: who wrote each message, and the events
// that the hub does not have yet. Each account has its own file.
type store struct{ db *sql.DB }

// entry is one message. Signal names a message with its author and its time.
type entry struct {
	id     string
	chat   string
	sender string // Empty for a message of the owner.
	text   string
	at     time.Time
}

func openStore(ctx context.Context, folder string) (*store, error) {
	db, err := files.Database(ctx, folder, "messages.db")
	if err != nil {
		return nil, err
	}
	_, err = db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS message (
			id TEXT PRIMARY KEY, chat TEXT NOT NULL, sender TEXT NOT NULL, body TEXT NOT NULL, at INTEGER NOT NULL,
			seen INTEGER NOT NULL DEFAULT 0
		);
		CREATE INDEX IF NOT EXISTS message_unseen ON message (chat, at) WHERE seen = 0;
		CREATE TABLE IF NOT EXISTS edit (id TEXT PRIMARY KEY, original TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS vote (poll TEXT PRIMARY KEY, count INTEGER NOT NULL);
		CREATE TABLE IF NOT EXISTS inbox (n INTEGER PRIMARY KEY AUTOINCREMENT, line BLOB NOT NULL);`)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &store{db}, nil
}

// idOf returns the external ID of a message.
func idOf(author string, timestamp int64) string { return fmt.Sprint(timestamp, "/", author) }

func parseID(id string) (author string, timestamp int64, err error) {
	number, author, _ := strings.Cut(id, "/")
	timestamp, err = strconv.ParseInt(number, 10, 64)
	if err != nil || author == "" {
		return "", 0, errors.New("this is not the ID of a Signal message")
	}
	return author, timestamp, nil
}

func (s *store) add(ctx context.Context, e entry, seen bool) error {
	text := []rune(e.text)
	_, err := s.db.ExecContext(ctx, `INSERT INTO message (id, chat, sender, body, at, seen) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		e.id, e.chat, e.sender, string(text[:min(len(text), 500)]), e.at.UnixMilli(), seen || e.sender == "")
	return err
}

// get returns a message, or false when the bridge does not know it.
func (s *store) get(ctx context.Context, id string) (entry, bool) {
	e := entry{id: id}
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT chat, sender, body, at FROM message WHERE id = ?`, id).Scan(&e.chat, &e.sender, &e.text, &at)
	e.at = time.UnixMilli(at)
	return e, err == nil
}

// edited remembers that an edit has its own time. The other devices can use it
// as the name of the message.
func (s *store) edited(ctx context.Context, id, original string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO edit (id, original) VALUES (?, ?) ON CONFLICT DO NOTHING`, id, original)
	return err
}

// voted keeps the number of the last vote of the owner in a poll.
func (s *store) voted(ctx context.Context, poll string, count int) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO vote (poll, count) VALUES (?, ?) ON CONFLICT (poll) DO UPDATE SET count = max(count, excluded.count)`, poll, count)
	return err
}

// nextVote returns the number of the next vote, because Signal ignores a vote
// with a number that it knows.
func (s *store) nextVote(ctx context.Context, poll string) (count int, err error) {
	err = s.db.QueryRowContext(ctx, `INSERT INTO vote (poll, count) VALUES (?, 1) ON CONFLICT (poll) DO UPDATE SET count = count + 1 RETURNING count`, poll).Scan(&count)
	return count, err
}

// original returns the first ID of a message.
func (s *store) original(ctx context.Context, id string) string {
	first := id
	if s.db.QueryRowContext(ctx, `SELECT original FROM edit WHERE id = ?`, id).Scan(&first) != nil {
		return id
	}
	return first
}

// latest returns the ID of the last edit of a message, or its own ID.
func (s *store) latest(ctx context.Context, id string) string {
	last := id
	if s.db.QueryRowContext(ctx, `SELECT id FROM edit WHERE original = ? ORDER BY length(id) DESC, id DESC LIMIT 1`, id).Scan(&last) != nil {
		return id
	}
	return last
}

// unseen returns the times of the messages of other people up to a time, by
// author.
func (s *store) unseen(ctx context.Context, chat string, until time.Time) (map[string][]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT sender, id FROM message WHERE chat = ? AND at <= ? AND seen = 0 ORDER BY at DESC LIMIT 200`, chat, until.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // Err reports the problem.
	out := map[string][]int64{}
	for rows.Next() {
		var sender, id string
		if err := rows.Scan(&sender, &id); err != nil {
			return nil, err
		}
		_, timestamp, err := parseID(id)
		if err != nil {
			return nil, err
		}
		out[sender] = append(out[sender], timestamp)
	}
	return out, rows.Err()
}

func (s *store) markSeen(ctx context.Context, chat string, until time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE message SET seen = 1 WHERE chat = ? AND at <= ? AND seen = 0`, chat, until.UnixMilli())
	return err
}

// keep stores an event of signal-cli until the hub has it, because signal-cli
// gives each event one time only.
func (s *store) keep(line []byte) error {
	_, err := s.db.ExecContext(context.Background(), `INSERT INTO inbox (line) VALUES (?)`, line)
	return err
}

// next returns the oldest event, or 0 when there is none.
func (s *store) next(ctx context.Context) (n int64, line []byte, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT n, line FROM inbox ORDER BY n LIMIT 1`).Scan(&n, &line)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil
	}
	return n, line, err
}

func (s *store) done(ctx context.Context, n int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM inbox WHERE n = ?`, n)
	return err
}
