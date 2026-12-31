-- +goose Up

-- The Apple account that logs in this user. As for Google, only apple_sub
-- identifies it, and the address is only for the eyes of the user.
ALTER TABLE owner ADD COLUMN apple_sub text;
ALTER TABLE owner ADD COLUMN apple_address text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX owner_apple ON owner (apple_sub);

-- +goose Down
ALTER TABLE owner DROP COLUMN apple_address;
ALTER TABLE owner DROP COLUMN apple_sub;
