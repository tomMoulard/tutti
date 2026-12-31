-- +goose Up

ALTER TABLE message
    -- True when the reply is in a thread that Tutti builds from quotes, because
    -- no network of the chat has threads. also_in_chat is then true too.
    ADD COLUMN from_quote boolean NOT NULL DEFAULT false,
    -- The question as the network shows it, when Tutti does not have the message.
    ADD COLUMN quoted_text text NOT NULL DEFAULT '',
    ADD COLUMN quoted_name text NOT NULL DEFAULT '',
    ADD COLUMN quoted_mine boolean NOT NULL DEFAULT false;

-- The replies from before this version. Only these networks have threads.
UPDATE message m SET from_quote = true
WHERE m.thread_id IS NOT NULL AND m.also_in_chat
  AND NOT EXISTS (
      SELECT 1 FROM conversation c
      WHERE c.id = m.conversation_id AND c.network IN ('email', 'slack', 'zulip'))
  AND NOT EXISTS (
      SELECT 1 FROM team_leg l JOIN conversation c ON c.id = l.conversation_id
      WHERE l.team_id = m.team_id AND c.network IN ('email', 'slack', 'zulip'));

-- +goose Down
ALTER TABLE message DROP COLUMN quoted_mine, DROP COLUMN quoted_name, DROP COLUMN quoted_text, DROP COLUMN from_quote;
