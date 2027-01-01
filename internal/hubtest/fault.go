package hubtest

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

type faultKey struct{}

// fault makes one query of a call fail, and tells what happened before.
type fault struct {
	mu        sync.Mutex
	at        int // The number of the query that fails.
	seen      int
	sql       string // The query that failed, or empty.
	readOnly  bool   // The last transaction only reads.
	committed bool   // A transaction of the call ended well before the fault.
	// tx is the connection with an open transaction, and second is a query
	// that went to a different connection during it.
	tx     *pgx.Conn
	second string
	// names has the name of each query, in the order of the calls.
	names []string
}

// tracer looks at each query before pgx sends it.
type tracer struct{}

func (tracer) TraceQueryStart(ctx context.Context, conn *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	f, ok := ctx.Value(faultKey{}).(*fault)
	if !ok {
		return ctx
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasPrefix(q.SQL, "begin"):
		f.tx = conn
	case q.SQL == "commit" || q.SQL == "rollback":
		f.tx = nil
	case f.tx != nil && f.tx != conn && f.second == "":
		f.second = queryName(q.SQL)
	}
	if q.SQL == "rollback" {
		return ctx
	}
	f.seen++
	f.names = append(f.names, queryName(q.SQL))
	if f.seen != f.at {
		if strings.HasPrefix(q.SQL, "begin") {
			f.readOnly = strings.Contains(q.SQL, "read only")
		}
		f.committed = f.committed || (q.SQL == "commit" && f.sql == "" && !f.readOnly)
		return ctx
	}
	f.sql = queryName(q.SQL)
	// pgx sends no query with a context that ended.
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return ctx
}

// QueryNames returns a context that keeps the name of each query of its calls,
// and a function that tells how many times a query ran.
func QueryNames(ctx context.Context) (context.Context, func(name string) int) {
	f := &fault{}
	return context.WithValue(ctx, faultKey{}, f), func(name string) int {
		f.mu.Lock()
		defer f.mu.Unlock()
		n := 0
		for _, x := range f.names {
			if x == name {
				n++
			}
		}
		return n
	}
}

// queryName returns the name of a generated query, or its text.
func queryName(sql string) string {
	if name, ok := strings.CutPrefix(sql, "-- name: "); ok {
		sql, _, _ = strings.Cut(name, " ")
	}
	return sql
}

func (tracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// WithFault makes one query of the calls with this context fail: the first one
// for 1, the second one for 2.
func WithFault(ctx context.Context, at int) context.Context {
	return context.WithValue(ctx, faultKey{}, &fault{at: at})
}

// EachFault runs a call again and again. Each time, one more of its queries
// works, and the next one fails, until the complete call works. prepare makes
// the data for one call.
//
// A call must return the error. It can hide the error only after the end of
// its transaction, because the work is done then, or when the query is in
// hidden.
//
// The call must not take a second connection while it has a transaction: when
// many calls do that at the same moment, each one waits for a connection that
// the others hold, and the hub stops.
func EachFault(t *testing.T, prepare func() func(ctx context.Context) error, hidden ...string) {
	t.Helper()
	var names []string
	for at := 1; at < 300; at++ {
		call := prepare()
		f := &fault{at: at}
		err := call(context.WithValue(t.Context(), faultKey{}, f))
		f.mu.Lock()
		sql, committed, second := f.sql, f.committed, f.second
		names = f.names
		f.mu.Unlock()
		if sql == "" {
			if err != nil {
				t.Errorf("without a fault: %v", err)
			}
			if second != "" {
				t.Errorf("the query %s takes a second connection inside a transaction", second)
			}
			return
		}
		if err == nil && !committed && !slices.Contains(hidden, sql) {
			t.Errorf("query %d (%s) failed, and the call gave no error", at, sql)
		}
	}
	t.Errorf("the call never ends, with these queries: %v", names)
}

// Counted returns a context that counts the queries of its calls, and the
// number of queries until now.
func Counted(ctx context.Context) (context.Context, func() int) {
	f := &fault{at: -1}
	return context.WithValue(ctx, faultKey{}, f), func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.seen
	}
}
