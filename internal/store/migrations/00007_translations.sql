-- +goose Up

-- The automatic translation of a received message. An empty body means that
-- the user reads the language of the message. After an edit, source differs
-- from the message and the row has no effect.
CREATE TABLE message_translation (
    message_id text PRIMARY KEY REFERENCES message (id) ON DELETE CASCADE,
    owner_id   text NOT NULL,
    languages  text NOT NULL, -- The languages of the user at that time, with a comma between them.
    source     text NOT NULL, -- The MD5 sum of the message.
    body       text NOT NULL
);
