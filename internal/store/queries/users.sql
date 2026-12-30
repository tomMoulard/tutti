-- The users and their devices. Only server.go and users.go use these queries.

-- name: CreateFirstOwner :exec
INSERT INTO owner (id, name) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING;

-- name: GetOwner :one
SELECT * FROM owner WHERE id = $1;

-- name: ListOwners :many
SELECT * FROM owner ORDER BY lower(name);

-- name: FindOwnerByName :one
SELECT * FROM owner WHERE lower(name) = lower(@name::text) AND password_hash IS NOT NULL;

-- name: FindOwnerByGoogle :one
SELECT * FROM owner WHERE google_sub = @google_sub::text;

-- name: CreateOwner :exec
INSERT INTO owner (id, name, password_salt, password_hash, password_at, google_sub, google_address) VALUES ($1, $2, $3, $4, now(), $5, $6);

-- name: ClaimOwner :execrows
-- Only the first request gets the account.
UPDATE owner SET name = $2, password_salt = $3, password_hash = $4, password_at = now(), google_sub = $5, google_address = $6
WHERE id = $1 AND password_hash IS NULL AND google_sub IS NULL;

-- name: SetPassword :execrows
UPDATE owner SET password_salt = $2, password_hash = $3, password_at = now(),
  google_sub = CASE WHEN @without_google::boolean THEN NULL ELSE google_sub END,
  google_address = CASE WHEN @without_google::boolean THEN '' ELSE google_address END
WHERE id = $1;

-- name: ConnectGoogle :execrows
UPDATE owner SET google_sub = @google_sub::text, google_address = $2 WHERE id = $1 AND google_sub IS NULL;

-- name: DisconnectGoogle :exec
UPDATE owner SET google_sub = NULL, google_address = '' WHERE id = $1;

-- name: ForgetOwnerLogins :execrows
-- After this, nobody can log in as this user.
UPDATE owner SET password_salt = NULL, password_hash = NULL, google_sub = NULL, google_address = '' WHERE id = $1;

-- name: NameOwner :exec
UPDATE owner SET name = $2 WHERE id = $1;

-- name: CreateSession :exec
WITH seen AS (UPDATE owner SET seen_at = now() WHERE owner.id = $2)
INSERT INTO session (token_hash, owner_id, device) VALUES ($1, $2, $3);

-- name: FindSession :one
SELECT o.id, o.name, s.seen_at FROM session s JOIN owner o ON o.id = s.owner_id
WHERE s.token_hash = $1 AND s.created_at > @after::timestamptz;

-- name: SeeSession :exec
-- A session of an old version gets its name here.
WITH seen AS (UPDATE session SET seen_at = now(), device = $2 WHERE token_hash = $1 RETURNING owner_id)
UPDATE owner SET seen_at = now() FROM seen WHERE owner.id = seen.owner_id;

-- name: SeeSessions :exec
-- The sessions with an open page wait for messages, without a new request.
WITH seen AS (UPDATE session SET seen_at = now() WHERE token_hash = ANY (@open::bytea[]) AND seen_at < @before::timestamptz RETURNING owner_id)
UPDATE owner SET seen_at = now() WHERE id IN (SELECT owner_id FROM seen);

-- name: ListSessions :many
SELECT * FROM session WHERE owner_id = $1 AND created_at > @after::timestamptz ORDER BY seen_at DESC, id;

-- name: DeleteSessionByID :one
DELETE FROM session WHERE owner_id = $1 AND id = $2 RETURNING token_hash;

-- name: CloseSignUp :exec
UPDATE owner SET sign_up_closed = $2 WHERE id = $1;

-- name: DeleteOwner :exec
DELETE FROM owner WHERE id = $1;

-- name: DeleteSession :exec
DELETE FROM session WHERE token_hash = $1;

-- name: DeleteOtherSessions :many
DELETE FROM session WHERE owner_id = $1 AND token_hash IS DISTINCT FROM sqlc.narg('keep')::bytea RETURNING token_hash;

-- name: DeleteOldSessions :exec
DELETE FROM session WHERE created_at <= @before::timestamptz;

-- name: OrderPinned :exec
UPDATE owner SET pinned_position = $2 WHERE id = $1;
