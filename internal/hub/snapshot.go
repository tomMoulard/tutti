package hub

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type snapshotKey struct{}

// snapshot runs fn on one consistent view of the database. Without it, a
// change between two queries gives results that do not match. All the queries
// of h.q with the new context use the snapshot. A nested call joins it.
func snapshot[T any](ctx context.Context, h *Hub, fn func(ctx context.Context) (T, error)) (out T, err error) {
	if ctx.Value(snapshotKey{}) != nil {
		return fn(ctx)
	}
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err = pgx.BeginTxFunc(ctx, h.pool, options, func(tx pgx.Tx) error {
		out, err = fn(context.WithValue(ctx, snapshotKey{}, tx))
		return err
	})
	return out, err
}

// onTx makes the queries of h.q use a transaction that is open. Without it,
// a read inside the transaction takes a second connection. When many
// transactions do that at the same moment, each one waits for a connection
// that the others hold, and the hub stops.
func onTx(ctx context.Context, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, snapshotKey{}, tx)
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
