-- name: KeepSettingsVersion :exec
-- Many changes in one minute are one version, from before the first of them.
INSERT INTO settings_version (id, owner_id, options)
SELECT @id, s.owner_id, s.options FROM settings s
WHERE s.owner_id = @owner_id
  AND NOT EXISTS (SELECT 1 FROM settings_version v WHERE v.owner_id = @owner_id AND v.until > now() - interval '1 minute');

-- name: DropOldSettingsVersions :exec
DELETE FROM settings_version v WHERE v.owner_id = $1 AND v.id NOT IN (
    SELECT x.id FROM settings_version x WHERE x.owner_id = $1 ORDER BY x.id DESC LIMIT $2
);

-- name: ListSettingsVersions :many
SELECT * FROM settings_version WHERE owner_id = $1 ORDER BY id DESC;

-- name: ListProfiles :many
SELECT * FROM profile WHERE owner_id = $1 ORDER BY id;

-- name: GetProfile :one
SELECT * FROM profile WHERE owner_id = $1 AND id = $2;

-- name: CreateProfile :exec
INSERT INTO profile (id, owner_id, name, space_id, options)
SELECT @id, s.owner_id, @name, sqlc.narg('space_id'), s.options FROM settings s WHERE s.owner_id = @owner_id;

-- name: ChangeProfile :execrows
UPDATE profile SET name = $3, space_id = $4 WHERE owner_id = $1 AND id = $2;

-- name: KeepProfileOptions :exec
UPDATE profile SET options = $3 WHERE owner_id = $1 AND id = $2;

-- name: DeleteProfile :execrows
DELETE FROM profile WHERE owner_id = $1 AND id = $2;

-- name: LockSettings :one
SELECT * FROM settings WHERE owner_id = $1 FOR UPDATE;

-- name: SwitchProfile :exec
UPDATE settings SET profile_id = sqlc.narg('profile_id'), options = @options, base_options = @base_options WHERE owner_id = @owner_id;

-- name: ListWebhooks :many
SELECT * FROM webhook WHERE owner_id = $1 ORDER BY id;

-- name: GetWebhook :one
SELECT * FROM webhook WHERE owner_id = $1 AND id = $2;

-- name: CreateWebhook :one
INSERT INTO webhook (id, owner_id, url, sealed_secret, off) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: ChangeWebhook :one
UPDATE webhook SET url = $3, off = $4 WHERE owner_id = $1 AND id = $2 RETURNING *;

-- name: NoteWebhook :exec
UPDATE webhook SET last_at = now(), last_error = $3 WHERE owner_id = $1 AND id = $2;

-- name: DeleteWebhook :execrows
DELETE FROM webhook WHERE owner_id = $1 AND id = $2;

-- name: ListAgents :many
SELECT * FROM agent WHERE owner_id = $1 ORDER BY id;

-- name: AddAgent :one
INSERT INTO agent (id, owner_id, name, token_hash) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: SeeAgent :exec
UPDATE agent SET seen_at = now() WHERE owner_id = $1 AND id = $2;

-- name: RemoveAgent :execrows
DELETE FROM agent WHERE owner_id = $1 AND id = $2;

-- name: CountWaitingOfAgents :one
SELECT count(*) FROM workflow_run WHERE owner_id = $1 AND agent <> '' AND status = 'waiting';
