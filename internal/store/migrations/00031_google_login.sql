-- +goose Up

-- The Google account that logs in this user. google_sub is the ID that Google
-- never changes and never gives to a different person. The address can change, so
-- it is only for the eyes of the user.
ALTER TABLE owner ADD COLUMN google_sub text;
ALTER TABLE owner ADD COLUMN google_address text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX owner_google ON owner (google_sub);

-- +goose Down
ALTER TABLE owner DROP COLUMN google_address;
ALTER TABLE owner DROP COLUMN google_sub;
