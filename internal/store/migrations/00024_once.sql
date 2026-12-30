-- +goose Up

-- A file that the person sent to open one time. It never has a blob. opened_at
-- is the time when the user opened it in Tutti, and remote is empty from then.
ALTER TABLE attachment ADD COLUMN once boolean NOT NULL DEFAULT false;
ALTER TABLE attachment ADD COLUMN opened_at timestamptz;

-- +goose Down
ALTER TABLE attachment DROP COLUMN opened_at;
ALTER TABLE attachment DROP COLUMN once;
