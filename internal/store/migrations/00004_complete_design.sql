-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- A message that the owner did not read. The messages that exist now are read.
ALTER TABLE message ADD COLUMN unread boolean NOT NULL DEFAULT false;
-- The message that this one answers.
ALTER TABLE message ADD COLUMN reply_to_id text REFERENCES message (id) ON DELETE SET NULL;
-- The first message of the thread. NULL for the first message itself.
ALTER TABLE message ADD COLUMN thread_id text REFERENCES message (id) ON DELETE SET NULL;
-- True when a reply is also in the chat, and not only in its thread.
ALTER TABLE message ADD COLUMN also_in_chat boolean NOT NULL DEFAULT false;
-- The author of a forwarded message. Empty for a message that is not forwarded.
ALTER TABLE message ADD COLUMN forwarded_from text NOT NULL DEFAULT '';
-- True while the message waits because of the "undo send" option.
ALTER TABLE message ADD COLUMN held boolean NOT NULL DEFAULT false;
CREATE INDEX message_unread ON message (owner_id) WHERE unread;
CREATE INDEX message_thread ON message (thread_id, sent_at) WHERE thread_id IS NOT NULL;
CREATE INDEX message_reply ON message (reply_to_id) WHERE reply_to_id IS NOT NULL;
CREATE INDEX message_text ON message USING gin (body gin_trgm_ops);

-- The content of a file. Many attachments can use it after a forward.
CREATE TABLE blob (
    id   text PRIMARY KEY,
    data bytea NOT NULL
);

CREATE TABLE attachment (
    id          text PRIMARY KEY,
    owner_id    text NOT NULL REFERENCES owner (id),
    -- NULL between the upload and the send.
    message_id  text REFERENCES message (id) ON DELETE CASCADE,
    name        text NOT NULL,
    media_type  text NOT NULL,
    size        bigint NOT NULL,
    voice       boolean NOT NULL DEFAULT false,
    duration_ms integer NOT NULL DEFAULT 0,
    -- NULL until the first download from the network.
    blob_id     text REFERENCES blob (id),
    -- The place of the file on the network, for the download.
    remote      text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX attachment_message ON attachment (message_id, id);

CREATE TABLE reaction (
    id          text PRIMARY KEY,
    owner_id    text NOT NULL REFERENCES owner (id),
    message_id  text NOT NULL REFERENCES message (id) ON DELETE CASCADE,
    -- NULL when the owner reacted.
    identity_id text REFERENCES identity (id),
    emoji       text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE NULLS NOT DISTINCT (message_id, identity_id, emoji)
);

-- A group of chats in the list, with a name.
CREATE TABLE section (
    id       text PRIMARY KEY,
    owner_id text NOT NULL REFERENCES owner (id),
    name     text NOT NULL,
    emoji    text NOT NULL,
    position integer NOT NULL,
    -- A chat on one of these networks goes here, if the owner did not move it.
    networks text[] NOT NULL
);
ALTER TABLE chat_flags ALTER COLUMN pinned SET DEFAULT false;
ALTER TABLE chat_flags ALTER COLUMN archived SET DEFAULT false;
ALTER TABLE chat_flags ALTER COLUMN hidden SET DEFAULT false;
ALTER TABLE chat_flags ADD COLUMN muted boolean NOT NULL DEFAULT false;
-- True when the owner selected the section. A NULL section is then "no section".
ALTER TABLE chat_flags ADD COLUMN section_by_hand boolean NOT NULL DEFAULT false;
ALTER TABLE chat_flags ADD COLUMN section_id text REFERENCES section (id) ON DELETE SET NULL;
-- The ChatOptions message of the API as JSON.
ALTER TABLE chat_flags ADD COLUMN options jsonb NOT NULL DEFAULT '{}';

-- Something that the owner possibly wants to see.
CREATE TABLE activity (
    id          text PRIMARY KEY,
    owner_id    text NOT NULL REFERENCES owner (id),
    kind        text NOT NULL CHECK (kind IN ('message', 'mention', 'thread', 'reaction', 'failed', 'call')),
    -- NULL when no other person did it.
    identity_id text REFERENCES identity (id),
    message_id  text REFERENCES message (id) ON DELETE CASCADE,
    call_id     text REFERENCES call (id) ON DELETE CASCADE,
    emoji       text NOT NULL DEFAULT '',
    unread      boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX activity_owner ON activity (owner_id, created_at DESC);
CREATE INDEX activity_message ON activity (message_id);

-- The conversation of the owner with the assistant.
CREATE TABLE assistant_message (
    id          text PRIMARY KEY,
    owner_id    text NOT NULL REFERENCES owner (id),
    from_me     boolean NOT NULL,
    body        text NOT NULL,
    -- A workflow that the assistant proposed.
    workflow_id text REFERENCES workflow (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- What starts a workflow, and its steps before the message. See the API.
ALTER TABLE workflow ADD COLUMN plan jsonb NOT NULL DEFAULT '{}';
-- An answer of the assistant is a run without a workflow.
ALTER TABLE workflow_run ALTER COLUMN workflow_id DROP NOT NULL;
ALTER TABLE workflow_run ADD COLUMN person_id text REFERENCES person (id);
ALTER TABLE workflow_run ADD COLUMN team_id text REFERENCES team (id);
ALTER TABLE workflow_run ADD COLUMN network text NOT NULL DEFAULT '';
-- The message that started the run.
ALTER TABLE workflow_run ADD COLUMN message_id text REFERENCES message (id) ON DELETE SET NULL;
ALTER TABLE workflow_run ADD COLUMN steps jsonb NOT NULL DEFAULT '[]';

-- A key of the device that opens the hidden chats, for example with a finger.
CREATE TABLE passkey (
    id         text PRIMARY KEY,
    owner_id   text NOT NULL REFERENCES owner (id),
    name       text NOT NULL,
    credential jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
