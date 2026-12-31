-- +goose Up
-- The options from before a change.
CREATE TABLE settings_version (
    id       text PRIMARY KEY,
    owner_id text NOT NULL REFERENCES owner (id),
    options  jsonb NOT NULL,
    until    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON settings_version (owner_id, id DESC);

-- A full set of options. While a profile is on, its options are in settings, and
-- base_options has the ones from without a profile.
CREATE TABLE profile (
    id       text PRIMARY KEY,
    owner_id text NOT NULL REFERENCES owner (id),
    name     text NOT NULL,
    space_id text REFERENCES space (id) ON DELETE SET NULL,
    options  jsonb NOT NULL,
    UNIQUE (owner_id, space_id)
);
ALTER TABLE settings ADD COLUMN profile_id text REFERENCES profile (id);
ALTER TABLE settings ADD COLUMN base_options jsonb;

CREATE TABLE webhook (
    id            text PRIMARY KEY,
    owner_id      text NOT NULL REFERENCES owner (id),
    url           text NOT NULL,
    sealed_secret bytea NOT NULL,
    off           boolean NOT NULL,
    last_at       timestamptz,
    last_error    text NOT NULL DEFAULT ''
);
CREATE INDEX ON webhook (owner_id);

-- A program that asks Tutti with MCP. token_hash is the SHA-256 of its token.
CREATE TABLE agent (
    id         text PRIMARY KEY,
    owner_id   text NOT NULL REFERENCES owner (id),
    name       text NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    added_at   timestamptz NOT NULL DEFAULT now(),
    seen_at    timestamptz
);
CREATE INDEX ON agent (owner_id);

-- The name of the agent that wrote the message, or empty.
ALTER TABLE workflow_run ADD COLUMN agent text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE workflow_run DROP COLUMN agent;
DROP TABLE agent;
DROP TABLE webhook;
ALTER TABLE settings DROP COLUMN base_options;
ALTER TABLE settings DROP COLUMN profile_id;
DROP TABLE profile;
DROP TABLE settings_version;
