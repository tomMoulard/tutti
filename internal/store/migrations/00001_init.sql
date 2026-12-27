-- +goose Up
-- All IDs are UUIDv7 text, so ORDER BY id follows creation order.
CREATE TABLE owner (
    id   text PRIMARY KEY,
    name text NOT NULL
);

-- One login of the owner on one network.
CREATE TABLE account (
    id       text PRIMARY KEY,
    owner_id text NOT NULL REFERENCES owner (id),
    network  text NOT NULL,
    UNIQUE (owner_id, network)
);

CREATE TABLE person (
    id          text PRIMARY KEY,
    owner_id    text NOT NULL REFERENCES owner (id),
    name        text NOT NULL,
    -- Set while this person is merged into another one.
    merged_into text REFERENCES person (id),
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- One address of a person on one network.
CREATE TABLE identity (
    id           text PRIMARY KEY,
    owner_id     text NOT NULL REFERENCES owner (id),
    person_id    text NOT NULL REFERENCES person (id),
    network      text NOT NULL,
    address      text NOT NULL,
    display_name text NOT NULL,
    -- Normalized. Used only to suggest merges.
    phone        text NOT NULL DEFAULT '',
    email        text NOT NULL DEFAULT '',
    UNIQUE (owner_id, network, address)
);
CREATE INDEX identity_person ON identity (person_id);

CREATE TABLE person_merge (
    id               text PRIMARY KEY,
    owner_id         text NOT NULL REFERENCES owner (id),
    kept_person_id   text NOT NULL REFERENCES person (id),
    merged_person_id text NOT NULL REFERENCES person (id),
    -- The identities that moved. An undo moves exactly these back.
    identity_ids     text[] NOT NULL,
    undone_at        timestamptz
);

-- Two persons that the owner said are not the same. person_a < person_b.
CREATE TABLE merge_dismissal (
    owner_id text NOT NULL REFERENCES owner (id),
    person_a text NOT NULL REFERENCES person (id),
    person_b text NOT NULL REFERENCES person (id),
    PRIMARY KEY (person_a, person_b)
);

CREATE TABLE topic (
    id       text PRIMARY KEY,
    owner_id text NOT NULL REFERENCES owner (id),
    name     text NOT NULL,
    UNIQUE (owner_id, name)
);

CREATE TABLE topic_rule (
    owner_id  text NOT NULL REFERENCES owner (id),
    person_id text NOT NULL REFERENCES person (id),
    network   text NOT NULL,
    topic_id  text NOT NULL REFERENCES topic (id),
    PRIMARY KEY (person_id, network)
);

-- A thread on one network.
CREATE TABLE conversation (
    id          text PRIMARY KEY,
    owner_id    text NOT NULL REFERENCES owner (id),
    account_id  text NOT NULL REFERENCES account (id),
    network     text NOT NULL,
    external_id text NOT NULL,
    -- Set for a direct conversation, NULL for a group.
    identity_id text REFERENCES identity (id),
    UNIQUE (account_id, external_id)
);
CREATE INDEX conversation_identity ON conversation (identity_id);

CREATE TABLE team (
    id         text PRIMARY KEY,
    owner_id   text NOT NULL REFERENCES owner (id),
    name       text NOT NULL,
    mode       text NOT NULL CHECK (mode IN ('native', 'relay')),
    tag        text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_id, tag)
);

CREATE TABLE team_member (
    owner_id    text NOT NULL REFERENCES owner (id),
    team_id     text NOT NULL REFERENCES team (id),
    identity_id text NOT NULL REFERENCES identity (id),
    PRIMARY KEY (team_id, identity_id)
);

-- One conversation that carries a team. A native team has one leg. A relay team
-- has one group leg per network, and one direct leg per member on a network
-- that has no groups.
CREATE TABLE team_leg (
    owner_id        text NOT NULL REFERENCES owner (id),
    team_id         text NOT NULL REFERENCES team (id),
    conversation_id text NOT NULL REFERENCES conversation (id),
    PRIMARY KEY (team_id, conversation_id)
);
CREATE INDEX team_leg_conversation ON team_leg (conversation_id);

CREATE TABLE message (
    id                 text PRIMARY KEY,
    owner_id           text NOT NULL REFERENCES owner (id),
    -- NULL for a message that the owner wrote to a team.
    conversation_id    text REFERENCES conversation (id),
    team_id            text REFERENCES team (id),
    -- NULL when the owner is the sender.
    sender_identity_id text REFERENCES identity (id),
    -- The ID on the network. NULL for a message written in Tutti.
    external_id        text,
    client_id          text,
    body               text NOT NULL,
    notice             boolean NOT NULL DEFAULT false,
    topic_is_manual    boolean NOT NULL DEFAULT false,
    topic_id           text REFERENCES topic (id),
    sent_at            timestamptz NOT NULL,
    edited_at          timestamptz,
    deleted_at         timestamptz,
    -- True when a workflow wrote the message.
    automated          boolean NOT NULL DEFAULT false,
    -- Set while the message waits for its time.
    scheduled_at       timestamptz,
    CHECK (conversation_id IS NOT NULL OR team_id IS NOT NULL),
    UNIQUE (conversation_id, external_id),
    UNIQUE (owner_id, client_id)
);
CREATE INDEX message_conversation_time ON message (conversation_id, sent_at DESC, id DESC);
CREATE INDEX message_team_time ON message (team_id, sent_at DESC, id DESC) WHERE team_id IS NOT NULL;

