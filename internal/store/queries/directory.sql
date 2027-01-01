-- name: UpsertAccount :one
INSERT INTO account (id, owner_id, network, address, imported_days) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (owner_id, network, address) DO UPDATE SET network = excluded.network
RETURNING *;

-- name: NameAccount :exec
-- An account from before the addresses gets its address.
UPDATE account a SET address = @address
WHERE a.owner_id = @owner_id AND a.network = @network AND a.address = ''
  AND NOT EXISTS (SELECT 1 FROM account o WHERE o.owner_id = @owner_id AND o.network = @network AND o.address = @address);

-- name: SetAccountLogin :exec
UPDATE account SET login = sqlc.narg('login') WHERE owner_id = @owner_id AND id = @id;

-- name: ForgetLogins :exec
-- An empty id means each account of the network.
UPDATE account SET login = NULL
WHERE owner_id = @owner_id AND network = @network AND (@id::text = '' OR id = @id::text);

-- name: ReplaceAccountLogin :exec
-- It never adds a login that the owner deleted.
UPDATE account SET login = @login
WHERE owner_id = @owner_id AND network = @network AND address = @address AND login IS NOT NULL;

-- name: ListAccountLogins :many
SELECT * FROM account WHERE owner_id = $1 AND login IS NOT NULL ORDER BY id;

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
INSERT INTO identity (id, owner_id, person_id, network, address, display_name, phone, email, blocked)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: FindIdentity :one
SELECT * FROM identity WHERE owner_id = $1 AND network = $2 AND address = $3;

-- name: HasIdentity :one
SELECT EXISTS (SELECT 1 FROM identity WHERE owner_id = $1 AND network = $2 AND address = $3);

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
-- latest message wins. An address that is not empty selects one of them. without
-- has the addresses that the open space does not show.
SELECT i.* FROM identity i
WHERE i.owner_id = @owner_id AND i.person_id = @person_id AND i.network = @network
  AND (@address::text = '' OR i.address = @address)
  AND NOT i.id = ANY (@without::text[])
ORDER BY (SELECT max(m.sent_at) FROM conversation c JOIN message m ON m.conversation_id = c.id
          WHERE c.identity_id = i.id) DESC NULLS LAST, i.id
LIMIT 1;

-- name: ListPersonAccounts :many
-- The account that the latest message with a person used, on each network. Each
-- conversation gives its latest message with the index. A text of the connector
-- counts too, because it can be the only one in a chat that exists.
SELECT DISTINCT ON (c.network) c.network, c.account_id
FROM identity i
JOIN conversation c ON c.identity_id = i.id
JOIN LATERAL (
    SELECT m.sent_at, m.id FROM message m
    WHERE m.conversation_id = c.id AND m.owner_id = @owner_id AND m.scheduled_at IS NULL
    ORDER BY m.sent_at DESC, m.id DESC LIMIT 1
) l ON true
WHERE i.owner_id = @owner_id AND i.person_id = @person_id AND c.account_id = ANY (@accounts::text[])
ORDER BY c.network, l.sent_at DESC, l.id DESC;

-- name: MoveIdentity :execrows
UPDATE identity SET person_id = @to_person_id
WHERE owner_id = @owner_id AND id = @id AND person_id = @from_person_id;

-- name: MoveIdentities :many
UPDATE identity SET person_id = @to_person_id
WHERE owner_id = @owner_id AND person_id = @from_person_id
RETURNING id;

-- name: MoveIdentitiesByID :exec
UPDATE identity SET person_id = @to_person_id
WHERE owner_id = @owner_id AND id = ANY (@ids::text[]);

