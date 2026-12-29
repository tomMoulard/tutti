-- +goose Up

-- The photo of a person or of a group. Each row has exactly one of the four
-- links. The ID of a photo is the ID of its blob, and a blob never changes.
CREATE TABLE photo (
    owner_id        text NOT NULL REFERENCES owner (id),
    -- What the network shows. Without a blob, the network has no photo.
    identity_id     text UNIQUE REFERENCES identity (id) ON DELETE CASCADE,
    conversation_id text UNIQUE REFERENCES conversation (id) ON DELETE CASCADE,
    -- What an address book has.
    contact_id      text UNIQUE REFERENCES contact (id) ON DELETE CASCADE,
    -- What the owner selected. Without a blob and without follows, it is the
    -- initials.
    person_id       text UNIQUE REFERENCES person (id) ON DELETE CASCADE,
    blob_id         text REFERENCES blob (id),
    -- Tells the network which photo the hub has already.
    version         text NOT NULL DEFAULT '',
    -- An identity or 'contacts': the photo changes when that one changes.
    follows         text NOT NULL DEFAULT '',
    checked_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(identity_id, conversation_id, contact_id, person_id) = 1)
);
CREATE INDEX photo_owner ON photo (owner_id);
CREATE INDEX photo_blob ON photo (blob_id) WHERE blob_id IS NOT NULL;

-- +goose Down
DROP TABLE photo;
