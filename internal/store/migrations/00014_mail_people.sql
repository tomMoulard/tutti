-- +goose Up
-- The people who got an email. Position keeps the order of the email. An empty
-- identity is the owner.
CREATE TABLE message_receiver (
    owner_id    text NOT NULL REFERENCES owner (id),
    message_id  text NOT NULL REFERENCES message (id) ON DELETE CASCADE,
    position    integer NOT NULL,
    identity_id text REFERENCES identity (id),
    copy        boolean NOT NULL DEFAULT false,
    PRIMARY KEY (message_id, position)
);
ALTER TABLE message ADD COLUMN subject text NOT NULL DEFAULT '';
-- Set for an answer to one person in an email with many people. The message is
-- in the team, and the chat with this person shows it too.
ALTER TABLE message ADD COLUMN only_identity_id text REFERENCES identity (id);
CREATE INDEX message_only_identity ON message (only_identity_id) WHERE only_identity_id IS NOT NULL;
CREATE INDEX message_external ON message (owner_id, external_id) WHERE external_id IS NOT NULL;
-- Set for a person who joined an email after its start.
ALTER TABLE team_member ADD COLUMN added_at timestamptz;
ALTER TABLE team_member ADD COLUMN added_by text REFERENCES identity (id);

-- +goose Down
ALTER TABLE team_member DROP COLUMN added_by;
ALTER TABLE team_member DROP COLUMN added_at;
DROP INDEX message_external;
DROP INDEX message_only_identity;
ALTER TABLE message DROP COLUMN only_identity_id;
ALTER TABLE message DROP COLUMN subject;
DROP TABLE message_receiver;
