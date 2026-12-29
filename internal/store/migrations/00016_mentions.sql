-- +goose Up
-- The persons that a message names, with the place of each name in the text.
-- NULL means nobody.
ALTER TABLE message ADD COLUMN mentions jsonb;

-- +goose Down
ALTER TABLE message DROP COLUMN mentions;
