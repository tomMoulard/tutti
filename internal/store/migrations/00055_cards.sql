-- +goose Up

-- A message that is a poll, an event, or shared contacts.
ALTER TABLE message ADD COLUMN card jsonb;

-- The last answer of each person to a poll or an event.
CREATE TABLE card_answer (
    message_id  text NOT NULL REFERENCES message (id) ON DELETE CASCADE,
    owner_id    text NOT NULL REFERENCES owner (id),
    -- NULL when the owner answered.
    identity_id text REFERENCES identity (id),
    choices     integer[] NOT NULL,
    answered_at timestamptz NOT NULL,
    UNIQUE NULLS NOT DISTINCT (message_id, identity_id)
);

-- True for a video that a network shows as a GIF.
ALTER TABLE attachment ADD COLUMN gif boolean NOT NULL DEFAULT false;

-- The public link of one file, for a network that cannot carry it.
CREATE TABLE file_link (
    attachment_id text PRIMARY KEY REFERENCES attachment (id) ON DELETE CASCADE,
    owner_id      text NOT NULL REFERENCES owner (id),
    secret        text NOT NULL UNIQUE,
    -- NULL until the link leaves.
    ends_at       timestamptz
);

-- +goose Down
DROP TABLE file_link;
ALTER TABLE attachment DROP COLUMN gif;
DROP TABLE card_answer;
ALTER TABLE message DROP COLUMN card;
