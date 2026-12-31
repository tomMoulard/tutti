-- name: CreateSettings :exec
INSERT INTO settings (owner_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: GetSettings :one
SELECT * FROM settings WHERE owner_id = $1;

-- name: UpdateSettings :exec
UPDATE settings SET options = $2 WHERE owner_id = $1;

-- name: SetTimeZone :exec
-- A device can have old options, so it does not know that the user selected a zone.
UPDATE settings SET options = options || jsonb_build_object('timeZone', @time_zone::text)
WHERE owner_id = $1 AND NOT coalesce((options ->> 'ownTimeZone')::boolean, false);

-- name: SetPassphrase :exec
UPDATE settings SET passphrase_salt = $2, passphrase_hash = $3, passphrase_set_at = now() WHERE owner_id = $1;

-- name: ListChatFlags :many
SELECT * FROM chat_flags WHERE owner_id = $1;

-- name: SetChatFlags :exec
INSERT INTO chat_flags (owner_id, chat_id, archived, hidden, muted) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (owner_id, chat_id) DO UPDATE
SET archived = excluded.archived, hidden = excluded.hidden, muted = excluded.muted;

-- name: PinChat :exec
INSERT INTO chat_flags (owner_id, chat_id, pinned) VALUES ($1, $2, $3)
ON CONFLICT (owner_id, chat_id) DO UPDATE SET pinned = excluded.pinned;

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
SELECT * FROM section WHERE owner_id = $1 AND space_id IS NOT DISTINCT FROM sqlc.narg('space_id')::text ORDER BY position, id;

-- name: SaveSection :one
INSERT INTO section (id, owner_id, name, emoji, networks, quiet, space_id, position)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.narg('space_id')::text, 1 + greatest(
    (SELECT coalesce(x.pinned_position, o.pinned_position) FROM owner o LEFT JOIN space x ON x.id = sqlc.narg('space_id')::text WHERE o.id = $2),
    (SELECT max(s.position) FROM section s WHERE s.owner_id = $2)
))
ON CONFLICT (id) DO UPDATE
SET name = excluded.name, emoji = excluded.emoji, networks = excluded.networks, quiet = excluded.quiet
WHERE section.owner_id = excluded.owner_id
RETURNING *;

-- name: ReleaseSection :exec
-- The chats of a deleted section go where the networks of the sections say.
WITH in_spaces AS (
    UPDATE space_chat c SET section_by_hand = false, section_id = NULL WHERE c.owner_id = $1 AND c.section_id = $2
)
UPDATE chat_flags f SET section_by_hand = false, section_id = NULL WHERE f.owner_id = $1 AND f.section_id = $2;

-- name: DeleteSection :execrows
DELETE FROM section WHERE owner_id = $1 AND id = $2;

-- name: ForgetSectionOptions :exec
UPDATE settings SET options = jsonb_set(options #- ARRAY['sectionOrders', @section_id::text],
    '{emptySections}', coalesce(options->'emptySections', '[]') - @section_id::text)
WHERE owner_id = @owner_id;

-- name: OrderSection :exec
UPDATE section SET position = $3 WHERE owner_id = $1 AND id = $2;

-- name: CountSectionsBeforePinned :one
SELECT count(*)::integer FROM section s JOIN owner o ON o.id = s.owner_id LEFT JOIN space x ON x.id = s.space_id
WHERE s.owner_id = $1 AND s.space_id IS NOT DISTINCT FROM sqlc.narg('space_id')::text
  AND s.position < coalesce(x.pinned_position, o.pinned_position);

-- name: ListPasskeys :many
SELECT * FROM passkey WHERE owner_id = $1 ORDER BY id;

-- name: CreatePasskey :exec
INSERT INTO passkey (id, owner_id, name, credential) VALUES ($1, $2, $3, $4);

-- name: UpdatePasskey :exec
UPDATE passkey SET credential = $3, used_at = now() WHERE owner_id = $1 AND id = $2;

-- name: DeletePasskey :execrows
DELETE FROM passkey WHERE owner_id = $1 AND id = $2;
