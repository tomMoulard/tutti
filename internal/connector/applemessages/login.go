// Package applemessages connects the Messages app of this Mac: iMessage, and
// the SMS of an iPhone that forwards its text messages to the Mac. It reads the
// database of the app, and asks the app to send.
package applemessages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // The driver of the database.

	"github.com/tomMoulard/tutti/internal/connector"
)

// Driver connects to the Messages app.
type Driver struct {
	// Database is the file of the Messages app.
	Database string
	// Outbox is a folder that the Messages app can read.
	Outbox string
	// Script runs an AppleScript with arguments. A test replaces it.
	Script func(ctx context.Context, script string, args ...string) error
}

var _ connector.Driver = Driver{}

// New returns the driver for the user of this Mac.
func New() (Driver, error) {
	home, err := os.UserHomeDir()
	return Driver{
		Database: filepath.Join(home, "Library/Messages/chat.db"),
		// The Messages app does not open files from most other folders.
		Outbox: filepath.Join(home, "Pictures"),
		Script: osascript,
	}, err
}

func osascript(ctx context.Context, script string, args ...string) error {
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", append([]string{"-"}, args...)...) //nolint:gosec // The arguments are data for the script.
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("the Messages app answered: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// Network implements connector.Driver.
func (Driver) Network() string { return "imessage" }

// Form implements connector.Driver.
func (Driver) Form() connector.Form {
	return connector.Form{
		Help: "Tutti uses the Messages app of this Mac, so first log in there. For SMS, open Settings on your iPhone, " +
			"then Apps, Messages, Text Message Forwarding, and select this Mac. " +
			"In System Settings of this Mac, Privacy & Security, Full Disk Access, permit the program that starts Tutti (for example your terminal), and start Tutti again.",
		Links: []connector.Link{
			{Label: "Open Full Disk Access", URL: "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"},
		},
		Action: "Connect Messages",
	}
}

// Start implements connector.Driver.
func (d Driver) Start(ctx context.Context, _ map[string]string) (*connector.Pending, error) {
	db, err := d.open()
	if err != nil {
		return nil, err
	}
	defer db.Close() //nolint:errcheck // Tutti only reads.
	var chats int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM chat").Scan(&chats); err != nil {
		return nil, fmt.Errorf("%w: Tutti cannot read the messages of this Mac. Permit Full Disk Access, and start Tutti again", connector.ErrLogin)
	}
	if chats == 0 {
		return nil, fmt.Errorf("%w: the Messages app has no messages. Log in there first, and wait for your chats", connector.ErrLogin)
	}
	// macOS asks the user for the permission now, and not at the first message.
	if err := d.Script(ctx, "tell application \"Messages\" to count accounts"); err != nil {
		return nil, fmt.Errorf("%w: %w", connector.ErrLogin, err)
	}
	return connector.Done(struct{}{}, "This Mac")
}

// Open implements connector.Driver.
func (d Driver) Open(json.RawMessage, func(json.RawMessage) error) (connector.Connector, error) {
	db, err := d.open()
	if err != nil {
		return nil, err
	}
	return &Connector{driver: d, db: db}, nil
}

func (d Driver) open() (*sql.DB, error) {
	if d.Database == "" {
		return nil, errors.New("the Messages database has no path")
	}
	// Tutti never writes in the database of Apple.
	u := url.URL{Scheme: "file", Path: d.Database, RawQuery: "mode=ro&_pragma=busy_timeout(5000)&_pragma=query_only(1)"}
	return sql.Open("sqlite", u.String())
}
