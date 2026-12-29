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