-- One copy of a message that goes out to one conversation.
CREATE TABLE delivery (
    id              text PRIMARY KEY,
    owner_id        text NOT NULL REFERENCES owner (id),
    message_id      text NOT NULL REFERENCES message (id),
    conversation_id text NOT NULL REFERENCES conversation (id),
    body            text NOT NULL,
    status          text NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'sending', 'sent', 'failed')),
    error           text NOT NULL DEFAULT '',
    external_id     text,
    UNIQUE (message_id, conversation_id),
    UNIQUE (conversation_id, external_id)
);

CREATE TABLE call (
    id           text PRIMARY KEY,
    owner_id     text NOT NULL REFERENCES owner (id),
    identity_id  text NOT NULL REFERENCES identity (id),
    network      text NOT NULL,
    incoming     boolean NOT NULL,
    state        text NOT NULL CHECK (state IN ('ringing', 'connected', 'ended', 'failed')),
    error        text NOT NULL DEFAULT '',
    started_at   timestamptz NOT NULL,
    connected_at timestamptz,
    ended_at     timestamptz
);
CREATE INDEX call_active ON call (owner_id) WHERE state IN ('ringing', 'connected');

CREATE TABLE settings (
    owner_id          text PRIMARY KEY REFERENCES owner (id),
    theme             integer NOT NULL DEFAULT 0,
    text_size         integer NOT NULL DEFAULT 0,
    enter_is_send     boolean NOT NULL DEFAULT true,
    auto_lock_minutes integer NOT NULL DEFAULT 5 CHECK (auto_lock_minutes BETWEEN 1 AND 60),
    -- Argon2id. NULL until the owner sets a passphrase.
    passphrase_salt   bytea,
    passphrase_hash   bytea
);

-- chat_id is a person ID or a team ID.
CREATE TABLE chat_flags (
    owner_id text NOT NULL REFERENCES owner (id),
    chat_id  text NOT NULL,
    pinned   boolean NOT NULL,
    archived boolean NOT NULL,
    hidden   boolean NOT NULL,
    PRIMARY KEY (owner_id, chat_id)
);

CREATE TABLE llm_settings (
    owner_id   text PRIMARY KEY REFERENCES owner (id),
    base_url   text NOT NULL,
    model      text NOT NULL,
    -- Encrypted with the secret of the hub, see internal/secret.
    sealed_key bytea NOT NULL
);

CREATE TABLE workflow (
    id                  text PRIMARY KEY,
    owner_id            text NOT NULL REFERENCES owner (id),
    name                text NOT NULL,
    person_id           text REFERENCES person (id),
    team_id             text REFERENCES team (id),
    network             text NOT NULL,
    instructions        text NOT NULL,
    min_interval_sec    bigint NOT NULL CHECK (min_interval_sec >= 60),
    max_interval_sec    bigint NOT NULL,
    window_start_minute integer NOT NULL CHECK (window_start_minute BETWEEN 0 AND 1439),
    window_end_minute   integer NOT NULL CHECK (window_end_minute BETWEEN 1 AND 1440),
    time_zone           text NOT NULL,
    auto_send           boolean NOT NULL,
    enabled             boolean NOT NULL,
    next_run_at         timestamptz,
    CHECK (max_interval_sec >= min_interval_sec),
    CHECK (window_end_minute > window_start_minute),
    CHECK ((person_id IS NULL) <> (team_id IS NULL))
);

CREATE TABLE workflow_run (
    id          text PRIMARY KEY,
    owner_id    text NOT NULL REFERENCES owner (id),
    workflow_id text NOT NULL REFERENCES workflow (id) ON DELETE CASCADE,
    status      text NOT NULL CHECK (status IN ('waiting', 'sent', 'dismissed', 'skipped', 'failed')),
    body        text NOT NULL DEFAULT '',
    error       text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX workflow_run_workflow ON workflow_run (workflow_id, id DESC);

-- +goose Down
DROP TABLE workflow_run, workflow, llm_settings, chat_flags, settings, call, delivery, message, team_leg, team_member, team, conversation,
    topic_rule, topic, merge_dismissal, person_merge, identity, person, account, owner;
