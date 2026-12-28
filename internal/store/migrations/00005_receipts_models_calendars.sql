-- +goose Up
-- When the other person read the message. NULL also when they do not tell it.
ALTER TABLE delivery ADD COLUMN read_at timestamptz;
-- The same for a message that the owner wrote in the native app.
ALTER TABLE message ADD COLUMN read_at timestamptz;

-- When the owner wants to see the message again.
ALTER TABLE message ADD COLUMN remind_at timestamptz;
ALTER TABLE activity DROP CONSTRAINT activity_kind_check;
ALTER TABLE activity ADD CONSTRAINT activity_kind_check
    CHECK (kind IN ('message', 'mention', 'thread', 'reaction', 'failed', 'call', 'reminder'));

-- An LLM of the owner. One of them is in use.
CREATE TABLE llm_model (
    id         text PRIMARY KEY,
    owner_id   text NOT NULL REFERENCES owner (id),
    name       text NOT NULL,
    base_url   text NOT NULL,
    model      text NOT NULL,
    sealed_key bytea NOT NULL,
    key_end    text NOT NULL,
    in_use     boolean NOT NULL
);
CREATE UNIQUE INDEX llm_model_in_use ON llm_model (owner_id) WHERE in_use;
INSERT INTO llm_model (id, owner_id, name, base_url, model, sealed_key, key_end, in_use)
SELECT gen_random_uuid()::text, owner_id, model, base_url, model, coalesce(sealed_key, ''), '', true FROM llm_settings;
DROP TABLE llm_settings;

-- The address is a secret, because it opens the calendar without a password.
CREATE TABLE calendar (
    id         text PRIMARY KEY,
    owner_id   text NOT NULL REFERENCES owner (id),
    name       text NOT NULL,
    host       text NOT NULL,
    sealed_url bytea NOT NULL
);

-- The page of a link. An empty title means that there is nothing to show.
CREATE TABLE link_preview (
    url         text PRIMARY KEY,
    title       text NOT NULL,
    description text NOT NULL,
    image       bytea NOT NULL,
    image_type  text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
