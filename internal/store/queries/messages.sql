-- name: UpsertConversation :one
INSERT INTO conversation (id, owner_id, account_id, network, external_id, identity_id)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (account_id, external_id) DO UPDATE SET external_id = excluded.external_id
RETURNING *;

-- name: FindConversation :one
SELECT * FROM conversation WHERE owner_id = $1 AND network = $2 AND external_id = $3;

-- name: CreateMessage :one
-- Returns no row when the message exists already.
INSERT INTO message (id, owner_id, conversation_id, team_id, sender_identity_id, external_id,
                     client_id, body, notice, topic_is_manual, topic_id, sent_at, scheduled_at, automated)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: FindMessageByClientID :one
SELECT id FROM message WHERE owner_id = $1 AND client_id = $2;

-- name: EditMessage :one
UPDATE message SET body = @body, edited_at = @at
WHERE owner_id = @owner_id AND conversation_id = @conversation_id AND external_id = @external_id
RETURNING id, team_id;

-- name: DeleteMessage :one
UPDATE message SET body = '', deleted_at = @at
WHERE owner_id = @owner_id AND conversation_id = @conversation_id AND external_id = @external_id
RETURNING id, team_id;

-- name: SetMessageTopic :one
UPDATE message SET topic_is_manual = $3, topic_id = $4
WHERE message.owner_id = $1 AND message.id = $2 AND team_id IS NULL
RETURNING conversation_id;

-- name: ListPersonMessages :many
-- The direct messages of all identities of one person. A manual topic wins over
-- the rule for the network.
SELECT m.id, c.network, m.sender_identity_id, coalesce(i.display_name, '')::text AS sender_name,
       m.body, m.notice, m.topic_is_manual, m.sent_at, m.edited_at, m.deleted_at, m.scheduled_at, m.automated,
       coalesce(CASE WHEN m.topic_is_manual THEN m.topic_id ELSE r.topic_id END, '')::text AS topic_id
FROM message m
JOIN conversation c ON c.id = m.conversation_id
JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN identity i ON i.id = m.sender_identity_id
LEFT JOIN topic_rule r ON r.person_id = peer.person_id AND r.network = c.network
WHERE m.owner_id = @owner_id AND peer.person_id = @person_id AND m.team_id IS NULL
  AND (m.scheduled_at IS NOT NULL) = @scheduled::boolean
  AND (cardinality(@networks::text[]) = 0 OR c.network = ANY (@networks::text[]))
  AND (@topic_id::text = ''
       OR CASE WHEN m.topic_is_manual THEN m.topic_id ELSE r.topic_id END = @topic_id::text)
ORDER BY m.sent_at DESC, m.id DESC
LIMIT @max_rows;

-- name: ListTeamMessages :many
SELECT m.id, m.team_id, coalesce(c.network, '')::text AS network, m.sender_identity_id,
       coalesce(i.display_name, '')::text AS sender_name,
       m.body, m.notice, m.sent_at, m.edited_at, m.deleted_at, m.scheduled_at, m.automated
FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = m.sender_identity_id
WHERE m.owner_id = @owner_id AND m.team_id = ANY (@team_ids::text[])
  AND (m.scheduled_at IS NOT NULL) = @scheduled::boolean
ORDER BY m.sent_at DESC, m.id DESC
LIMIT @max_rows;

-- name: ListPersonChats :many
SELECT p.id, p.name, coalesce(m.body, '')::text AS body, coalesce(m.network, '')::text AS network,
       coalesce(m.sent_at, p.created_at)::timestamptz AS last_at,
       (m.sent_at IS NOT NULL)::boolean AS has_messages
FROM person p
LEFT JOIN LATERAL (
    SELECT msg.body, c.network, msg.sent_at
    FROM identity i
    JOIN conversation c ON c.identity_id = i.id
    JOIN message msg ON msg.conversation_id = c.id AND msg.team_id IS NULL AND msg.scheduled_at IS NULL
    WHERE i.person_id = p.id
    ORDER BY msg.sent_at DESC, msg.id DESC LIMIT 1
) m ON true
WHERE p.owner_id = $1 AND p.merged_into IS NULL;

-- name: ListTeamChats :many
SELECT t.id, t.name, coalesce(m.body, '')::text AS body, coalesce(m.network, '')::text AS network,
       coalesce(m.sent_at, t.created_at)::timestamptz AS last_at
