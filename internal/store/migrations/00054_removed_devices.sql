-- +goose Up
-- The user removed the device from the notifications. The next start of its page
-- must not bring it back.
ALTER TABLE session ADD COLUMN push_removed boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE session DROP COLUMN push_removed;
