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
                      time_zone, auto_send, enabled, next_run_at, plan, space_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
ON CONFLICT (id) DO UPDATE
SET name = excluded.name, person_id = excluded.person_id, team_id = excluded.team_id,
    network = excluded.network, instructions = excluded.instructions,
    min_interval_sec = excluded.min_interval_sec, max_interval_sec = excluded.max_interval_sec,
    window_start_minute = excluded.window_start_minute, window_end_minute = excluded.window_end_minute,
    time_zone = excluded.time_zone, auto_send = excluded.auto_send, enabled = excluded.enabled,
    next_run_at = excluded.next_run_at, plan = excluded.plan
WHERE workflow.owner_id = excluded.owner_id;

-- name: KeepWorkflowFiles :exec
-- The files of the steps belong to the workflow. The clean-up of the uploads
-- removes the ones that the steps do not use any more.
UPDATE attachment SET workflow_id = CASE WHEN id = ANY (@ids::text[]) THEN @workflow_id::text END
WHERE owner_id = @owner_id AND message_id IS NULL AND (id = ANY (@ids::text[]) OR workflow_id = @workflow_id::text);

-- name: DeleteWorkflow :execrows
DELETE FROM workflow WHERE owner_id = $1 AND id = $2;

-- name: LockDueWorkflow :one
SELECT * FROM workflow WHERE id = $1 AND enabled AND next_run_at IS NOT NULL FOR UPDATE;

-- name: SetNextRun :exec
UPDATE workflow SET next_run_at = $2 WHERE id = $1;

-- name: LockWorkflow :one
-- Each run starts under this lock, and a stop or a change of the workflow waits
-- for it.
SELECT * FROM workflow WHERE owner_id = $1 AND id = $2 FOR UPDATE;

-- name: CreateRun :one
INSERT INTO workflow_run (id, owner_id, workflow_id, status, body, error, person_id, team_id, network, message_id, steps,
                          state, resume_at, sent, last_sent_at, read_to, accounts, agent, file_id, calls)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20) RETURNING *;

-- name: ContinueRun :one
-- Writes the next state of a run. A run that has a different status now, for
-- example because the user stopped it, does not change.
UPDATE workflow_run SET status = @status, body = @body, error = @error, steps = @steps, state = @state,
    resume_at = @resume_at, sent = @sent, last_sent_at = @last_sent_at, read_to = @read_to,
    file_id = @file_id, calls = @calls
WHERE owner_id = @owner_id AND id = @id AND status = @from_status::text
RETURNING *;

-- name: ClaimRun :one
-- An answer and the end of the time can come together. Only one continues the
-- run, and a job for an earlier wait does nothing.
UPDATE workflow_run SET status = 'running'
WHERE owner_id = @owner_id AND id = @id AND status = 'paused'
  AND resume_at = @at::timestamptz
RETURNING *;

-- name: RetryRun :one
UPDATE workflow_run SET status = 'running', error = ''
WHERE owner_id = $1 AND id = $2 AND status = 'failed' AND state IS NOT NULL
RETURNING *;

-- name: StopRun :one
UPDATE workflow_run SET status = 'stopped', error = @error, state = NULL
WHERE owner_id = @owner_id AND id = @id AND status IN ('running', 'paused', 'waiting')
RETURNING *;

-- name: ListOpenRuns :many
-- The runs in this chat that did not do all their steps. A run in its first turn
-- has no state. With a message, the list also has the runs that read it as an
-- answer.
SELECT r.id, r.workflow_id, r.status, r.person_id, r.resume_at, (r.state IS NULL)::boolean AS first_turn FROM workflow_run r
WHERE r.owner_id = @owner_id AND r.workflow_id IS NOT NULL
  AND (r.status = 'running' OR (r.status IN ('waiting', 'paused') AND r.state IS NOT NULL)
       OR (@message_id::text <> '' AND r.read_to > @message_id::text))
  AND CASE WHEN sqlc.narg('team_id')::text IS NULL THEN r.team_id IS NULL AND r.network = @network
           ELSE r.team_id = sqlc.narg('team_id')::text END;

