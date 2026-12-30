-- +goose NO TRANSACTION
-- +goose Up

-- The assistant sorts the messages of a person by topic. A topic that it made
-- is only for the chat of this person. A topic without a person is for all.
ALTER TABLE topic ADD COLUMN IF NOT EXISTS person_id text REFERENCES person (id);
ALTER TABLE topic DROP CONSTRAINT IF EXISTS topic_owner_id_name_key;
DROP INDEX IF EXISTS topic_name;
CREATE UNIQUE INDEX topic_name ON topic (owner_id, (coalesce(person_id, '')), name);

-- True after the assistant looked at the message. It can stay without a topic.
-- topic_id without topic_is_manual is the choice of the assistant, and the rule
-- of the network wins over it.
ALTER TABLE message ADD COLUMN IF NOT EXISTS topic_sorted boolean NOT NULL DEFAULT false;

-- Each index is built without a lock on the writes, see 00022.
DROP INDEX CONCURRENTLY IF EXISTS message_chat_topic;
CREATE INDEX CONCURRENTLY message_chat_topic ON message (conversation_id, topic_id) WHERE topic_id IS NOT NULL;
-- Postgres looks for the messages of a topic before it deletes one.
DROP INDEX CONCURRENTLY IF EXISTS message_topic;
CREATE INDEX CONCURRENTLY message_topic ON message (topic_id) WHERE topic_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS message_topic;
DROP INDEX CONCURRENTLY IF EXISTS message_chat_topic;
UPDATE message SET topic_id = NULL
WHERE topic_id IS NOT NULL AND (NOT topic_is_manual OR topic_id IN (SELECT id FROM topic WHERE person_id IS NOT NULL));
DELETE FROM topic_rule WHERE topic_id IN (SELECT id FROM topic WHERE person_id IS NOT NULL);
DELETE FROM topic WHERE person_id IS NOT NULL;
ALTER TABLE message DROP COLUMN topic_sorted;
DROP INDEX IF EXISTS topic_name;
ALTER TABLE topic DROP COLUMN person_id;
ALTER TABLE topic ADD CONSTRAINT topic_owner_id_name_key UNIQUE (owner_id, name);
