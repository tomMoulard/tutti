-- The browsers that get the notifications while Tutti is closed.

-- name: ForgetPushAddress :exec
-- The last user who logged in with a browser gets its notifications, so the
-- address goes away for each user. Only the browser and the hub know it.
DELETE FROM push_device WHERE endpoint = $1;

-- name: SavePushDevice :exec
INSERT INTO push_device (session_hash, owner_id, endpoint, public_key, auth, phone)
SELECT s.token_hash, s.owner_id, @endpoint, @public_key, @auth, @phone
FROM session s WHERE s.token_hash = @session_hash AND s.owner_id = @owner_id
ON CONFLICT (session_hash) DO UPDATE
SET endpoint = EXCLUDED.endpoint, public_key = EXCLUDED.public_key, auth = EXCLUDED.auth, phone = EXCLUDED.phone;

-- name: ListPushDevices :many
SELECT * FROM push_device WHERE owner_id = $1;

-- name: DeletePushDevice :exec
DELETE FROM push_device WHERE owner_id = $1 AND session_hash = $2;

-- name: DeleteGonePushDevice :exec
DELETE FROM push_device WHERE owner_id = $1 AND endpoint = $2;
