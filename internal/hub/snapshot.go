package hub

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tomMoulard/tutti/internal/store/db"
)

type snapshotKey struct{}

type keptKey struct{}

// kept holds what one snapshot read already. A snapshot gives the same answer
// each time, so a second read of the same lines is lost work. Nobody changes
// these values after the read. One request uses one connection, so it reads
// one thing at a time.
type kept struct {
	settings *db.Setting
	flags    *[]db.ChatFlag
	teams    *teamDirectory
	closed   map[view]shut
}

// keptOf returns the memory of the snapshot of ctx, or nil without a snapshot.
func keptOf(ctx context.Context) *kept {
	k, _ := ctx.Value(keptKey{}).(*kept)
	return k
}

// settingsRow returns the options of the user as the database has them.
func (h *Hub) settingsRow(ctx context.Context) (db.Setting, error) {
	k := keptOf(ctx)
	if k != nil && k.settings != nil {
		return *k.settings, nil
	}
	s, err := h.q.GetSettings(ctx, h.ownerID)
	if err == nil && k != nil {
		k.settings = &s
	}
	return s, err
}

// flagRows returns the flags of all the chats, with the pins and the sections
// of the open space.
func (h *Hub) flagRows(ctx context.Context) ([]db.ChatFlag, error) {
	k := keptOf(ctx)
	if k != nil && k.flags != nil {
		return *k.flags, nil
	}
	rows, err := h.q.ListChatFlags(ctx, h.ownerID)
	if err == nil {
		rows, err = h.placeInSpace(ctx, rows)
	}
	if err == nil && k != nil {
		k.flags = &rows
	}
	return rows, err
}

// snapshot runs fn on one consistent view of the database. Without it, a
// change between two queries gives results that do not match. All the queries
// of h.q with the new context use the snapshot. A nested call joins it.
func snapshot[T any](ctx context.Context, h *Hub, fn func(ctx context.Context) (T, error)) (out T, err error) {
	if ctx.Value(snapshotKey{}) != nil {
		return fn(ctx)
	}
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err = pgx.BeginTxFunc(ctx, h.pool, options, func(tx pgx.Tx) error {
		out, err = fn(context.WithValue(context.WithValue(ctx, snapshotKey{}, tx), keptKey{}, &kept{}))
		return err
	})
	return out, err
}

// onTx makes the queries of h.q use a transaction that is open. Without it,
// a read inside the transaction takes a second connection. When many
// transactions do that at the same moment, each one waits for a connection
// that the others hold, and the hub stops. A transaction that writes keeps
// nothing in memory, because its next read can give a different answer.
func onTx(ctx context.Context, tx pgx.Tx) context.Context {
	return context.WithValue(context.WithValue(ctx, snapshotKey{}, tx), keptKey{}, (*kept)(nil))
}

// database sends each query to the snapshot of the context, or to the pool.
type database struct{ pool *pgxpool.Pool }

func (d database) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if tx, ok := ctx.Value(snapshotKey{}).(pgx.Tx); ok {
		return tx.Exec(ctx, sql, args...)
	}
	return d.pool.Exec(ctx, sql, args...)
}

func (d database) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if tx, ok := ctx.Value(snapshotKey{}).(pgx.Tx); ok {
		return tx.Query(ctx, sql, args...)
	}
	return d.pool.Query(ctx, sql, args...)
}

func (d database) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if tx, ok := ctx.Value(snapshotKey{}).(pgx.Tx); ok {
		return tx.QueryRow(ctx, sql, args...)
	}
	return d.pool.QueryRow(ctx, sql, args...)
}