-- name: StopOpenRuns :exec
-- A run that works at this moment sends nothing more. A message that waits for
-- the user stays, but no step comes after it, and a failed run cannot try again.
-- Without a workflow and without a space, it stops the runs of all the workflows.
UPDATE workflow_run SET state = NULL, status = CASE WHEN status IN ('waiting', 'failed') THEN status ELSE 'stopped' END,
    error = CASE WHEN status IN ('waiting', 'failed') THEN error ELSE @error END
WHERE workflow_run.owner_id = @owner_id AND (status IN ('paused', 'running') OR (status IN ('waiting', 'failed') AND state IS NOT NULL))
  AND (@workflow_id::text = '' OR workflow_id = @workflow_id::text)
  AND (@space_id::text = '' OR workflow_id IN (SELECT w.id FROM workflow w WHERE w.space_id = @space_id::text));

-- name: FailInterruptedRuns :exec
-- The hub calls this at startup.
UPDATE workflow_run SET status = 'failed', error = @error WHERE owner_id = @owner_id AND status = 'running';

-- name: HasAnswerSince :one
-- True when a person wrote in a chat after a moment. The ID of a message holds
-- the time when Tutti got it.
SELECT EXISTS (
    SELECT 1 FROM message m
    JOIN conversation c ON c.id = m.conversation_id
    LEFT JOIN identity i ON i.id = c.identity_id
    WHERE m.owner_id = @owner_id AND m.id > @after::text AND m.sender_identity_id IS NOT NULL
      AND m.sent_at >= @since::timestamptz AND NOT m.notice
      AND NOT c.account_id = ANY (@closed::text[])
      AND CASE WHEN @team_id::text = '' THEN m.team_id IS NULL AND i.person_id = @person_id::text AND c.network = @network::text
               ELSE m.team_id = @team_id::text END
);

-- name: ListAnswers :many
-- What a person wrote in a chat since a message, together with this message. The
-- newest is first.
SELECT m.body FROM message m
JOIN conversation c ON c.id = m.conversation_id
JOIN identity i ON i.id = c.identity_id
WHERE m.owner_id = @owner_id AND m.id >= @first::text
  AND m.sender_identity_id IS NOT NULL AND NOT m.notice AND m.team_id IS NULL
  AND m.deleted_at IS NULL AND m.author_deleted_at IS NULL
  AND i.person_id = @person_id AND c.network = @network AND NOT c.account_id = ANY (@closed::text[])
ORDER BY m.id DESC LIMIT 200;

-- name: CountSentToday :one
-- The messages of one workflow since a time, for its limit.
SELECT coalesce(sum(sent), 0)::bigint FROM workflow_run
WHERE owner_id = $1 AND workflow_id = $2 AND last_sent_at >= $3;

-- name: LastRunAt :one
-- The last run that read its messages to the end.
SELECT coalesce(max(created_at), 'epoch')::timestamptz FROM workflow_run
WHERE owner_id = $1 AND workflow_id = $2 AND status NOT IN ('failed', 'stopped', 'running');

-- name: ListOpenDrafts :many
SELECT id, person_id, team_id, network, body, accounts FROM workflow_run
WHERE owner_id = $1 AND status = 'drafted' AND NOT draft_taken ORDER BY id DESC LIMIT 100;

-- name: TakeDrafts :many
UPDATE workflow_run SET draft_taken = true
WHERE owner_id = @owner_id AND id = ANY (@ids::text[]) AND status = 'drafted' AND NOT draft_taken
RETURNING id;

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
-- Changes a waiting run one time only, so two approvals send one message. A call
-- is no message.
UPDATE workflow_run SET status = @status, body = CASE WHEN @body::text = '' THEN body ELSE @body::text END,
    sent = sent + CASE WHEN @status = 'sent' AND NOT calls THEN 1 ELSE 0 END,
    last_sent_at = CASE WHEN @status = 'sent' AND NOT calls THEN now() ELSE last_sent_at END
WHERE owner_id = @owner_id AND id = @id AND status = 'waiting'
RETURNING *;

