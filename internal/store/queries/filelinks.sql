-- name: CreateFileLink :exec
INSERT INTO file_link (attachment_id, owner_id, secret) VALUES ($1, $2, $3);

-- name: OpenFileLinks :exec
-- The links of a message start to work when they leave.
UPDATE file_link l SET ends_at = @ends_at::timestamptz FROM attachment a
WHERE a.id = l.attachment_id AND l.owner_id = @owner_id AND a.message_id = @message_id::text;

-- name: FindFileBySecret :one
-- The public link. It knows the secret, and learns only this file. It does not
-- work before the message leaves, and after a send that failed.
SELECT a.name, a.media_type, b.data
FROM file_link l
JOIN attachment a ON a.id = l.attachment_id
JOIN message m ON m.id = a.message_id
JOIN blob b ON b.id = a.blob_id
WHERE l.secret = $1 AND l.ends_at > now() AND m.deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM delivery d WHERE d.message_id = m.id AND (d.status <> 'failed' OR d.unsure));
