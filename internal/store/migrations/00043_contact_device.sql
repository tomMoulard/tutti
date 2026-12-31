-- +goose Up

-- The random name of the device that gave the contact. It is empty for the
-- computer of the hub, a file, and an older import.
ALTER TABLE contact ADD COLUMN device text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE contact DROP COLUMN device;
