-- +goose Up

-- Each chain of replies is a thread, also on a network without threads. There,
-- the replies stay in the chat.
WITH RECURSIVE chain AS (
    SELECT id, id AS root FROM message WHERE reply_to_id IS NULL
    UNION ALL
    SELECT m.id, c.root FROM message m JOIN chain c ON m.reply_to_id = c.id
)
UPDATE message m SET thread_id = c.root, also_in_chat = true
FROM chain c WHERE c.id = m.id AND m.reply_to_id IS NOT NULL AND m.thread_id IS NULL;

-- The messages from before the activity, or that the owner read in another app.
INSERT INTO activity (id, owner_id, kind, identity_id, message_id, unread, created_at)
SELECT gen_random_uuid()::text, m.owner_id, 'message', m.sender_identity_id, m.id, m.unread, m.sent_at
FROM message m
WHERE m.team_id IS NULL AND m.sender_identity_id IS NOT NULL AND m.scheduled_at IS NULL AND NOT m.notice
  AND NOT EXISTS (SELECT 1 FROM activity a WHERE a.message_id = m.id);
