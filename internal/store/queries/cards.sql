-- name: SetCardAnswer :exec
INSERT INTO card_answer (message_id, owner_id, identity_id, choices, answered_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (message_id, identity_id) DO UPDATE SET choices = excluded.choices, answered_at = excluded.answered_at
WHERE card_answer.answered_at <= excluded.answered_at;

-- name: ListCardAnswers :many
SELECT a.message_id, a.identity_id, a.choices, coalesce(i.display_name, '')::text AS name, coalesce(i.person_id, '')::text AS person_id
FROM card_answer a LEFT JOIN identity i ON i.id = a.identity_id
WHERE a.owner_id = $1 AND a.message_id = ANY (@message_ids::text[]) AND a.choices <> '{}'
ORDER BY a.answered_at, i.id;

-- name: GetCard :one
SELECT card FROM message WHERE owner_id = $1 AND id = $2 AND card IS NOT NULL AND deleted_at IS NULL;

-- name: SetCard :exec
UPDATE message SET card = $3 WHERE owner_id = $1 AND id = $2 AND deleted_at IS NULL;

-- name: LastPollAsText :one
-- The last poll that a conversation got as a numbered list.
SELECT m.id, m.card FROM delivery d JOIN message m ON m.id = d.message_id
WHERE d.owner_id = @owner_id AND d.conversation_id = @conversation_id AND d.status = 'sent' AND d.body <> ''
  AND m.card -> 'poll' IS NOT NULL AND m.deleted_at IS NULL AND m.sent_at > @since::timestamptz
ORDER BY m.sent_at DESC, m.id DESC LIMIT 1;
