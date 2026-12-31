-- name: CreateSettings :exec
INSERT INTO settings (owner_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: GetSettings :one
SELECT * FROM settings WHERE owner_id = $1;

-- name: UpdateSettings :exec
UPDATE settings SET options = $2 WHERE owner_id = $1;

-- name: SetTimeZone :exec
UPDATE settings SET options = options || jsonb_build_object('timeZone', @time_zone::text) WHERE owner_id = $1;

-- name: SetPassphrase :exec
UPDATE settings SET passphrase_salt = $2, passphrase_hash = $3, passphrase_set_at = now() WHERE owner_id = $1;

-- name: ListChatFlags :many
SELECT * FROM chat_flags WHERE owner_id = $1;

-- name: SetChatFlags :exec
INSERT INTO chat_flags (owner_id, chat_id, pinned, archived, hidden, muted) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (owner_id, chat_id) DO UPDATE
SET pinned = excluded.pinned, archived = excluded.archived, hidden = excluded.hidden, muted = excluded.muted;

-- name: HideChat :exec
INSERT INTO chat_flags (owner_id, chat_id, hidden) VALUES ($1, $2, true)
ON CONFLICT (owner_id, chat_id) DO UPDATE SET hidden = true;

-- name: SetChatOptions :exec
INSERT INTO chat_flags (owner_id, chat_id, options) VALUES ($1, $2, $3)
ON CONFLICT (owner_id, chat_id) DO UPDATE SET options = excluded.options;

-- name: SetChatSection :exec
INSERT INTO chat_flags (owner_id, chat_id, section_by_hand, section_id) VALUES ($1, $2, $3, $4)
ON CONFLICT (owner_id, chat_id) DO UPDATE
SET section_by_hand = excluded.section_by_hand, section_id = excluded.section_id;

-- name: ListSections :many
SELECT * FROM section WHERE owner_id = $1 ORDER BY position, id;

-- name: SaveSection :one
INSERT INTO section (id, owner_id, name, emoji, networks, quiet, position)
VALUES ($1, $2, $3, $4, $5, $6, (
    SELECT greatest(o.pinned_position, (SELECT coalesce(max(s.position), 0) FROM section s WHERE s.owner_id = $2)) + 1
    FROM owner o WHERE o.id = $2
))
ON CONFLICT (id) DO UPDATE
SET name = excluded.name, emoji = excluded.emoji, networks = excluded.networks, quiet = excluded.quiet
WHERE section.owner_id = excluded.owner_id
RETURNING *;

-- name: ReleaseSection :exec
-- The chats of a deleted section go where the networks of the sections say.
UPDATE chat_flags SET section_by_hand = false, section_id = NULL WHERE owner_id = $1 AND section_id = $2;

-- name: DeleteSection :execrows
DELETE FROM section WHERE owner_id = $1 AND id = $2;

-- name: ForgetSectionOrder :exec
UPDATE settings SET options = options #- ARRAY['sectionOrders', @section_id::text] WHERE owner_id = @owner_id;

-- name: OrderSection :exec
UPDATE section SET position = $3 WHERE owner_id = $1 AND id = $2;

-- name: CountSectionsBeforePinned :one
SELECT count(*)::integer FROM section s JOIN owner o ON o.id = s.owner_id
WHERE s.owner_id = $1 AND s.position < o.pinned_position;

-- name: ListPasskeys :many
SELECT * FROM passkey WHERE owner_id = $1 ORDER BY id;

-- name: CreatePasskey :exec
INSERT INTO passkey (id, owner_id, name, credential) VALUES ($1, $2, $3, $4);

-- name: UpdatePasskey :exec
UPDATE passkey SET credential = $3, used_at = now() WHERE owner_id = $1 AND id = $2;

-- name: DeletePasskey :execrows
DELETE FROM passkey WHERE owner_id = $1 AND id = $2;