-- name: PauseRun :exec
-- After an approval in the middle of a run, a job does the next steps. An answer
-- can come before this job, so the state has the time of the approval.
UPDATE workflow_run SET status = 'paused', resume_at = @resume_at, read_to = @read::text, state = jsonb_set(state, '{read}', to_jsonb(@read::text))
WHERE owner_id = @owner_id AND id = @id;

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
SELECT r.id, r.workflow_id, r.status, r.body, r.error, r.created_at, r.steps, r.sent, r.draft_taken,
       coalesce(w.name, '')::text AS workflow_name,
       coalesce(r.person_id, w.person_id) AS person_id, coalesce(r.team_id, w.team_id) AS team_id,
       coalesce(nullif(r.network, ''), w.network, '')::text AS network, coalesce(m.body, '')::text AS source,
       w.space_id, r.accounts, r.agent, r.message_id, m.sent_at AS source_at,
       coalesce(i.address, '')::text AS source_address, coalesce(i.display_name, '')::text AS source_name, coalesce(i.phone, '')::text AS source_phone,
       (r.status = 'failed' AND r.state IS NOT NULL)::boolean AS can_retry, r.file_id, r.calls
FROM workflow_run r
LEFT JOIN workflow w ON w.id = r.workflow_id
LEFT JOIN message m ON m.id = r.message_id
LEFT JOIN identity i ON i.id = m.sender_identity_id
WHERE r.owner_id = $1 AND (NOT @only_waiting::boolean OR r.status = 'waiting' OR (r.status = 'drafted' AND NOT r.draft_taken))
ORDER BY r.id DESC LIMIT 100;

-- name: CountSentRuns :one
-- The messages that the assistant sent on its own since a time.
SELECT count(*) FROM workflow_run
WHERE owner_id = $1 AND workflow_id IS NULL AND status = 'sent' AND created_at >= $2;

-- name: StopWorkflows :exec
UPDATE workflow SET enabled = false, next_run_at = NULL WHERE owner_id = $1 AND enabled;

-- name: CreateAssistantMessage :exec
INSERT INTO assistant_message (id, owner_id, from_me, body, workflow_id, workflow_name, space_id, file_id, has_times, card) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, @card);

-- name: ListAssistantMessages :many
SELECT * FROM (
    SELECT * FROM assistant_message WHERE owner_id = $1 AND space_id IS NOT DISTINCT FROM sqlc.narg('space_id')::text ORDER BY id DESC LIMIT 100
) m ORDER BY id;

-- name: LockAssistantMessage :one
SELECT * FROM assistant_message
WHERE owner_id = $1 AND id = $2 AND space_id IS NOT DISTINCT FROM sqlc.narg('space_id')::text FOR UPDATE;

-- name: LockCardsOfMessages :many
-- The cards that sent some of these messages. See batchClientID.
SELECT a.id, a.card FROM assistant_message a
WHERE a.owner_id = @owner_id AND a.id IN (
    SELECT split_part(m.client_id, ':', 2) FROM message m
    WHERE m.owner_id = @owner_id AND m.id = ANY (@messages::text[]) AND m.client_id LIKE 'batch:%')
ORDER BY a.id FOR UPDATE;

-- name: SetAssistantCard :exec
UPDATE assistant_message SET card = $3 WHERE owner_id = $1 AND id = $2;

-- name: ClearAssistantMessages :exec
DELETE FROM assistant_message WHERE owner_id = $1 AND space_id IS NOT DISTINCT FROM sqlc.narg('space_id')::text;

-- name: ListTriggeredWorkflows :many
-- The workflows that a message of this chat can start. A workflow with a list
-- of networks starts on each of them.
SELECT w.* FROM workflow w
WHERE w.owner_id = @owner_id AND w.enabled AND w.next_run_at IS NULL
  AND CASE WHEN sqlc.narg('team_id')::text IS NOT NULL THEN w.team_id = sqlc.narg('team_id')::text
           WHEN w.team_id IS NOT NULL THEN false
           WHEN w.plan ? 'networks' THEN w.plan -> 'networks' @> to_jsonb(@network::text)
           ELSE w.network = @network::text END;

-- name: AddLocalModelPart :exec
INSERT INTO local_model_part (owner_id, local_model_id, digest) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: ListLocalModelParts :many
SELECT local_model_id, digest FROM local_model_part WHERE owner_id = $1;
