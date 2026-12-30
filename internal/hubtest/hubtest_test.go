package hubtest

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tomMoulard/tutti/internal/store"
)

// column runs a query and gives its first column.
func column(t *testing.T, pool *pgxpool.Pool, sql string) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), sql)
	if err != nil {
		t.Fatal(err)
	}
	return Must(pgx.CollectRows(rows, pgx.RowTo[string]))(t)
}

// The database of a test is a copy, and it is the same as a new database
// after all the migrations.
func TestDatabaseIsACopyOfTheMigrations(t *testing.T) {
	t.Parallel()
	one, two := database(t), database(t)
	const times = "SELECT version_id || ' ' || tstamp FROM goose_db_version ORDER BY id"
	if a, b := column(t, one, times), column(t, two, times); len(a) < 2 || !slices.Equal(a, b) {
		t.Errorf("each database runs the migrations:\n%v\n%v", a, b)
	}

	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := one.Exec(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := one.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	fresh := Must(store.Open(t.Context(), databaseURL(name)))(t)
	defer fresh.Close()
	for _, sql := range []string{
		`SELECT concat_ws(' ', table_name, column_name, data_type, is_nullable, column_default)
			FROM information_schema.columns WHERE table_schema = 'public' ORDER BY 1`,
		"SELECT indexdef FROM pg_indexes WHERE schemaname = 'public' ORDER BY 1",
		"SELECT conrelid::regclass || ' ' || pg_get_constraintdef(oid) FROM pg_constraint WHERE connamespace = 'public'::regnamespace ORDER BY 1",
		"SELECT version_id::text FROM goose_db_version ORDER BY id",
		"SELECT line || ' ' || version FROM river_migration ORDER BY 1",
	} {
		if want, got := column(t, fresh, sql), column(t, one, sql); len(want) == 0 || !slices.Equal(want, got) {
			t.Errorf("%s\n got %v\nwant %v", sql, got, want)
		}
	}
}
