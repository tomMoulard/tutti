-- +goose Up

-- A browser that gets the notifications while Tutti is closed. It belongs to a
-- session, so a log out also stops its notifications.
CREATE TABLE push_device (
    session_hash bytea PRIMARY KEY REFERENCES session (token_hash) ON DELETE CASCADE,
    owner_id     text NOT NULL REFERENCES owner (id),
    endpoint     text NOT NULL UNIQUE, -- The address at the push service of the browser.
    public_key   bytea NOT NULL,       -- Only the browser can read a text for this key.
    auth         bytea NOT NULL,
    phone        boolean NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX push_device_owner ON push_device (owner_id);
