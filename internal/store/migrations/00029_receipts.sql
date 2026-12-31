-- +goose Up

-- When the message left, and when it was on the device of the other person. NULL
-- also when the network does not tell it.
ALTER TABLE delivery ADD COLUMN sent_at timestamptz, ADD COLUMN received_at timestamptz;
-- The same for a message that the owner wrote in the native app.
ALTER TABLE message ADD COLUMN received_at timestamptz;

-- What each member of a group did with a message of the owner. A direct
-- conversation has one person, so its times are in the delivery.
CREATE TABLE message_receipt (
    owner_id    text NOT NULL REFERENCES owner (id),
    message_id  text NOT NULL REFERENCES message (id) ON DELETE CASCADE,
    identity_id text NOT NULL REFERENCES identity (id),
    received_at timestamptz,
    read_at     timestamptz,
    PRIMARY KEY (message_id, identity_id)
);

-- +goose Down
DROP TABLE message_receipt;
ALTER TABLE message DROP COLUMN received_at;
ALTER TABLE delivery DROP COLUMN received_at, DROP COLUMN sent_at;
