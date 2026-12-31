-- +goose Up

-- A space holds some of the accounts of the owner. While it is open, the owner
-- sees only these. accounts has the IDs, and an account can be in many spaces.
CREATE TABLE space (
    id              text PRIMARY KEY,
    owner_id        text NOT NULL REFERENCES owner (id),
    name            text NOT NULL,
    accounts        text[] NOT NULL,
    -- True when it opens only while the hidden chats are open.
    ask_passkey     boolean NOT NULL,
    -- The place of the pinned chats in the order of its sections.
    pinned_position integer NOT NULL DEFAULT 0
);
CREATE INDEX space_owner ON space (owner_id);

-- NULL is "Everything", the view of all the accounts.
ALTER TABLE settings ADD COLUMN open_space_id text REFERENCES space (id) ON DELETE SET NULL;
ALTER TABLE section ADD COLUMN space_id text REFERENCES space (id) ON DELETE CASCADE;
ALTER TABLE workflow ADD COLUMN space_id text REFERENCES space (id) ON DELETE SET NULL;
ALTER TABLE assistant_message ADD COLUMN space_id text REFERENCES space (id) ON DELETE CASCADE;

-- The accounts of the messages that a run read, and the one that it writes from.
-- An old run gets each account that has a chat with its person.
ALTER TABLE workflow_run ADD COLUMN accounts text[] NOT NULL DEFAULT '{}';
UPDATE workflow_run r SET accounts = ARRAY(
    SELECT DISTINCT c.account_id
    FROM workflow_run old
    LEFT JOIN workflow w ON w.id = old.workflow_id
    JOIN person p ON p.id = coalesce(old.person_id, w.person_id)
    JOIN identity i ON i.person_id = coalesce(p.merged_into, p.id)
    JOIN conversation c ON c.identity_id = i.id AND c.network = coalesce(nullif(old.network, ''), w.network)
    WHERE old.id = r.id
);

-- The pin and the section of a chat in one space. chat_flags has the ones of
-- "Everything". chat_id is a person ID or a team ID.
CREATE TABLE space_chat (
    owner_id        text NOT NULL REFERENCES owner (id),
    space_id        text NOT NULL REFERENCES space (id) ON DELETE CASCADE,
    chat_id         text NOT NULL,
    pinned          boolean NOT NULL DEFAULT false,
    section_by_hand boolean NOT NULL DEFAULT false,
    section_id      text REFERENCES section (id) ON DELETE SET NULL,
    PRIMARY KEY (space_id, chat_id)
);

-- +goose Down
DROP TABLE space_chat;
ALTER TABLE workflow_run DROP COLUMN accounts;
ALTER TABLE assistant_message DROP COLUMN space_id;
ALTER TABLE workflow DROP COLUMN space_id;
ALTER TABLE section DROP COLUMN space_id;
ALTER TABLE settings DROP COLUMN open_space_id;
DROP TABLE space;
