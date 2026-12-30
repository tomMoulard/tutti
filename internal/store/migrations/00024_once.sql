-- +goose Up

-- A file that the person sent to open one time. It never has a blob. opened_at
-- is the time when the user opened it in Tutti. remote is empty from the end of
-- its download. With a remote, opened_at is the start of a download.
ALTER TABLE attachment ADD COLUMN once boolean NOT NULL DEFAULT false;
ALTER TABLE attachment ADD COLUMN opened_at timestamptz;

-- +goose Down
ALTER TABLE attachment DROP COLUMN opened_at;
ALTER TABLE attachment DROP COLUMN once;
