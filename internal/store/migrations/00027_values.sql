-- +goose Up

-- When a passkey opened Tutti for the last time.
ALTER TABLE passkey ADD COLUMN used_at timestamptz;
-- NULL for a passphrase from before this column.
ALTER TABLE settings ADD COLUMN passphrase_set_at timestamptz;

-- +goose Down
ALTER TABLE settings DROP COLUMN passphrase_set_at;
ALTER TABLE passkey DROP COLUMN used_at;