FROM team t
LEFT JOIN LATERAL (
    SELECT msg.body, c.network, msg.sent_at
    FROM message msg LEFT JOIN conversation c ON c.id = msg.conversation_id
    WHERE msg.team_id = t.id AND msg.scheduled_at IS NULL
    ORDER BY msg.sent_at DESC, msg.id DESC LIMIT 1
) m ON true
WHERE t.owner_id = $1;

-- name: LastPersonNetwork :one
-- The network of the last message received, inside the current filter.
SELECT c.network
FROM message m
JOIN conversation c ON c.id = m.conversation_id
JOIN identity peer ON peer.id = c.identity_id
WHERE m.owner_id = @owner_id AND peer.person_id = @person_id AND m.team_id IS NULL
  AND m.sender_identity_id IS NOT NULL
  AND c.network = ANY (@networks::text[])
ORDER BY m.sent_at DESC, m.id DESC
LIMIT 1;

-- name: CreateDelivery :exec
INSERT INTO delivery (id, owner_id, message_id, conversation_id, body)
VALUES ($1, $2, $3, $4, $5);

-- name: ListDeliveries :many
SELECT d.id, d.message_id, d.status, d.error, c.network,
       coalesce(i.display_name, '')::text AS recipient
FROM delivery d
JOIN conversation c ON c.id = d.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE d.owner_id = $1 AND d.message_id = ANY (@message_ids::text[])
ORDER BY d.id;

-- name: GetDelivery :one
SELECT d.*, c.network, c.external_id AS conversation_external_id, m.team_id,
       coalesce(i.person_id, '')::text AS person_id
FROM delivery d
JOIN conversation c ON c.id = d.conversation_id
JOIN message m ON m.id = d.message_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE d.id = $1;

-- name: ClaimDelivery :execrows
UPDATE delivery SET status = 'sending' WHERE id = $1 AND status = 'queued';

-- name: FinishDelivery :exec
UPDATE delivery SET status = $2, external_id = $3, error = $4 WHERE id = $1;

-- name: RequeueDelivery :one
UPDATE delivery d SET status = 'queued', error = ''
FROM conversation c
WHERE d.conversation_id = c.id AND d.owner_id = $1 AND d.id = $2 AND d.status = 'failed'
RETURNING c.network, d.message_id;

-- name: IsOwnDelivery :one
-- True for the echo of a message that Tutti sent. A relay must never forward it.
SELECT EXISTS (
    SELECT 1 FROM delivery
    WHERE owner_id = @owner_id
      AND (id = @ref::text OR (conversation_id = @conversation_id AND external_id = @external_id::text))
);

-- name: HasSendingDelivery :one
SELECT EXISTS (
    SELECT 1 FROM delivery WHERE owner_id = $1 AND conversation_id = $2 AND status = 'sending'
);

-- name: FailInterruptedDeliveries :exec
-- The hub calls this at startup. It is unknown if these messages left.
UPDATE delivery SET status = 'failed', error = $2 WHERE owner_id = $1 AND status = 'sending';

-- name: GetMessageTarget :one
SELECT m.team_id, coalesce(i.person_id, '')::text AS person_id
FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE m.owner_id = $1 AND m.id = $2;

-- name: LockScheduled :one
SELECT * FROM message WHERE id = $1 AND scheduled_at IS NOT NULL FOR UPDATE;

-- name: UpdateScheduled :exec
UPDATE message SET body = $2, scheduled_at = @send_at::timestamptz, sent_at = @send_at::timestamptz
WHERE id = $1;

-- name: ReleaseScheduled :exec
UPDATE message SET scheduled_at = NULL, sent_at = $2 WHERE id = $1;

-- name: SetDeliveryBody :exec
UPDATE delivery SET body = $2 WHERE id = $1;

-- name: FailMessageDeliveries :exec
UPDATE delivery SET status = 'failed', error = $2 WHERE message_id = $1 AND status = 'queued';

-- name: ListQueuedDeliveries :many
SELECT d.id, d.conversation_id, c.network, (c.identity_id IS NULL)::boolean AS is_group
FROM delivery d JOIN conversation c ON c.id = d.conversation_id
WHERE d.message_id = $1 AND d.status = 'queued' ORDER BY d.id;

-- name: DropDeliveries :exec
DELETE FROM delivery WHERE message_id = $1;

-- name: DropMessage :exec
DELETE FROM message WHERE id = $1;
