-- name: SetConversationTimer :execrows
-- A change that is older than the one that Tutti knows has no effect.
UPDATE conversation SET timer_seconds = @seconds, timer_at = @at::timestamptz
WHERE owner_id = @owner_id AND id = @id AND (timer_at IS NULL OR timer_at <= @at::timestamptz)
  AND (timer_at IS NULL OR timer_seconds <> @seconds);

-- name: ListPersonConversations :many
SELECT c.* FROM conversation c JOIN identity i ON i.id = c.identity_id
WHERE c.owner_id = @owner_id AND i.person_id = @person_id ORDER BY c.id;

-- name: StartOwnTimer :one
-- The network told the time of a message that Tutti sent. A message that left in
-- many conversations has no single time, so it stays.
UPDATE message m SET timer_seconds = @seconds, expires_at = @expires_at::timestamptz
FROM delivery d
WHERE d.owner_id = @owner_id AND (d.id = @ref::text OR (d.conversation_id = @conversation_id AND d.external_id = @external_id::text))
  AND m.id = d.message_id AND m.sender_identity_id IS NULL AND m.timer_seconds = 0
  AND NOT EXISTS (SELECT 1 FROM delivery o WHERE o.message_id = m.id AND o.id <> d.id)
RETURNING m.id;

-- name: NextExpiry :one
SELECT expires_at FROM message
WHERE owner_id = @owner_id AND expires_at > @now::timestamptz AND NOT kept ORDER BY expires_at LIMIT 1;

-- name: ListExpired :many
-- The messages whose time is over, with their chat. One that leaves now waits.
SELECT m.id, coalesce(c.network, '')::text AS network, coalesce(m.team_id, '')::text AS team_id,
       CASE WHEN m.team_id IS NULL THEN coalesce(i.person_id, '') ELSE '' END::text AS person_id
FROM message m
LEFT JOIN conversation c ON c.id = coalesce(m.conversation_id, (SELECT d.conversation_id FROM delivery d WHERE d.message_id = m.id LIMIT 1))
LEFT JOIN identity i ON i.id = c.identity_id
WHERE m.owner_id = @owner_id AND m.expires_at <= @now::timestamptz AND NOT m.kept
  AND NOT EXISTS (SELECT 1 FROM delivery d WHERE d.message_id = m.id AND d.status IN ('queued', 'sending'))
ORDER BY m.expires_at LIMIT 1000;

-- name: MarkKept :exec
UPDATE message SET kept = true WHERE owner_id = @owner_id AND id = ANY (@ids::text[]);

-- name: SetBlocked :exec
UPDATE identity SET blocked = @blocked WHERE owner_id = @owner_id AND network = @network AND address = @address;

-- name: SyncBlocked :execrows
-- The list of the network replaces what Tutti knows.
UPDATE identity SET blocked = (address = ANY (@addresses::text[]))
WHERE owner_id = @owner_id AND network = @network AND blocked <> (address = ANY (@addresses::text[]));

-- name: ListBlockedIdentities :many
SELECT * FROM identity WHERE owner_id = @owner_id AND blocked ORDER BY display_name, id;

-- name: ListIdentitiesAt :many
-- The persons that have these addresses on a network.
SELECT i.*, p.name AS person_name FROM identity i JOIN person p ON p.id = i.person_id
WHERE i.owner_id = @owner_id AND i.network = @network AND i.address = ANY (@addresses::text[]);

-- name: GetIdentity :one
SELECT * FROM identity WHERE owner_id = $1 AND id = $2;
