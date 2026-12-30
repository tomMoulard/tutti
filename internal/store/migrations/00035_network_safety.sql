-- +goose Up
-- The time after which the new messages of a conversation delete themselves.
-- timer_at is the time of the last change, because a network can repeat it.
ALTER TABLE conversation
    ADD COLUMN timer_seconds integer NOT NULL DEFAULT 0,
    ADD COLUMN timer_at timestamptz;

-- expires_at is NULL while the time did not start. kept is true when the time
-- is over and the user wanted the copy. An old message has no known time.
ALTER TABLE message
    ADD COLUMN timer_seconds integer NOT NULL DEFAULT 0,
    ADD COLUMN expires_at timestamptz,
    ADD COLUMN kept boolean NOT NULL DEFAULT false;
CREATE INDEX message_expires ON message (owner_id, expires_at) WHERE expires_at IS NOT NULL AND NOT kept;

ALTER TABLE identity ADD COLUMN blocked boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE identity DROP COLUMN blocked;
DROP INDEX message_expires;
ALTER TABLE message DROP COLUMN kept, DROP COLUMN expires_at, DROP COLUMN timer_seconds;
ALTER TABLE conversation DROP COLUMN timer_at, DROP COLUMN timer_seconds;
