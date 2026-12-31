-- The browsers and the apps of the phones that get the notifications while Tutti is
-- closed.

-- name: ForgetPushAddress :exec
-- The last user who logged in with a browser gets its notifications, so the
-- address goes away for each user. Only the browser and the hub know it.
DELETE FROM push_device WHERE endpoint = $1;

-- name: SavePushDevice :exec
INSERT INTO push_device (session_hash, owner_id, endpoint, public_key, auth, phone, service)
SELECT s.token_hash, s.owner_id, @endpoint, @public_key, @auth, @phone, @service
FROM session s WHERE s.token_hash = @session_hash AND s.owner_id = @owner_id
ON CONFLICT (session_hash) DO UPDATE
SET endpoint = EXCLUDED.endpoint, public_key = EXCLUDED.public_key, auth = EXCLUDED.auth, phone = EXCLUDED.phone,
    service = EXCLUDED.service;

-- name: ListPushDevices :many
-- A session that is too old gets nothing, also while its row is not deleted.
SELECT d.* FROM push_device d JOIN session s ON s.token_hash = d.session_hash
WHERE d.owner_id = $1 AND s.created_at > @after::timestamptz;

-- name: ListPushSessions :many
-- The same devices with their names, for the screen.
SELECT s.id, s.token_hash, s.device, s.seen_at FROM push_device d JOIN session s ON s.token_hash = d.session_hash
WHERE d.owner_id = $1 AND s.created_at > @after::timestamptz
ORDER BY s.token_hash = @current::bytea DESC, s.seen_at DESC, s.id;

-- name: GetPushDevice :one
SELECT d.* FROM push_device d JOIN session s ON s.token_hash = d.session_hash
WHERE d.owner_id = $1 AND s.id = @session_id AND s.created_at > @after::timestamptz;

-- name: AllowPush :execrows
-- It changes no row when the user removed the device, and did not ask for it again.
UPDATE session SET push_removed = false WHERE token_hash = $1 AND owner_id = $2 AND (@asked::boolean OR NOT push_removed);

-- name: RemovePushSession :one
-- An empty session_id removes the present device.
UPDATE session SET push_removed = true
WHERE owner_id = $1 AND (id = @session_id::text OR (@session_id::text = '' AND token_hash = @current::bytea))
RETURNING token_hash;

-- name: FindDirectDevice :one
-- The app that opens a connection shows only its address, so this query finds the
-- owner. The endpoint of such an app is the hash of its address.
SELECT d.session_hash, d.owner_id FROM push_device d JOIN session s ON s.token_hash = d.session_hash
WHERE d.service = 'direct' AND d.endpoint = $1 AND s.created_at > @after::timestamptz;

-- name: DeletePushDevice :exec
DELETE FROM push_device WHERE owner_id = $1 AND session_hash = $2;

-- name: DeleteGonePushDevice :exec
DELETE FROM push_device WHERE owner_id = $1 AND endpoint = $2;
