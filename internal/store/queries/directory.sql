-- name: UpsertOwner :exec
INSERT INTO owner (id, name) VALUES ($1, $2)
ON CONFLICT (id) DO UPDATE SET name = excluded.name;

-- name: UpsertAccount :one
INSERT INTO account (id, owner_id, network) VALUES ($1, $2, $3)
ON CONFLICT (owner_id, network) DO UPDATE SET network = excluded.network
RETURNING *;

-- name: SetAccountLogin :exec
UPDATE account SET login = sqlc.narg('login') WHERE owner_id = @owner_id AND network = @network;

-- name: ReplaceAccountLogin :exec
-- It never adds a login that the owner deleted.
UPDATE account SET login = @login WHERE owner_id = @owner_id AND network = @network AND login IS NOT NULL;

-- name: ListAccountLogins :many
SELECT * FROM account WHERE owner_id = $1 AND login IS NOT NULL;

-- name: CreatePerson :exec
INSERT INTO person (id, owner_id, name) VALUES ($1, $2, $3);

-- name: GetPerson :one
SELECT * FROM person WHERE owner_id = $1 AND id = $2 AND merged_into IS NULL;

-- name: ListPersons :many
SELECT id, name FROM person WHERE owner_id = $1 AND id = ANY (@ids::text[]) AND merged_into IS NULL;

-- name: LockPersons :many
SELECT * FROM person
WHERE owner_id = $1 AND id = ANY (@ids::text[]) AND merged_into IS NULL
ORDER BY id FOR UPDATE;

-- name: SetMergedInto :exec
UPDATE person SET merged_into = $3 WHERE owner_id = $1 AND id = $2;

-- name: CreateIdentity :one
INSERT INTO identity (id, owner_id, person_id, network, address, display_name, phone, email)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: FindIdentity :one
SELECT * FROM identity WHERE owner_id = $1 AND network = $2 AND address = $3;

-- name: FillIdentityContact :exec
UPDATE identity
SET phone = CASE WHEN phone = '' THEN @phone::text ELSE phone END,
    email = CASE WHEN email = '' THEN @email::text ELSE email END
WHERE owner_id = @owner_id AND id = @id;

-- name: ListPersonIdentities :many
SELECT * FROM identity WHERE owner_id = $1 AND person_id = ANY (@person_ids::text[])
ORDER BY id;

-- name: PickIdentity :one
-- The address of a person on one network. When there are many, the one with the
-- latest message wins.
SELECT i.* FROM identity i
WHERE i.owner_id = @owner_id AND i.person_id = @person_id AND i.network = @network
ORDER BY (SELECT max(m.sent_at) FROM conversation c JOIN message m ON m.conversation_id = c.id
          WHERE c.identity_id = i.id) DESC NULLS LAST, i.id
LIMIT 1;

-- name: MoveIdentities :many
UPDATE identity SET person_id = @to_person_id
WHERE owner_id = @owner_id AND person_id = @from_person_id
RETURNING id;

-- name: MoveIdentitiesByID :exec
UPDATE identity SET person_id = @to_person_id
WHERE owner_id = @owner_id AND id = ANY (@ids::text[]);

-- name: ListMergeCandidates :many
-- An equal name is a weak reason, so the reasons with a phone or an email come first.
SELECT a.person_id AS keep_id, b.person_id AS merge_id,
       CASE WHEN a.phone <> '' AND a.phone = b.phone THEN a.phone ELSE '' END::text AS phone,
       CASE WHEN a.email <> '' AND a.email = b.email THEN a.email ELSE '' END::text AS email
FROM identity a
JOIN person pa ON pa.id = a.person_id
JOIN identity b ON b.owner_id = a.owner_id AND a.person_id < b.person_id
JOIN person pb ON pb.id = b.person_id
WHERE a.owner_id = $1
  AND ((a.phone <> '' AND a.phone = b.phone)
       OR (a.email <> '' AND a.email = b.email)
       OR lower(pa.name) = lower(pb.name))
  AND NOT EXISTS (SELECT 1 FROM merge_dismissal d
                  WHERE d.person_a = a.person_id AND d.person_b = b.person_id)
ORDER BY (a.phone <> '' AND a.phone = b.phone) OR (a.email <> '' AND a.email = b.email) DESC,
         a.id, b.id;

-- name: DismissMerge :exec
INSERT INTO merge_dismissal (owner_id, person_a, person_b)
VALUES (@owner_id, least(@a::text, @b::text), greatest(@a::text, @b::text))
ON CONFLICT DO NOTHING;

-- name: CreateMerge :exec
INSERT INTO person_merge (id, owner_id, kept_person_id, merged_person_id, identity_ids)
VALUES ($1, $2, $3, $4, $5);

-- name: ListMerges :many
SELECT m.id, m.kept_person_id, k.name AS kept_name, p.name AS merged_name
FROM person_merge m
JOIN person k ON k.id = m.kept_person_id
JOIN person p ON p.id = m.merged_person_id
WHERE m.owner_id = $1 AND m.undone_at IS NULL
ORDER BY m.id DESC;

-- name: LockMerge :one
SELECT * FROM person_merge WHERE owner_id = $1 AND id = $2 AND undone_at IS NULL FOR UPDATE;

-- name: MarkMergeUndone :exec
UPDATE person_merge SET undone_at = now() WHERE owner_id = $1 AND id = $2;

-- name: ListTopics :many
SELECT * FROM topic WHERE owner_id = $1 ORDER BY name;

-- name: GetTopic :one
SELECT * FROM topic WHERE owner_id = $1 AND id = $2;

-- name: CreateTopic :one
INSERT INTO topic (id, owner_id, name) VALUES ($1, $2, $3)
ON CONFLICT (owner_id, name) DO UPDATE SET name = excluded.name
RETURNING *;

-- name: ListTopicRules :many
SELECT * FROM topic_rule WHERE owner_id = $1 AND person_id = $2 ORDER BY network;

-- name: SetTopicRule :exec
INSERT INTO topic_rule (owner_id, person_id, network, topic_id) VALUES ($1, $2, $3, $4)
ON CONFLICT (person_id, network) DO UPDATE SET topic_id = excluded.topic_id;

-- name: DeleteTopicRule :exec
DELETE FROM topic_rule WHERE owner_id = $1 AND person_id = $2 AND network = $3;

-- name: CopyTopicRules :exec
INSERT INTO topic_rule (owner_id, person_id, network, topic_id)
SELECT r.owner_id, @to_person_id, r.network, r.topic_id
FROM topic_rule r WHERE r.owner_id = @owner_id AND r.person_id = @from_person_id
ON CONFLICT (person_id, network) DO NOTHING;

-- name: ResolvePerson :one
-- Follows the merges, so that an old person ID gives the current person.
WITH RECURSIVE chain AS (
    SELECT p.id, p.merged_into FROM person p WHERE p.owner_id = $1 AND p.id = $2
    UNION ALL
    SELECT p.id, p.merged_into FROM chain c JOIN person p ON p.id = c.merged_into
)
SELECT id FROM chain WHERE merged_into IS NULL;
