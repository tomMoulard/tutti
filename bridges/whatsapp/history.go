package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"go.mau.fi/whatsmeow/types"

	"github.com/tomMoulard/tutti/internal/core"
)

// history remembers who wrote each message. WhatsApp needs the author for an
// answer, a reaction, and a receipt.
//
// Two accounts can be in one group, so each one has its own rows.
type history struct {
	db      *sql.DB
	account string // The phone number of the account.
}

func (h *history) key(chat types.JID) string { return h.account + "/" + chat.String() }

// use selects the account. It takes the rows from before the other accounts.
func (h *history) use(ctx context.Context, account string) error {
	h.account = account
	_, err := h.db.ExecContext(ctx, `UPDATE tutti_message SET chat = ? || chat WHERE instr(chat, '/') = 0`, account+"/")
	return err
}

type entry struct {
	id     string
	chat   types.JID
	sender types.JID // Empty for a message of the owner.
	text   string
	at     time.Time
}

func newHistory(ctx context.Context, db *sql.DB) (*history, error) {
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS tutti_message (
			chat TEXT NOT NULL, id TEXT NOT NULL, sender TEXT NOT NULL, body TEXT NOT NULL, at INTEGER NOT NULL,
			seen INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (chat, id)
		);
		CREATE TABLE IF NOT EXISTS tutti_card (chat TEXT NOT NULL, id TEXT NOT NULL, sender TEXT NOT NULL, card TEXT NOT NULL, PRIMARY KEY (chat, id));
		CREATE INDEX IF NOT EXISTS tutti_message_unseen ON tutti_message (chat, at) WHERE seen = 0;`)
	return &history{db: db}, err
}

func (h *history) add(ctx context.Context, e entry, seen bool) error {
	text := []rune(e.text)
	_, err := h.db.ExecContext(ctx, `INSERT INTO tutti_message (chat, id, sender, body, at, seen) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		h.key(e.chat), e.id, e.sender.String(), string(text[:min(len(text), 500)]), e.at.Unix(), seen || e.sender.IsEmpty())
	return err
}

func (h *history) get(ctx context.Context, chat types.JID, id string) (entry, error) {
	e := entry{id: id, chat: chat}
	var at int64
	var sender string
	err := h.db.QueryRowContext(ctx, `SELECT sender, body, at FROM tutti_message WHERE chat = ? AND id = ?`, h.key(chat), id).Scan(&sender, &e.text, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return e, errors.New("the bridge does not know this message")
	}
	if err != nil {
		return e, err
	}
	e.at = time.Unix(at, 0)
	if sender != "" {
		e.sender, err = types.ParseJID(sender)
	}
	return e, err
}

// addCard keeps a poll or an event, because an answer to it names only its ID.
// sender is the ID that the network uses in this chat, also for the owner.
func (h *history) addCard(ctx context.Context, chat types.JID, id string, sender types.JID, c core.MessageCard) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = h.db.ExecContext(ctx, `INSERT INTO tutti_card (chat, id, sender, card) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, h.key(chat), id, sender.String(), data)
	return err
}

func (h *history) card(ctx context.Context, chat types.JID, id string) (sender types.JID, c core.MessageCard, err error) {
	var from string
	var data []byte
	err = h.db.QueryRowContext(ctx, `SELECT sender, card FROM tutti_card WHERE chat = ? AND id = ?`, h.key(chat), id).Scan(&from, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return sender, c, errors.New("the bridge does not know this message")
	}
	if err != nil {
		return sender, c, err
	}
	if sender, err = types.ParseJID(from); err != nil {
		return sender, c, err
	}
	return sender, c, json.Unmarshal(data, &c)
}

// unseen returns the messages of other people up to a time, by author.
func (h *history) unseen(ctx context.Context, chat types.JID, until time.Time) (map[types.JID][]string, error) {
	rows, err := h.db.QueryContext(ctx, `SELECT sender, id FROM tutti_message WHERE chat = ? AND at <= ? AND seen = 0 ORDER BY at DESC LIMIT 200`,
		h.key(chat), until.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // Err reports the problem.
	out := map[types.JID][]string{}
	for rows.Next() {
		var sender, id string
		if err := rows.Scan(&sender, &id); err != nil {
			return nil, err
		}
		jid, err := types.ParseJID(sender)
		if err != nil {
			return nil, err
		}
		out[jid] = append(out[jid], id)
	}
	return out, rows.Err()
}

func (h *history) markSeen(ctx context.Context, chat types.JID, until time.Time) error {
	_, err := h.db.ExecContext(ctx, `UPDATE tutti_message SET seen = 1 WHERE chat = ? AND at <= ? AND seen = 0`, h.key(chat), until.Unix())
	return err
}
