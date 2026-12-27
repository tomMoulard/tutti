-- name: GetLlmSettings :one
SELECT * FROM llm_settings WHERE owner_id = $1;

-- name: SetLlmSettings :exec
INSERT INTO llm_settings (owner_id, base_url, model, sealed_key) VALUES ($1, $2, $3, $4)
ON CONFLICT (owner_id) DO UPDATE
SET base_url = excluded.base_url, model = excluded.model, sealed_key = excluded.sealed_key;

-- name: ListWorkflows :many
SELECT * FROM workflow WHERE owner_id = $1 ORDER BY id;

-- name: GetWorkflow :one
SELECT * FROM workflow WHERE owner_id = $1 AND id = $2;

-- name: SaveWorkflow :execrows
INSERT INTO workflow (id, owner_id, name, person_id, team_id, network, instructions,
                      min_interval_sec, max_interval_sec, window_start_minute, window_end_minute,
                      time_zone, auto_send, enabled, next_run_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (id) DO UPDATE
SET name = excluded.name, person_id = excluded.person_id, team_id = excluded.team_id,
    network = excluded.network, instructions = excluded.instructions,
    min_interval_sec = excluded.min_interval_sec, max_interval_sec = excluded.max_interval_sec,
    window_start_minute = excluded.window_start_minute, window_end_minute = excluded.window_end_minute,
    time_zone = excluded.time_zone, auto_send = excluded.auto_send, enabled = excluded.enabled,
    next_run_at = excluded.next_run_at
WHERE workflow.owner_id = excluded.owner_id;

-- name: DeleteWorkflow :execrows
DELETE FROM workflow WHERE owner_id = $1 AND id = $2;

-- name: LockDueWorkflow :one
SELECT * FROM workflow WHERE id = $1 AND enabled AND next_run_at IS NOT NULL FOR UPDATE;

-- name: SetNextRun :exec
UPDATE workflow SET next_run_at = $2 WHERE id = $1;

-- name: CreateRun :one
INSERT INTO workflow_run (id, owner_id, workflow_id, status, body, error)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: ListRecentRuns :many
SELECT r.* FROM workflow w
CROSS JOIN LATERAL (
    SELECT * FROM workflow_run x WHERE x.workflow_id = w.id ORDER BY x.id DESC LIMIT 5
) r
WHERE w.owner_id = $1
ORDER BY r.id DESC;

-- name: DecideRun :one
-- Changes a waiting run one time only, so two approvals send one message.
UPDATE workflow_run SET status = $3, body = CASE WHEN @body::text = '' THEN body ELSE @body::text END
WHERE owner_id = $1 AND id = $2 AND status = 'waiting'
RETURNING *;
