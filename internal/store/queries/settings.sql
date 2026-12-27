-- name: CreateSettings :exec
INSERT INTO settings (owner_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: GetSettings :one
SELECT * FROM settings WHERE owner_id = $1;

-- name: UpdateSettings :exec
UPDATE settings SET theme = $2, text_size = $3, enter_is_send = $4, auto_lock_minutes = $5
WHERE owner_id = $1;

-- name: SetPassphrase :exec
UPDATE settings SET passphrase_salt = $2, passphrase_hash = $3 WHERE owner_id = $1;

-- name: ListChatFlags :many
SELECT * FROM chat_flags WHERE owner_id = $1;

-- name: SetChatFlags :exec
INSERT INTO chat_flags (owner_id, chat_id, pinned, archived, hidden) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (owner_id, chat_id) DO UPDATE
SET pinned = excluded.pinned, archived = excluded.archived, hidden = excluded.hidden;
