-- name: ListModels :many
SELECT * FROM llm_model WHERE owner_id = $1 ORDER BY id;

-- name: GetModel :one
-- An empty ID gives the model in use.
SELECT * FROM llm_model WHERE owner_id = $1 AND (id = @id OR (@id = '' AND in_use));

-- name: SaveModel :exec
INSERT INTO llm_model (id, owner_id, name, base_url, model, sealed_key, key_end, in_use)
VALUES ($1, $2, $3, $4, $5, $6, $7, NOT EXISTS (SELECT 1 FROM llm_model m WHERE m.owner_id = $2 AND m.in_use))
ON CONFLICT (id) DO UPDATE
SET name = excluded.name, base_url = excluded.base_url, model = excluded.model,
    sealed_key = excluded.sealed_key, key_end = excluded.key_end;

-- name: DeleteModel :execrows
DELETE FROM llm_model WHERE owner_id = $1 AND id = $2;

-- name: StopModel :exec
UPDATE llm_model SET in_use = false WHERE owner_id = $1 AND in_use;

-- name: UseModel :execrows
UPDATE llm_model SET in_use = true WHERE owner_id = $1 AND id = $2;

-- name: ListCalendars :many
SELECT * FROM calendar WHERE owner_id = $1 ORDER BY id;

-- name: AddCalendar :exec
INSERT INTO calendar (id, owner_id, name, host, sealed_url) VALUES ($1, $2, $3, $4, $5);

-- name: DeleteCalendar :execrows
DELETE FROM calendar WHERE owner_id = $1 AND id = $2;

-- name: ListWorkflows :many
SELECT * FROM workflow WHERE owner_id = $1 ORDER BY id;

-- name: GetWorkflow :one
SELECT * FROM workflow WHERE owner_id = $1 AND id = $2;

-- name: SaveWorkflow :execrows
INSERT INTO workflow (id, owner_id, name, person_id, team_id, network, instructions,
                      min_interval_sec, max_interval_sec, window_start_minute, window_end_minute,
                      time_zone, auto_send, enabled, next_run_at, plan)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
ON CONFLICT (id) DO UPDATE
SET name = excluded.name, person_id = excluded.person_id, team_id = excluded.team_id,
    network = excluded.network, instructions = excluded.instructions,
    min_interval_sec = excluded.min_interval_sec, max_interval_sec = excluded.max_interval_sec,
    window_start_minute = excluded.window_start_minute, window_end_minute = excluded.window_end_minute,
    time_zone = excluded.time_zone, auto_send = excluded.auto_send, enabled = excluded.enabled,
    next_run_at = excluded.next_run_at, plan = excluded.plan
WHERE workflow.owner_id = excluded.owner_id;

-- name: DeleteWorkflow :execrows
DELETE FROM workflow WHERE owner_id = $1 AND id = $2;

-- name: LockDueWorkflow :one
SELECT * FROM workflow WHERE id = $1 AND enabled AND next_run_at IS NOT NULL FOR UPDATE;

-- name: SetNextRun :exec
UPDATE workflow SET next_run_at = $2 WHERE id = $1;

-- name: CreateRun :one
INSERT INTO workflow_run (id, owner_id, workflow_id, status, body, error, person_id, team_id, network, message_id, steps)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING *;

-- name: ListRecentRuns :many
SELECT sqlc.embed(r), coalesce(m.body, '')::text AS source FROM workflow w
CROSS JOIN LATERAL (
    SELECT x.id FROM workflow_run x WHERE x.workflow_id = w.id ORDER BY x.id DESC LIMIT 5
) recent
JOIN workflow_run r ON r.id = recent.id
LEFT JOIN message m ON m.id = r.message_id
WHERE w.owner_id = $1
ORDER BY r.id DESC;

-- name: DecideRun :one
-- Changes a waiting run one time only, so two approvals send one message.
UPDATE workflow_run SET status = $3, body = CASE WHEN @body::text = '' THEN body ELSE @body::text END
WHERE owner_id = $1 AND id = $2 AND status = 'waiting'
RETURNING *;

-- name: DismissDrafts :many
-- The answers of the assistant that wait in a conversation, or in all the
-- conversations with a person.
UPDATE workflow_run r SET status = 'dismissed'
FROM message m JOIN conversation c ON c.id = m.conversation_id LEFT JOIN identity i ON i.id = c.identity_id
WHERE r.owner_id = $1 AND m.id = r.message_id AND r.workflow_id IS NULL AND r.status = 'waiting'
  AND (c.id = sqlc.narg('conversation_id')::text OR i.person_id = sqlc.narg('person_id')::text)
RETURNING r.*;

-- name: GetRun :one
SELECT * FROM workflow_run WHERE owner_id = $1 AND id = $2;

-- name: SetRunSteps :exec
UPDATE workflow_run SET steps = $2 WHERE id = $1;

-- name: ListRuns :many
-- An old run has no target of its own, so the workflow gives it.
SELECT r.id, r.workflow_id, r.status, r.body, r.error, r.created_at, r.steps,
       coalesce(w.name, '')::text AS workflow_name,
       coalesce(r.person_id, w.person_id) AS person_id, coalesce(r.team_id, w.team_id) AS team_id,
       coalesce(nullif(r.network, ''), w.network, '')::text AS network, coalesce(m.body, '')::text AS source
FROM workflow_run r
LEFT JOIN workflow w ON w.id = r.workflow_id
LEFT JOIN message m ON m.id = r.message_id
WHERE r.owner_id = $1 AND (r.status = 'waiting' OR NOT @only_waiting::boolean)
ORDER BY r.id DESC LIMIT 100;

-- name: CountSentRuns :one
-- The messages that the assistant sent on its own since a time.
SELECT count(*) FROM workflow_run
WHERE owner_id = $1 AND workflow_id IS NULL AND status = 'sent' AND created_at >= $2;

-- name: StopWorkflows :exec
UPDATE workflow SET enabled = false, next_run_at = NULL WHERE owner_id = $1 AND enabled;

-- name: CreateAssistantMessage :exec
INSERT INTO assistant_message (id, owner_id, from_me, body, workflow_id) VALUES ($1, $2, $3, $4, $5);

-- name: ListAssistantMessages :many
SELECT * FROM (
    SELECT * FROM assistant_message WHERE owner_id = $1 ORDER BY id DESC LIMIT 100
) m ORDER BY id;

-- name: ClearAssistantMessages :exec
DELETE FROM assistant_message WHERE owner_id = $1;

-- name: ListTriggeredWorkflows :many
-- The workflows that a message of this chat can start.
SELECT w.* FROM workflow w
WHERE w.owner_id = @owner_id AND w.enabled AND w.next_run_at IS NULL
  AND (w.team_id = sqlc.narg('team_id')::text OR w.network = @network);
