package hub_test

import (
	"testing"

	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// The queries that start from a small part of a large table need their index.
func TestSpeedIndexes(t *testing.T) {
	t.Parallel()
	e := Start(t)
	for _, name := range []string{
		"message_owner_thread", "message_owner_time", "message_scheduled", "activity_unread", "activity_unseen",
		"delivery_failed", "delivery_external", "attachment_blob", "workflow_run_message",
	} {
		if n := count(t, e, "SELECT count(*) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid WHERE c.relname = $1 AND i.indisvalid", name); n != 1 {
			t.Errorf("the index %s is not ready", name)
		}
	}
}
