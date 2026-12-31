-- name: ListFonts :many
SELECT name FROM font WHERE owner_id = $1 ORDER BY added_at, name;

-- name: GetFont :one
SELECT data, added_at FROM font WHERE owner_id = $1 AND name = $2;

-- name: AddFont :execrows
-- A name that the user has already changes nothing.
INSERT INTO font (owner_id, name, data) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: DeleteFont :execrows
DELETE FROM font WHERE owner_id = $1 AND name = $2;
