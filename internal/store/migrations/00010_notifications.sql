-- +goose Up

-- The dot of the activity goes away when the user opens the activity.
ALTER TABLE activity ADD COLUMN seen boolean NOT NULL DEFAULT true;
ALTER TABLE activity ALTER COLUMN seen SET DEFAULT false;

-- The messages that did not tell the user, until the next summary.
CREATE TABLE silent_message (
    message_id text PRIMARY KEY REFERENCES message (id) ON DELETE CASCADE,
    owner_id   text NOT NULL REFERENCES owner (id)
);
CREATE INDEX silent_message_owner ON silent_message (owner_id);
