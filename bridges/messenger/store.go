package main

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/store/sqlstore"
	watypes "go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// store keeps the keys of the device, the links between the two forms of a
// chat, and who wrote each message. It keeps no text. The hub starts a new
// program for each connection, so this must survive.
type store struct {
	db      *sql.DB
	devices *sqlstore.Container
}

func newStore(ctx context.Context, db *sql.DB) (*store, error) {
	devices := sqlstore.NewWithDB(db, "sqlite3", waLog.Noop)
	if err := devices.Upgrade(ctx); err != nil {
		return nil, err
	}
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS tutti_device (one INTEGER PRIMARY KEY CHECK (one = 1), jid TEXT NOT NULL, at INTEGER NOT NULL);
		CREATE TABLE IF NOT EXISTS tutti_chat (
			key INTEGER PRIMARY KEY, grp INTEGER NOT NULL, open INTEGER NOT NULL, secret INTEGER NOT NULL, jid TEXT NOT NULL, hybrid INTEGER NOT NULL
		);
		CREATE TABLE IF NOT EXISTS tutti_alias (id INTEGER PRIMARY KEY, key INTEGER NOT NULL);
		CREATE TABLE IF NOT EXISTS tutti_message (
			id TEXT PRIMARY KEY, chat INTEGER NOT NULL, sender INTEGER NOT NULL, at INTEGER NOT NULL, seen INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS tutti_message_at ON tutti_message (chat, at);
		CREATE TABLE IF NOT EXISTS tutti_late (id TEXT PRIMARY KEY);`)
	return &store{db, devices}, err
}

// device returns the device of this account, and when Tutti registered it. The
// time stays when Messenger removed the device.
func (s *store) device(ctx context.Context) (jid watypes.JID, at time.Time, err error) {
	var text string
	var ms int64
	err = s.db.QueryRowContext(ctx, `SELECT jid, at FROM tutti_device`).Scan(&text, &ms)
	if errors.Is(err, sql.ErrNoRows) {
		return jid, at, nil
	}
	if err == nil && text != "" {
		jid, err = watypes.ParseJID(text)
	}
	return jid, time.UnixMilli(ms), err
}

func (s *store) setDevice(ctx context.Context, jid watypes.JID, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO tutti_device (one, jid, at) VALUES (1, ?, ?) ON CONFLICT (one) DO UPDATE SET jid = excluded.jid, at = excluded.at`, jid.String(), at.UnixMilli())
	return err
}

// load returns the chats and the other IDs of each one.
func (s *store) load(ctx context.Context) (map[int64]*chat, map[int64]int64, error) {
	chats, alias := map[int64]*chat{}, map[int64]int64{}
	rows, err := s.db.QueryContext(ctx, `SELECT key, grp, open, secret, jid, hybrid FROM tutti_chat`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close() //nolint:errcheck // Err reports the problem.
	for rows.Next() {
		c := &chat{saved: true}
		var jid string
		if err := rows.Scan(&c.key, &c.group, &c.open, &c.secret, &jid, &c.hybrid); err != nil {
			return nil, nil, err
		}
		if jid != "" {
			if c.jid, err = watypes.ParseJID(jid); err != nil {
				return nil, nil, err
			}
		}
		chats[c.key] = c
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	links, err := s.db.QueryContext(ctx, `SELECT id, key FROM tutti_alias`)
	if err != nil {
		return nil, nil, err
	}
	defer links.Close() //nolint:errcheck // Err reports the problem.
	for links.Next() {
		var id, key int64
		if err := links.Scan(&id, &key); err != nil {
			return nil, nil, err
		}
		alias[id] = key
	}
	return chats, alias, links.Err()
}

func (s *store) saveChat(ctx context.Context, c *chat) error {
	jid := ""
	if !c.jid.IsEmpty() {
		jid = c.jid.String()
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO tutti_chat (key, grp, open, secret, jid, hybrid) VALUES (?, ?, ?, ?, ?, ?)`, c.key, c.group, c.open, c.secret, jid, c.hybrid)
	return err
}

func (s *store) saveAlias(ctx context.Context, id, key int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO tutti_alias (id, key) VALUES (?, ?)`, id, key)
	return err
}

type entry struct {
	id           string
	chat, sender int64
	at           time.Time
}

var errUnknown = errors.New("Tutti does not know this message on Messenger") //nolint:staticcheck // Tutti is a name.

func (s *store) add(ctx context.Context, e entry, seen bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO tutti_message (id, chat, sender, at, seen) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, e.id, e.chat, e.sender, e.at.UnixMilli(), seen)
	return err
}

// addLate marks a message that Tutti shows without its text.
func (s *store) addLate(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO tutti_late (id) VALUES (?) ON CONFLICT DO NOTHING`, id)
	return err
}

func (s *store) isLate(ctx context.Context, id string) (late bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tutti_late WHERE id = ?)`, id).Scan(&late)
	return late, err
}

func (s *store) one(ctx context.Context, query string, args ...any) (entry, error) {
	var e entry
	var ms int64
	err := s.db.QueryRowContext(ctx, `SELECT id, chat, sender, at FROM tutti_message `+query, args...).Scan(&e.id, &e.chat, &e.sender, &ms)
	if errors.Is(err, sql.ErrNoRows) {
		err = errUnknown
	}
	e.at = time.UnixMilli(ms)
	return e, err
}

func (s *store) get(ctx context.Context, id string) (entry, error) {
	return s.one(ctx, `WHERE id = ?`, id)
}

// before returns the last message up to a time.
func (s *store) before(ctx context.Context, chat int64, at time.Time) (entry, error) {
	return s.one(ctx, `WHERE chat = ? AND at <= ? ORDER BY at DESC LIMIT 1`, chat, at.UnixMilli())
}

// newest returns the last one of some messages.
func (s *store) newest(ctx context.Context, ids []string) (entry, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return s.one(ctx, `WHERE id IN (`+strings.TrimPrefix(strings.Repeat(",?", len(ids)), ",")+`) ORDER BY at DESC LIMIT 1`, args...)
}

// unseen returns the messages of other people up to a time.
func (s *store) unseen(ctx context.Context, chat int64, until time.Time) ([]entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, sender FROM tutti_message WHERE chat = ? AND at <= ? AND seen = 0 ORDER BY at DESC LIMIT 200`, chat, until.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // Err reports the problem.
	var out []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.id, &e.sender); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *store) markSeen(ctx context.Context, chat int64, until time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE tutti_message SET seen = 1 WHERE chat = ? AND at <= ? AND seen = 0`, chat, until.UnixMilli())
	return err
}

func number(id int64) string { return strconv.FormatInt(id, 10) }
