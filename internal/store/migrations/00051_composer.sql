-- +goose Up

ALTER TABLE message
    -- When the user planned a message for later. A message that the user writes
    -- in the same chat after this time stops it.
    ADD COLUMN planned_at timestamptz,
    -- When the user wrote a message that waited for its undo time. sent_at is
    -- the end of this time.
    ADD COLUMN written_at timestamptz,
    -- True when some people of an email with many people did not get the answer.
    ADD COLUMN only_some boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE message DROP COLUMN only_some, DROP COLUMN written_at, DROP COLUMN planned_at;
