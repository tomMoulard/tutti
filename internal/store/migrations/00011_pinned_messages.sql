-- +goose Up

-- A message that the user keeps at the top of its chat.
ALTER TABLE message ADD COLUMN pinned_at timestamptz;
CREATE INDEX message_pinned ON message (owner_id, pinned_at) WHERE pinned_at IS NOT NULL;