-- name: ListMergeCandidates :many
-- An equal name is a weak reason, so the reasons with a phone or an email come
-- first. Each reason is a join on an equal value, so the work does not grow with
-- the square of the number of identities. no_names are the texts that many
-- persons have in place of a name.
SELECT x.keep_id, x.merge_id, x.phone, x.email, pa.name
FROM (
    SELECT a.person_id AS keep_id, b.person_id AS merge_id, a.phone, ''::text AS email, a.id AS a_id, b.id AS b_id
    FROM identity a
    JOIN identity b ON b.owner_id = a.owner_id AND b.phone = a.phone AND a.person_id < b.person_id
    WHERE a.owner_id = @owner_id AND a.phone <> ''
    UNION ALL
    SELECT a.person_id, b.person_id, ''::text, a.email, a.id, b.id
    FROM identity a
    JOIN identity b ON b.owner_id = a.owner_id AND b.email = a.email AND a.person_id < b.person_id
    WHERE a.owner_id = @owner_id AND a.email <> ''
    UNION ALL
    SELECT a.person_id, b.person_id, ''::text, ''::text, a.id, b.id
    FROM person one
    JOIN person two ON two.owner_id = one.owner_id AND lower(two.name) = lower(one.name) AND one.id < two.id
    JOIN identity a ON a.person_id = one.id
    JOIN identity b ON b.person_id = two.id
    WHERE one.owner_id = @owner_id AND NOT one.name = ANY (@no_names::text[])
) x
JOIN person pa ON pa.id = x.keep_id
WHERE NOT EXISTS (SELECT 1 FROM merge_dismissal d
                  WHERE d.person_a = x.keep_id AND d.person_b = x.merge_id)
ORDER BY (x.phone <> '' OR x.email <> '') DESC, x.a_id, x.b_id, x.phone = '';

-- name: ListPersonIDs :many
SELECT id FROM person WHERE owner_id = $1 AND merged_into IS NULL ORDER BY id;

-- name: ListFirstMessages :many
-- What persons wrote in their direct chats, the oldest first. The limit is for
-- each address, so a person with many messages does not hide a new one.
SELECT i.person_id, f.body
FROM identity i
CROSS JOIN LATERAL (
    SELECT m.id, m.body, m.sent_at
    FROM conversation c JOIN message m ON m.conversation_id = c.id
    WHERE c.identity_id = i.id AND m.sender_identity_id = i.id AND m.team_id IS NULL AND length(m.body) BETWEEN 1 AND 500
      AND NOT c.account_id = ANY (@closed::text[])
    ORDER BY m.sent_at, m.id LIMIT 20
) f
WHERE i.owner_id = @owner_id AND i.person_id = ANY (@person_ids::text[])
ORDER BY f.sent_at, f.id;

-- name: ListDismissals :many
SELECT person_a, person_b FROM merge_dismissal WHERE owner_id = $1;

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

-- name: ListMergesInto :many
SELECT id, merged_person_id, identity_ids FROM person_merge
WHERE owner_id = $1 AND kept_person_id = $2 AND undone_at IS NULL ORDER BY id DESC;

-- name: ForgetMergedIdentity :exec
-- An undo does not move an identity that the owner split from the person.
UPDATE person_merge
SET identity_ids = array_remove(identity_ids, @identity_id::text),
    undone_at = CASE WHEN identity_ids = ARRAY[@identity_id::text] THEN now() ELSE undone_at END
WHERE owner_id = @owner_id AND undone_at IS NULL AND @identity_id::text = ANY (identity_ids);

-- name: LockMerge :one
SELECT * FROM person_merge WHERE owner_id = $1 AND id = $2 AND undone_at IS NULL FOR UPDATE;

-- name: MarkMergeUndone :exec
UPDATE person_merge SET undone_at = now() WHERE owner_id = $1 AND id = $2;

-- name: ListTopics :many
-- The topics for all the chats. A topic of one person is only in its chat.
SELECT * FROM topic WHERE owner_id = $1 AND person_id IS NULL ORDER BY name;

