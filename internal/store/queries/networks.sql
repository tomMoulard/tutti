-- name: RenameAccount :exec
UPDATE account SET name = @name WHERE owner_id = @owner_id AND id = @id;

-- name: SetNewChats :exec
-- The index permits one account, so ClearNewChats comes first.
UPDATE account SET new_chats = true WHERE owner_id = @owner_id AND id = @id;

-- name: ClearNewChats :exec
UPDATE account SET new_chats = false WHERE owner_id = @owner_id AND network = @network AND new_chats;

-- name: SetLastSync :exec
UPDATE account SET last_sync = @at WHERE owner_id = @owner_id AND id = @id;

-- name: SetImportedDays :exec
UPDATE account SET imported_days = @days WHERE owner_id = @owner_id AND id = @id;

-- name: ListOlderPlaces :many
-- The conversations that can have older messages on their network, and the
-- place where these start. The last active conversation comes first. A group
-- that the user left has messages of a team, but no team now.
SELECT c.id, c.account_id, c.external_id, coalesce(c.older_id, first.external_id, '')::text AS older_id,
       coalesce(c.older_at, first.sent_at, now())::timestamptz AS older_at, c.network,
       (CASE WHEN c.identity_id IS NOT NULL THEN ARRAY[peer.person_id]
             ELSE ARRAY(SELECT l.team_id FROM team_leg l WHERE l.conversation_id = c.id ORDER BY l.team_id) END)::text[] AS chats
FROM conversation c
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN LATERAL (
    SELECT x.external_id, x.sent_at FROM (
        SELECT m.external_id, m.sent_at FROM message m
        WHERE m.conversation_id = c.id AND m.external_id IS NOT NULL
        UNION ALL
        SELECT d.external_id, m.sent_at FROM delivery d JOIN message m ON m.id = d.message_id
        WHERE d.conversation_id = c.id AND d.external_id IS NOT NULL
    ) x ORDER BY x.sent_at, x.external_id LIMIT 1
) first ON true
WHERE c.owner_id = @owner_id AND NOT c.older_done AND c.account_id = ANY (@accounts::text[])
  AND (c.identity_id IS NOT NULL OR EXISTS (SELECT 1 FROM team_leg l WHERE l.conversation_id = c.id)
      OR NOT EXISTS (SELECT 1 FROM message m WHERE m.conversation_id = c.id AND m.team_id IS NOT NULL))
  AND (cardinality(@networks::text[]) = 0 OR c.network = ANY (@networks::text[]))
  AND (@person_id::text = '' OR peer.person_id = @person_id::text)
  AND (cardinality(@team_ids::text[]) = 0 OR (c.identity_id IS NULL AND EXISTS (
      SELECT 1 FROM team_leg l WHERE l.conversation_id = c.id AND l.team_id = ANY (@team_ids::text[]))))
ORDER BY 5 DESC, c.id;

-- name: SetOlderPlace :exec
UPDATE conversation SET older_at = @older_at, older_id = @older_id, older_done = @older_done WHERE owner_id = @owner_id AND id = @id;

-- name: CountImported :many
-- What Tutti has of some accounts, without the hidden chats. A chat can have no
-- message yet. The conversations of left_ids miss a part of their period. An
-- import asks for this all the time, so it reads the files one time together,
-- and not for each message.
WITH file AS (
    SELECT a.message_id, sum(octet_length(b.data)) AS bytes
    FROM attachment a JOIN blob b ON b.id = a.blob_id
    WHERE a.owner_id = @owner_id
    GROUP BY a.message_id
), chat AS (
    SELECT c.network, c.id <> ALL (@left_ids::text[]) AS done, count(m.id) AS messages, min(m.sent_at) AS oldest,
           sum(pg_column_size(m.*) + coalesce(file.bytes, 0)) AS bytes
    FROM conversation c
    LEFT JOIN identity peer ON peer.id = c.identity_id
    LEFT JOIN message m ON m.conversation_id = c.id AND m.deleted_at IS NULL AND NOT m.notice
    LEFT JOIN file ON file.message_id = m.id
    WHERE c.owner_id = @owner_id AND c.account_id = ANY (@accounts::text[])
      AND NOT coalesce(m.team_id, peer.person_id, '') = ANY (@hidden::text[])
    GROUP BY c.id
)
SELECT network, count(*)::integer AS chats, sum(messages)::integer AS messages, coalesce(min(oldest), now())::timestamptz AS oldest,
       (count(*) FILTER (WHERE done))::integer AS chats_done,
       coalesce(sum(messages) FILTER (WHERE done), 0)::integer AS messages_done,
       coalesce(sum(bytes), 0)::bigint AS bytes
FROM chat
GROUP BY network;
