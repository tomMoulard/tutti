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

-- name: FindDirectDevice :one
-- The app that opens a connection shows only its address, so this query finds the
-- owner. The endpoint of such an app is the hash of its address.
SELECT d.session_hash, d.owner_id FROM push_device d JOIN session s ON s.token_hash = d.session_hash
WHERE d.service = 'direct' AND d.endpoint = $1 AND s.created_at > @after::timestamptz;

-- name: DeletePushDevice :exec
DELETE FROM push_device WHERE owner_id = $1 AND session_hash = $2;

-- name: DeleteGonePushDevice :exec
DELETE FROM push_device WHERE owner_id = $1 AND endpoint = $2;
