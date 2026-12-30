-- +goose Up
-- The Android app gets its notifications from Firebase. Its address there is
-- in the column endpoint, and it has a key and a secret as a browser has.
ALTER TABLE push_device ADD COLUMN firebase boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE push_device DROP COLUMN firebase;
