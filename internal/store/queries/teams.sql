-- name: CreateTeam :exec
INSERT INTO team (id, owner_id, name, mode, tag) VALUES ($1, $2, $3, $4, $5);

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
SELECT tm.team_id, i.person_id, p.name, i.network, i.address
FROM team_member tm
JOIN identity i ON i.id = tm.identity_id
JOIN person p ON p.id = i.person_id
WHERE tm.owner_id = $1
ORDER BY tm.identity_id;

-- name: ListTeamLegs :many
SELECT l.conversation_id, c.network, c.account_id, c.external_id, (c.identity_id IS NULL)::boolean AS is_group
FROM team_leg l JOIN conversation c ON c.id = l.conversation_id
WHERE l.owner_id = $1 AND l.team_id = $2
ORDER BY l.conversation_id;

-- name: ListTeamsOfConversation :many
SELECT t.* FROM team_leg l JOIN team t ON t.id = l.team_id
WHERE l.owner_id = $1 AND l.conversation_id = $2;
