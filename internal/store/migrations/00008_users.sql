-- +goose Up

-- Each owner is a user with a name and a password. The owner "me" is the first
-- user. It holds the data from before the accounts, and gets its password when
-- the user creates the account.
ALTER TABLE owner ADD COLUMN password_salt bytea;
ALTER TABLE owner ADD COLUMN password_hash bytea; -- Argon2id.
CREATE UNIQUE INDEX owner_name ON owner (lower(name));

-- A device where a user is logged in. Only the device has the token.
CREATE TABLE session (
    token_hash bytea PRIMARY KEY,
    owner_id   text NOT NULL REFERENCES owner (id),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX session_owner ON session (owner_id);
