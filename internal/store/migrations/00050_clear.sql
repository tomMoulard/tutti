-- +goose Up
-- What a picture shows on its clear background: 'colored', 'dark', or 'light',
-- and an empty text when the background is not clear. NULL until Tutti looks.
ALTER TABLE attachment ADD COLUMN clear text;

-- +goose Down
ALTER TABLE attachment DROP COLUMN clear;
