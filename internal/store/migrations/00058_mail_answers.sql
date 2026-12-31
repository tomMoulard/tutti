-- +goose Up
-- The chat of an email with many people has no threads, so it shows each answer.
UPDATE message m SET also_in_chat = true
FROM team t, team_leg l, conversation c
WHERE t.id = m.team_id AND t.mode = 'native' AND l.team_id = t.id AND c.id = l.conversation_id AND c.network = 'email'
  AND m.thread_id IS NOT NULL AND NOT m.also_in_chat;

-- +goose Down
