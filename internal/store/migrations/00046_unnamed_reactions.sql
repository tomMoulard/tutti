-- +goose Up
-- How many people put an emoji on a message, when the network does not say who.
CREATE TABLE unnamed_reaction (
    message_id text NOT NULL REFERENCES message (id) ON DELETE CASCADE,
    emoji      text NOT NULL,
    owner_id   text NOT NULL REFERENCES owner (id),
    people     integer NOT NULL,
    PRIMARY KEY (message_id, emoji)
);

-- +goose Down
DROP TABLE unnamed_reaction;
