-- name: CreateTeam :exec
INSERT INTO team (id, owner_id, name, mode, tag, client_id) VALUES ($1, $2, $3, $4, $5, $6);

-- name: FindTeamByClientID :one
SELECT id FROM team WHERE owner_id = $1 AND client_id = $2;

-- name: GetTeam :one
SELECT * FROM team WHERE owner_id = $1 AND id = $2;

-- name: ListTeams :many
SELECT * FROM team WHERE owner_id = $1 ORDER BY id;

-- name: RemoveOtherTeamMembers :exec
DELETE FROM team_member
WHERE owner_id = $1 AND team_id = $2 AND NOT identity_id = ANY (@keep_identity_ids::text[]);

-- name: ListTeamTags :many
SELECT tag FROM team WHERE owner_id = $1;

-- name: AddTeamMember :exec
INSERT INTO team_member (owner_id, team_id, identity_id) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: AddTeamLeg :exec
INSERT INTO team_leg (owner_id, team_id, conversation_id) VALUES ($1, $2, $3);

-- name: ListTeamMembers :many
-- is_new is true until the person gets an answer of the owner.
SELECT tm.team_id, tm.identity_id, i.person_id, p.name, i.display_name, i.network, i.address, coalesce(b.name, '')::text AS added_by, tm.added_at,
       (tm.added_at IS NOT NULL AND NOT EXISTS (
           SELECT 1 FROM message m WHERE m.team_id = tm.team_id AND m.sender_identity_id IS NULL AND NOT m.notice
             AND m.only_identity_id IS NULL AND m.scheduled_at IS NULL AND m.sent_at > tm.added_at
             AND (NOT m.only_some OR EXISTS (SELECT 1 FROM message_receiver r WHERE r.message_id = m.id AND r.identity_id = tm.identity_id))))::boolean AS is_new
FROM team_member tm
JOIN identity i ON i.id = tm.identity_id
JOIN person p ON p.id = i.person_id
LEFT JOIN identity bi ON bi.id = tm.added_by
LEFT JOIN person b ON b.id = bi.person_id
WHERE tm.owner_id = $1
ORDER BY tm.added_at NULLS FIRST, tm.identity_id;

-- name: ListTeamIdentities :many
-- The members of one team, for a mention.
SELECT i.id, i.network, i.address
FROM team_member tm JOIN identity i ON i.id = tm.identity_id
WHERE tm.owner_id = $1 AND tm.team_id = $2;

-- name: ListNamedPeople :many
-- The persons that a message names.
SELECT i.id, i.person_id, p.name, i.network, i.address, i.display_name
FROM identity i JOIN person p ON p.id = i.person_id
WHERE i.owner_id = $1 AND i.id = ANY (@ids::text[])
ORDER BY array_position(@ids::text[], i.id);

-- name: ListMemberIdentities :many
-- The members of one team with all that the hub knows of them.
SELECT i.* FROM team_member tm JOIN identity i ON i.id = tm.identity_id
WHERE tm.owner_id = $1 AND tm.team_id = $2;

-- name: ListTeamLegs :many
SELECT l.conversation_id, c.network, c.account_id, c.external_id, (c.identity_id IS NULL)::boolean AS is_group,
       coalesce(c.identity_id, '')::text AS identity_id, c.timer_seconds
FROM team_leg l JOIN conversation c ON c.id = l.conversation_id
WHERE l.owner_id = $1 AND l.team_id = $2
ORDER BY l.conversation_id;

-- name: ListTeamNetworks :many
-- The networks that carry each team. A team that is not here has no
-- conversation, because the owner left it.
SELECT DISTINCT l.team_id, c.network
FROM team_leg l JOIN conversation c ON c.id = l.conversation_id
WHERE l.owner_id = $1;

-- name: RenameTeam :exec
UPDATE team SET name = $3 WHERE owner_id = $1 AND id = $2;

-- name: SetMembersKnown :exec
UPDATE team SET members_known = $3 WHERE owner_id = $1 AND id = $2;

-- name: RemoveTeamMember :exec
DELETE FROM team_member WHERE owner_id = $1 AND team_id = $2 AND identity_id = $3;

-- name: DeleteTeamLeg :exec
DELETE FROM team_leg WHERE owner_id = $1 AND team_id = $2 AND conversation_id = $3;

-- name: DeleteTeamLegs :exec
DELETE FROM team_leg WHERE owner_id = $1 AND team_id = $2;

-- name: TeamHasScheduled :one
SELECT EXISTS (SELECT 1 FROM message WHERE owner_id = $1 AND team_id = $2 AND scheduled_at IS NOT NULL);

-- name: ListTeamIDsOfGroup :many
SELECT l.team_id FROM team_leg l JOIN conversation c ON c.id = l.conversation_id
WHERE l.owner_id = @owner_id AND c.account_id = @account_id AND c.external_id = @external_id;

-- name: ListTeamsOfConversation :many
SELECT t.* FROM team_leg l JOIN team t ON t.id = l.team_id
WHERE l.owner_id = $1 AND l.conversation_id = $2;
