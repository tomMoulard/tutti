-- name: AddReceiver :exec
INSERT INTO message_receiver (owner_id, message_id, position, identity_id, copy) VALUES ($1, $2, $3, $4, $5);

-- name: ListReceivers :many
SELECT r.message_id, r.identity_id, r.copy, coalesce(i.person_id, '')::text AS person_id,
       coalesce(p.name, '')::text AS name, coalesce(i.address, '')::text AS address,
       coalesce(i.display_name, '')::text AS display_name
FROM message_receiver r
LEFT JOIN identity i ON i.id = r.identity_id
LEFT JOIN person p ON p.id = i.person_id
WHERE r.owner_id = $1 AND r.message_id = ANY (@message_ids::text[])
ORDER BY r.message_id, r.position;

-- name: FindMail :one
-- An email of one account. The same discussion can have many conversations,
-- because each list of people is one conversation.
SELECT m.id, m.team_id, m.thread_id, m.sender_identity_id, m.body, m.sent_at FROM message m
JOIN conversation c ON c.id = m.conversation_id
WHERE m.owner_id = @owner_id AND m.external_id = @external_id::text AND c.account_id = @account_id
UNION ALL
SELECT m.id, m.team_id, m.thread_id, m.sender_identity_id, m.body, m.sent_at FROM delivery d
JOIN message m ON m.id = d.message_id
JOIN conversation c ON c.id = d.conversation_id
WHERE d.owner_id = @owner_id AND d.external_id = @external_id::text AND c.account_id = @account_id
LIMIT 1;

-- name: ListMailThreads :many
-- The last discussions by email with one person only, the newest first. An
-- answer has the subject too, for a discussion that started without one.
SELECT x.id, x.account_id, x.subject FROM (
    SELECT coalesce(m.thread_id, m.id) AS id, min(c.account_id)::text AS account_id, max(m.sent_at) AS last_at,
           coalesce((array_agg(m.subject ORDER BY m.thread_id IS NOT NULL, m.sent_at) FILTER (WHERE m.subject <> ''))[1], '')::text AS subject
    FROM message m
    JOIN conversation c ON c.id = m.conversation_id
    JOIN identity i ON i.id = c.identity_id
    WHERE m.owner_id = @owner_id AND i.person_id = @person_id AND c.network = 'email' AND m.team_id IS NULL
      AND m.scheduled_at IS NULL AND m.deleted_at IS NULL AND NOT m.removed AND NOT m.notice AND NOT c.account_id = ANY (@closed::text[])
    GROUP BY coalesce(m.thread_id, m.id)
) x
WHERE x.subject <> ''
ORDER BY x.last_at DESC, x.id DESC LIMIT 5;

-- name: LastMailOfThread :one
-- The email that the next one of a discussion with one person answers, and the
-- subject of the discussion, as in ListMailThreads.
SELECT x.external_id::text AS external_id, coalesce((
    SELECT m.subject FROM message m
    WHERE m.owner_id = @owner_id AND (m.id = @thread_id::text OR m.thread_id = @thread_id::text) AND m.subject <> ''
    ORDER BY m.thread_id IS NOT NULL, m.sent_at LIMIT 1
), '')::text AS subject
FROM (
    SELECT m.external_id, m.sent_at, m.id FROM message m
    WHERE m.owner_id = @owner_id AND (m.id = @thread_id::text OR m.thread_id = @thread_id::text) AND m.external_id IS NOT NULL
    UNION ALL
    SELECT d.external_id, m.sent_at, m.id FROM delivery d
    JOIN message m ON m.id = d.message_id
    WHERE d.owner_id = @owner_id AND (m.id = @thread_id::text OR m.thread_id = @thread_id::text) AND d.external_id IS NOT NULL
) x ORDER BY x.sent_at DESC, x.id DESC LIMIT 1;

-- name: LastMail :one
-- The email that the next one answers. An answer to some of the people is not for the others.
SELECT x.external_id::text AS external_id FROM (
    SELECT m.external_id, m.sent_at, m.id FROM message m
    JOIN conversation c ON c.id = m.conversation_id
    WHERE m.owner_id = @owner_id AND m.team_id = @team_id::text AND m.external_id IS NOT NULL AND c.account_id = @account_id
    UNION ALL
    SELECT d.external_id, m.sent_at, m.id FROM delivery d
    JOIN message m ON m.id = d.message_id
    JOIN conversation c ON c.id = d.conversation_id
    WHERE d.owner_id = @owner_id AND m.team_id = @team_id::text AND d.external_id IS NOT NULL
      AND m.only_identity_id IS NULL AND NOT m.only_some AND c.account_id = @account_id
) x ORDER BY x.sent_at DESC, x.id DESC LIMIT 1;

-- name: LastMailThread :one
-- The discussion that the next email of the owner continues.
SELECT coalesce(m.thread_id, m.id)::text AS thread_id FROM message m
WHERE m.owner_id = @owner_id AND m.team_id = @team_id::text AND NOT m.notice AND m.scheduled_at IS NULL
  AND m.deleted_at IS NULL AND m.only_identity_id IS NULL AND NOT m.only_some
ORDER BY m.sent_at DESC, m.id DESC LIMIT 1;

-- name: ListMailTeams :many
-- The teams that are emails, with the last email that arrived from the network,
-- and the email that started its discussion.
SELECT l.team_id, a.address AS own_address, coalesce(last.id, '')::text AS last_id, coalesce(i.address, '')::text AS last_sender,
       coalesce(first.id, last.id, '')::text AS first_id, coalesce(CASE WHEN first.id IS NULL THEN i.address ELSE fi.address END, '')::text AS first_sender
FROM team_leg l
JOIN team t ON t.id = l.team_id
JOIN conversation c ON c.id = l.conversation_id
JOIN account a ON a.id = c.account_id
LEFT JOIN LATERAL (
    SELECT m.id, m.sender_identity_id, m.thread_id FROM message m
    WHERE m.team_id = l.team_id AND m.conversation_id IS NOT NULL
    ORDER BY m.sent_at DESC, m.id DESC LIMIT 1
) last ON true
LEFT JOIN message first ON first.id = last.thread_id AND first.team_id = l.team_id
LEFT JOIN identity i ON i.id = last.sender_identity_id
LEFT JOIN identity fi ON fi.id = first.sender_identity_id
WHERE l.owner_id = $1 AND t.mode = 'native' AND c.network = 'email';

-- name: JoinTeam :exec
INSERT INTO team_member (owner_id, team_id, identity_id, added_at, added_by)
VALUES (@owner_id, @team_id, @identity_id, @added_at, @added_by)
ON CONFLICT DO NOTHING;

-- name: MoveTeamLeg :exec
-- The next message of the team goes to the larger list of people.
UPDATE team_leg l SET conversation_id = @conversation_id::text
WHERE l.owner_id = @owner_id AND l.team_id = @team_id
  AND NOT EXISTS (SELECT 1 FROM team_leg o WHERE o.conversation_id = @conversation_id::text);

-- name: NameMailTeam :exec
-- The name of an email is the subject of its last message.
UPDATE team t SET name = @name
WHERE t.owner_id = @owner_id AND t.id = @id
  AND NOT EXISTS (SELECT 1 FROM message m WHERE m.team_id = t.id AND m.conversation_id IS NOT NULL AND m.sent_at > @at);