-- name: ListPersonTopics :many
-- The topics that the chat of a person uses, by a message or by a rule. The
-- rule of a network does not count when only the closed accounts have its chat.
SELECT t.* FROM topic t WHERE t.owner_id = @owner_id AND t.id IN (
    SELECT r.topic_id FROM topic_rule r WHERE r.person_id = @person_id AND coalesce((
        SELECT NOT bool_and(c.account_id = ANY (@closed::text[]))
        FROM identity i JOIN conversation c ON c.identity_id = i.id
        WHERE i.person_id = r.person_id AND c.network = r.network
    ), true)
    UNION
    SELECT m.topic_id FROM identity peer
    JOIN conversation c ON c.identity_id = peer.id
    JOIN message m ON m.conversation_id = c.id AND m.topic_id IS NOT NULL
    WHERE peer.person_id = @person_id AND NOT c.account_id = ANY (@closed::text[]) AND m.deleted_at IS NULL AND NOT m.removed
      AND (m.topic_is_manual OR NOT EXISTS (SELECT 1 FROM topic_rule r WHERE r.person_id = peer.person_id AND r.network = c.network))
)
ORDER BY t.name, t.id;

-- name: GetTopic :one
SELECT * FROM topic WHERE owner_id = $1 AND id = $2;

-- name: CreateTopic :one
INSERT INTO topic (id, owner_id, name, person_id) VALUES ($1, $2, $3, $4)
ON CONFLICT (owner_id, (coalesce(person_id, '')), name) DO UPDATE SET name = excluded.name
RETURNING *;

-- name: ListTopicsWithName :many
-- The different topics of the same chat, or of all the chats, that have the name.
SELECT * FROM topic WHERE owner_id = @owner_id AND id <> @id AND lower(name) = lower(@name)
  AND (person_id IS NULL OR person_id = sqlc.narg('person_id'));

-- name: ReplaceTopic :exec
-- All that has the old topic gets the new one, and the old one goes away.
WITH moved AS (
    UPDATE message SET topic_id = @to_topic_id::text WHERE message.owner_id = @owner_id AND topic_id = @from_topic_id::text
), ruled AS (
    UPDATE topic_rule SET topic_id = @to_topic_id::text WHERE topic_rule.owner_id = @owner_id AND topic_id = @from_topic_id::text
)
DELETE FROM topic WHERE topic.owner_id = @owner_id AND id = @from_topic_id::text;

-- name: RenameTopic :exec
UPDATE topic SET name = @name WHERE owner_id = @owner_id AND id = @id;

-- name: DeleteUnusedTopic :exec
-- A topic for all the chats stays.
DELETE FROM topic t WHERE t.owner_id = $1 AND t.id = $2 AND t.person_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM message m WHERE m.topic_id = t.id)
  AND NOT EXISTS (SELECT 1 FROM topic_rule r WHERE r.topic_id = t.id);

-- name: ListTopicRules :many
SELECT * FROM topic_rule WHERE owner_id = $1 AND person_id = $2 ORDER BY network;

-- name: SetTopicRule :exec
INSERT INTO topic_rule (owner_id, person_id, network, topic_id) VALUES ($1, $2, $3, $4)
ON CONFLICT (person_id, network) DO UPDATE SET topic_id = excluded.topic_id;

-- name: DeleteTopicRule :exec
DELETE FROM topic_rule WHERE owner_id = $1 AND person_id = $2 AND network = $3;

-- name: MoveTopicRules :exec
UPDATE topic_rule SET topic_id = @to_topic_id WHERE owner_id = @owner_id AND person_id = @person_id AND topic_id = @from_topic_id;

-- name: DeleteTopicRules :exec
DELETE FROM topic_rule WHERE owner_id = $1 AND person_id = $2 AND topic_id = $3;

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

-- name: FindPersonByAddress :one
-- The person who has this number or this email address on any network. One of
-- the two can be empty.
SELECT person_id FROM identity
WHERE owner_id = @owner_id AND ((phone <> '' AND phone = @phone) OR (email <> '' AND email = @email))
ORDER BY id LIMIT 1;

-- name: NameIdentity :exec
-- The network tells the name of a person who had only a number until now. A
-- name from another place stays.
WITH named AS (
    UPDATE identity i SET display_name = @name WHERE i.owner_id = @owner_id AND i.id = @id RETURNING i.person_id
)
UPDATE person p SET name = @name FROM named
WHERE p.owner_id = @owner_id AND p.id = named.person_id AND p.name = @old;
