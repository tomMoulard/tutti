-- name: CreateLive :exec
INSERT INTO live_location (message_id, owner_id, place, seen_at, ends_at, ended_at, secret)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListLives :many
-- The live locations of these messages. A position does not live longer than
-- its end, also when the job that removes it is late.
SELECT message_id, seen_at, ends_at, secret, ended_at,
       (CASE WHEN ends_at > now() THEN place END)::jsonb AS place
FROM live_location WHERE owner_id = $1 AND message_id = ANY (@message_ids::text[]);

-- name: ListOwnLives :many
-- The live locations of the owner that run now. A share that no network
-- accepted is not one of them, but one that possibly left is.
SELECT l.message_id, l.ends_at, coalesce(m.team_id, '')::text AS team_id, coalesce(c.account_id, '')::text AS account_id,
       (CASE WHEN m.team_id IS NULL THEN coalesce(i.person_id, '') ELSE '' END)::text AS person_id,
       coalesce(t.name, p.name, '')::text AS title
FROM live_location l
JOIN message m ON m.id = l.message_id
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
LEFT JOIN person p ON p.id = i.person_id
LEFT JOIN team t ON t.id = m.team_id
WHERE l.owner_id = $1 AND l.ended_at IS NULL AND l.ends_at > now() AND m.sender_identity_id IS NULL AND m.scheduled_at IS NULL
  AND (m.external_id IS NOT NULL OR EXISTS (SELECT 1 FROM delivery d WHERE d.message_id = m.id AND (d.status <> 'failed' OR d.unsure)))
ORDER BY l.ends_at, l.message_id;

-- name: MoveLive :execrows
-- mine selects a live location of the owner, or of a different person.
UPDATE live_location l SET place = @place, seen_at = @at
FROM message m
WHERE m.id = l.message_id AND l.owner_id = @owner_id AND l.message_id = @message_id AND (m.sender_identity_id IS NULL OR NOT @mine::boolean)
  AND l.ended_at IS NULL AND l.ends_at > now() AND l.seen_at <= @at;

-- name: EndLive :execrows
UPDATE live_location SET ended_at = @at::timestamptz, place = NULL, secret = NULL
WHERE owner_id = @owner_id AND message_id = @message_id AND ended_at IS NULL;

-- name: StopLive :execrows
-- The end that the owner wants. Until the planned end, a second stop finds the
-- live location again, because a network can refuse the first one.
UPDATE live_location l SET ended_at = coalesce(l.ended_at, @at::timestamptz), place = NULL, secret = NULL
FROM message m
WHERE m.id = l.message_id AND l.owner_id = @owner_id AND l.message_id = @message_id AND m.sender_identity_id IS NULL
  AND l.ends_at > @at::timestamptz;

-- name: DeleteLive :exec
DELETE FROM live_location WHERE owner_id = $1 AND message_id = $2;

-- name: FindLiveBySecret :one
-- The public page. It knows the secret, and learns only the position. The link
-- works only while ListOwnLives shows the share to the owner.
SELECT place, seen_at, ends_at FROM live_location l
WHERE secret = @secret::text AND ended_at IS NULL AND ends_at > now() AND place IS NOT NULL
  AND EXISTS (SELECT 1 FROM delivery d WHERE d.message_id = l.message_id AND (d.status <> 'failed' OR d.unsure));
