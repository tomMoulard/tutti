-- The messages that the user or their author deletes.

-- name: StartDeletion :exec
-- The content stays until the end of the wait, for an undo. deliveries are the
-- ones that a network can delete now.
WITH asked AS (UPDATE delivery d SET delete_asked = d.id = ANY (@deliveries::text[]) WHERE d.owner_id = @owner_id AND d.message_id = @id)
UPDATE message m SET deleted_at = @at::timestamptz, removed = @only_here, delete_due = @due::timestamptz, unread = false
WHERE m.owner_id = @owner_id AND m.id = @id;

-- name: UndoDeletion :execrows
UPDATE message SET deleted_at = NULL, removed = false, delete_due = NULL
WHERE owner_id = @owner_id AND id = @id AND delete_due > @now::timestamptz;

-- name: ListDueDeletions :many
SELECT id, removed AS only_here, deleted_at::timestamptz AS deleted_at FROM message
WHERE owner_id = @owner_id AND delete_due <= @now::timestamptz ORDER BY delete_due LIMIT 100;

-- name: NextDeletion :one
SELECT delete_due::timestamptz AS due FROM message
WHERE owner_id = @owner_id AND delete_due IS NOT NULL ORDER BY delete_due LIMIT 1;

-- name: SetDeliveryDeletion :exec
-- An empty error means that the network deleted the message.
UPDATE delivery SET delete_error = @error, deleted_at = CASE WHEN @error = '' THEN @at::timestamptz END
WHERE owner_id = @owner_id AND id = @id;

-- name: RefuseDeletion :exec
-- The message stays, because a network still has it. error is the one of a
-- message without deliveries. The network can delete it during the wait too.
UPDATE message SET deleted_at = NULL, delete_due = NULL, delete_error = @error
WHERE owner_id = @owner_id AND id = @id AND delete_due IS NOT NULL;

-- name: FindDeletion :one
-- The message that a network deleted, and what decides if Tutti keeps its copy.
-- A message that Tutti sent has its network ID in the delivery, and a message of
-- a relay is also elsewhere, until each network deleted it.
SELECT m.id, m.team_id, x.delivery_id, coalesce(m.team_id, i.person_id, '')::text AS chat_id,
       (m.sender_identity_id IS NULL)::boolean AS from_me,
       ((m.deleted_at IS NOT NULL AND m.delete_due IS NULL) OR m.author_deleted_at IS NOT NULL)::boolean AS is_gone,
       (m.timer_seconds > 0)::boolean AS is_timed, (m.kept OR coalesce(m.expires_at <= now(), false))::boolean AS is_over,
       (EXISTS (SELECT 1 FROM attachment a WHERE a.message_id = m.id AND a.once)
        OR EXISTS (SELECT 1 FROM live_location l WHERE l.message_id = m.id))::boolean AS is_short,
       (m.body <> '' OR m.place IS NOT NULL OR m.card IS NOT NULL OR EXISTS (SELECT 1 FROM attachment a WHERE a.message_id = m.id AND a.blob_id IS NOT NULL))::boolean AS has_copy,
       EXISTS (SELECT 1 FROM delivery o WHERE o.message_id = m.id AND o.id <> x.delivery_id AND x.delivery_id <> '' AND o.deleted_at IS NULL) AS is_elsewhere
FROM (
    SELECT n.id, ''::text AS delivery_id FROM message n
    WHERE n.owner_id = @owner_id AND n.conversation_id = @conversation_id::text AND n.external_id = @external_id::text
    UNION ALL
    SELECT n.id, d.id FROM delivery d JOIN message n ON n.id = d.message_id
    WHERE d.owner_id = @owner_id AND d.conversation_id = @conversation_id::text AND d.external_id = @external_id::text
      AND n.sender_identity_id IS NULL
    LIMIT 1
) x
JOIN message m ON m.id = x.id
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id;

-- name: DeletionWaits :one
SELECT (delete_due IS NOT NULL)::boolean FROM message WHERE owner_id = @owner_id AND id = @id;

-- name: KeepDeletedMessage :exec
-- The network cannot give the files again, so Tutti keeps the ones that it has.
WITH missing AS (DELETE FROM attachment f WHERE f.message_id = @id::text AND f.blob_id IS NULL),
     own AS (UPDATE attachment f SET remote = '' WHERE f.message_id = @id::text AND f.blob_id IS NOT NULL)
UPDATE message m SET author_deleted_at = @at::timestamptz WHERE m.owner_id = @owner_id AND m.id = @id::text;

-- name: DropQuotes :exec
-- An answer has the question in its own text on a network without quotes.
UPDATE delivery d SET body = replace(d.body, @quote, '') FROM message a
WHERE a.owner_id = @owner_id AND a.reply_to_id = @message_id::text AND d.message_id = a.id;

-- name: ListTeamNames :many
-- The people of each network of these teams.
SELECT tm.team_id, i.network, array_agg(i.display_name ORDER BY i.display_name)::text[] AS names
FROM team_member tm JOIN identity i ON i.id = tm.identity_id
WHERE tm.owner_id = @owner_id AND tm.team_id = ANY (@team_ids::text[])
GROUP BY tm.team_id, i.network;
