-- +goose Up

-- A message that is a place: its name, its address, and its point.
ALTER TABLE message ADD COLUMN place jsonb;

-- A message that is a live location, of the owner or of a different person.
-- Only the last position is here, and it goes away at the end.
CREATE TABLE live_location (
    message_id text PRIMARY KEY REFERENCES message (id) ON DELETE CASCADE,
    owner_id   text NOT NULL REFERENCES owner (id),
    place      jsonb,
    seen_at    timestamptz NOT NULL,
    ends_at    timestamptz NOT NULL,
    ended_at   timestamptz,
    -- The address of the public page. NULL without a page, and after the end.
    secret     text UNIQUE
);
CREATE INDEX live_location_owner ON live_location (owner_id) WHERE ended_at IS NULL;

-- True when a send ended without a result, so the message is possibly there. A
-- second try does not take back the first one.
ALTER TABLE delivery ADD COLUMN unsure boolean NOT NULL DEFAULT false;
