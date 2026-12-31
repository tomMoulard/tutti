-- name: CreateCall :exec
INSERT INTO call (id, owner_id, identity_id, network, incoming, state, started_at, account_id)
VALUES ($1, $2, $3, $4, $5, 'ringing', $6, $7)
ON CONFLICT (id) DO NOTHING;

-- name: GetCall :one
SELECT c.*, i.person_id, p.name AS person_name
FROM call c JOIN identity i ON i.id = c.identity_id JOIN person p ON p.id = i.person_id
WHERE c.owner_id = $1 AND c.id = $2;

-- name: ListActiveCalls :many
SELECT c.*, i.person_id, p.name AS person_name
FROM call c JOIN identity i ON i.id = c.identity_id JOIN person p ON p.id = i.person_id
WHERE c.owner_id = $1 AND c.state IN ('ringing', 'connected')
ORDER BY c.id;

-- name: SetCallState :execrows
-- The from_states guard makes a late or repeated event harmless.
UPDATE call
SET state = @state, error = @error,
    connected_at = CASE WHEN @state::text = 'connected' THEN @at::timestamptz ELSE connected_at END,
    ended_at = CASE WHEN @state::text IN ('ended', 'failed') THEN @at::timestamptz ELSE ended_at END
WHERE owner_id = @owner_id AND id = @id AND state = ANY (@from_states::text[]);

-- name: FailInterruptedCalls :exec
UPDATE call SET state = 'failed', error = $2, ended_at = now()
WHERE owner_id = $1 AND state IN ('ringing', 'connected');

-- name: SetCallMedia :execrows
UPDATE call SET muted = @muted, video = @video, had_video = had_video OR @video
WHERE owner_id = @owner_id AND id = @id AND state IN ('ringing', 'connected');

-- name: MarkCallEndedByMe :exec
UPDATE call SET ended_by_me = true WHERE owner_id = $1 AND id = $2 AND state IN ('ringing', 'connected');

-- name: LastCall :one
-- The network and the address of the last call that the user made or answered.
SELECT c.network, i.address FROM call c JOIN identity i ON i.id = c.identity_id
WHERE c.owner_id = @owner_id AND i.person_id = @person_id AND (NOT c.incoming OR c.connected_at IS NOT NULL)
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
ORDER BY c.started_at DESC, c.id DESC LIMIT 1;

-- name: ListPastCalls :many
-- Only a missed call has a line in the activity.
SELECT sqlc.embed(c), i.person_id, i.address, p.name AS person_name,
       (a.id IS NOT NULL)::boolean AS missed, (CASE WHEN a.unread THEN a.id ELSE '' END)::text AS activity_id
FROM call c JOIN identity i ON i.id = c.identity_id JOIN person p ON p.id = i.person_id
LEFT JOIN activity a ON a.owner_id = c.owner_id AND a.call_id = c.id AND a.kind = 'call'
WHERE c.owner_id = @owner_id AND c.state IN ('ended', 'failed')
  AND (a.id IS NOT NULL OR NOT @only_missed::boolean)
  AND NOT i.person_id = ANY (@hidden::text[]) AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
ORDER BY c.started_at DESC, c.id DESC LIMIT 200;

-- name: CountMissedCalls :one
SELECT count(*)::integer FROM activity a JOIN call c ON c.id = a.call_id JOIN identity i ON i.id = c.identity_id
WHERE a.owner_id = @owner_id AND a.kind = 'call' AND a.unread AND NOT i.person_id = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[]);
