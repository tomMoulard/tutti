// Package files opens the files of a bridge.
package files

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // The database driver.

	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

// Folder returns the folder of this bridge.
func Folder() string { return os.Getenv(bridge.DataVariable) }

// Database opens a SQLite file that only this user can read.
func Database(ctx context.Context, folder, name string) (*sql.DB, error) {
	path := filepath.Join(folder, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // The hub selects the folder.
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	options := url.Values{"_pragma": {"foreign_keys(1)", "busy_timeout(5000)", "journal_mode(WAL)"}, "_txlock": {"immediate"}}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?"+options.Encode())
	if err != nil {
		return nil, err
	}
	return db, db.PingContext(ctx)
}
