-- The space of the messages and of the files, and what the user deletes.

-- name: CountMessages :one
SELECT count(*) FROM message WHERE owner_id = $1;

-- name: GetFileSpace :one
-- A blob is free when a connected account can send each of its files again.
SELECT count(*) AS files, coalesce(sum(x.size), 0)::bigint AS bytes, coalesce(sum(x.size) FILTER (WHERE x.free), 0)::bigint AS free
FROM (
    SELECT octet_length(b.data)::bigint AS size, bool_and(a.remote <> '' AND coalesce(c.account_id, '') = ANY (@accounts::text[])) AS free
    FROM attachment a
    JOIN blob b ON b.id = a.blob_id
    LEFT JOIN message m ON m.id = a.message_id
    LEFT JOIN conversation c ON c.id = m.conversation_id
    WHERE a.owner_id = @owner_id
    GROUP BY b.id
) x;

-- name: ListFreeBlobs :many
SELECT a.blob_id::text AS id
FROM attachment a
LEFT JOIN message m ON m.id = a.message_id
LEFT JOIN conversation c ON c.id = m.conversation_id
WHERE a.owner_id = @owner_id AND a.blob_id IS NOT NULL
GROUP BY a.blob_id
HAVING bool_and(a.remote <> '' AND coalesce(c.account_id, '') = ANY (@accounts::text[]));

-- name: ForgetBlobs :exec
UPDATE attachment SET blob_id = NULL WHERE owner_id = @owner_id AND blob_id = ANY (@blobs::text[]);

-- name: DeleteBlobs :exec
-- Another file can have the same content, for example after a forward.
DELETE FROM blob b WHERE b.id = ANY (@blobs::text[]) AND NOT EXISTS (SELECT 1 FROM attachment a WHERE a.blob_id = b.id)
  AND NOT EXISTS (SELECT 1 FROM photo p WHERE p.blob_id = b.id);

-- name: ListOldMessages :many
-- The time of a chat wins over the time of a network, and this one wins over
-- the time of all the messages. A message that the user wrote to a team has the
-- networks of its deliveries, and the longest time wins. No message is older
-- than latest. A message with a pin or a star stays, and so does the first
-- message of an active thread.
WITH net AS (SELECT unnest(@networks::text[]) AS id, unnest(@network_times::timestamptz[]) AS keep_from)
SELECT x.id FROM (
    SELECT m.id, m.sent_at, coalesce(chat.keep_from, net.keep_from, (
        SELECT min(coalesce(n.keep_from, @before::timestamptz))
        FROM delivery d
        JOIN conversation dc ON dc.id = d.conversation_id
        LEFT JOIN net n ON n.id = dc.network
        WHERE d.message_id = m.id AND m.conversation_id IS NULL
    ), @before::timestamptz)::timestamptz AS keep_from
    FROM message m
    LEFT JOIN conversation c ON c.id = m.conversation_id
    LEFT JOIN identity peer ON peer.id = c.identity_id
    LEFT JOIN identity one ON one.id = m.only_identity_id
    LEFT JOIN (SELECT unnest(@chats::text[]) AS id, unnest(@chat_times::timestamptz[]) AS keep_from) AS chat
        ON chat.id = coalesce(one.person_id, m.team_id, peer.person_id)
    LEFT JOIN net ON net.id = c.network
    WHERE m.owner_id = @owner_id AND m.sent_at < @latest::timestamptz
      AND m.scheduled_at IS NULL AND m.pinned_at IS NULL AND m.starred_at IS NULL
      AND NOT EXISTS (SELECT 1 FROM delivery d WHERE d.message_id = m.id AND d.status IN ('queued', 'sending'))
) x
WHERE x.sent_at < x.keep_from
  AND NOT EXISTS (SELECT 1 FROM message r WHERE r.thread_id = x.id AND r.sent_at >= x.keep_from)
LIMIT sqlc.narg(most)::integer;

-- name: GetSpaceOfMessages :one
-- A file that another message also has stays.
SELECT coalesce(sum(octet_length(b.data)), 0)::bigint AS bytes FROM blob b
WHERE EXISTS (SELECT 1 FROM attachment a WHERE a.owner_id = @owner_id AND a.blob_id = b.id AND a.message_id = ANY (@messages::text[]))
  AND NOT EXISTS (SELECT 1 FROM attachment a WHERE a.blob_id = b.id AND (a.message_id IS NULL OR a.message_id <> ALL (@messages::text[])));

-- name: ListBlobsOfMessages :many
SELECT DISTINCT blob_id::text AS id FROM attachment
WHERE owner_id = @owner_id AND message_id = ANY (@messages::text[]) AND blob_id IS NOT NULL;

-- name: DeleteDeliveriesOfMessages :exec
DELETE FROM delivery WHERE owner_id = @owner_id AND message_id = ANY (@messages::text[]);

-- name: DeleteMessages :exec
DELETE FROM message WHERE owner_id = @owner_id AND id = ANY (@messages::text[]);
