-- name: DeleteContacts :exec
-- The contacts that the owner made in Tutti stay.
DELETE FROM contact WHERE owner_id = $1 AND source <> 'tutti';

-- name: DeleteContactsOf :exec
-- Without points, all the contacts of the source.
DELETE FROM contact c WHERE c.owner_id = @owner_id AND c.source = @source
  AND (sqlc.narg('points')::text[] IS NULL
       OR EXISTS (SELECT 1 FROM contact_point p WHERE p.contact_id = c.id AND p.value = ANY (sqlc.narg('points')::text[])));

-- name: CreateContacts :exec
INSERT INTO contact (id, owner_id, source, device, name)
SELECT unnest(@ids::text[]), @owner_id, @source, @device, unnest(@names::text[]);

-- name: SaveContact :exec
INSERT INTO contact (id, owner_id, source, name, first_name, last_name, note, person_id)
VALUES (@id, @owner_id, 'tutti', @name, @first_name, @last_name, @note, @person_id)
ON CONFLICT (id) DO UPDATE SET name = excluded.name, first_name = excluded.first_name, last_name = excluded.last_name,
    note = excluded.note, person_id = excluded.person_id
WHERE contact.owner_id = excluded.owner_id;

-- name: DeleteContactPoints :exec
DELETE FROM contact_point p USING contact c WHERE c.id = p.contact_id AND c.owner_id = $1 AND c.id = $2;

-- name: DeleteContact :exec
DELETE FROM contact WHERE owner_id = $1 AND id = $2 AND source = 'tutti';

-- name: ListContacts :many
SELECT c.id, c.source, c.name, c.first_name, c.last_name, c.note, coalesce(c.person_id, '')::text AS person_id, coalesce(f.blob_id, '')::text AS photo_id,
       ARRAY(SELECT p.value FROM contact_point p WHERE p.contact_id = c.id ORDER BY p.value)::text[] AS points
FROM contact c LEFT JOIN photo f ON f.contact_id = c.id
WHERE c.owner_id = $1 ORDER BY lower(c.name), c.id;

-- name: ListPersonPoints :many
-- The phone numbers and the email addresses of the persons.
SELECT i.person_id, i.phone AS value FROM identity i WHERE i.owner_id = $1 AND i.phone <> ''
UNION
SELECT i.person_id, i.email AS value FROM identity i WHERE i.owner_id = $1 AND i.email <> '';

-- name: NameFromContacts :exec
-- A person who has only an address or no name gets the name of the contact.
-- The name that the network gives stays in the identity.
UPDATE person p SET name = f.name
FROM (
    SELECT DISTINCT ON (i.person_id) i.person_id, c.name
    FROM contact c
    JOIN contact_point cp ON cp.contact_id = c.id
    JOIN (SELECT a.person_id, a.phone AS value FROM identity a WHERE a.owner_id = @owner_id
          UNION SELECT b.person_id, b.email AS value FROM identity b WHERE b.owner_id = @owner_id) i ON i.value = cp.value
    WHERE c.owner_id = @owner_id AND c.name <> ''
    ORDER BY i.person_id, (c.source = 'tutti') DESC, c.id
) f
WHERE p.owner_id = @owner_id AND p.id = f.person_id
  AND (p.name ~ '^\+[0-9][^[:alpha:]]*$' OR p.name = ANY (@no_names::text[])
       OR EXISTS (SELECT 1 FROM identity n WHERE n.person_id = p.id AND n.address = p.name));

-- name: RenamePerson :exec
UPDATE person SET name = $3 WHERE owner_id = $1 AND id = $2;

-- name: FindContactPerson :one
-- The person of a contact that the owner made with one of these addresses.
SELECT c.person_id::text AS person_id FROM contact c JOIN contact_point p ON p.contact_id = c.id
WHERE c.owner_id = @owner_id AND c.source = 'tutti' AND c.person_id IS NOT NULL AND p.value = ANY (@points::text[])
ORDER BY c.id LIMIT 1;

-- name: LinkContacts :exec
-- A contact that the owner made gets its person when the first chat starts.
UPDATE contact c SET person_id = @person_id
WHERE c.owner_id = @owner_id AND c.source = 'tutti' AND c.person_id IS NULL
  AND EXISTS (SELECT 1 FROM contact_point p WHERE p.contact_id = c.id AND p.value = ANY (@points::text[]));

-- name: CreateContactPoints :exec
INSERT INTO contact_point (contact_id, value)
SELECT unnest(@contact_ids::text[]), unnest(@point_values::text[]);

-- name: ListImports :many
-- The number of contacts of each source, and its last import. The newest one comes last.
SELECT source, max(device)::text AS device, count(*) AS count, max(imported_at)::timestamptz AS imported_at
FROM contact WHERE owner_id = $1 AND source <> 'tutti'
GROUP BY source ORDER BY max(imported_at);

-- name: ListContactCandidates :many
-- Two persons that have an address in the same contact.
WITH found AS (
    SELECT c.id, c.name, i.person_id FROM contact c
    JOIN contact_point p ON p.contact_id = c.id
    JOIN identity i ON i.owner_id = c.owner_id AND i.phone = p.value
    WHERE c.owner_id = $1
    UNION
    SELECT c.id, c.name, i.person_id FROM contact c
    JOIN contact_point p ON p.contact_id = c.id
    JOIN identity i ON i.owner_id = c.owner_id AND i.email = p.value
    WHERE c.owner_id = $1
)
SELECT a.person_id AS keep_id, b.person_id AS merge_id, a.name
FROM found a JOIN found b ON b.id = a.id AND a.person_id < b.person_id
WHERE NOT EXISTS (SELECT 1 FROM merge_dismissal d
                  WHERE d.person_a = a.person_id AND d.person_b = b.person_id)
ORDER BY a.name, a.id, a.person_id, b.person_id;

-- name: ListContactLinks :many
-- The persons of each contact. With points, only of the contacts that have one
-- of them. An address that one address book has under two names, as the number
-- of a family, links nobody.
WITH own AS (
    SELECT c.id, p.value FROM contact c JOIN contact_point p ON p.contact_id = c.id
    WHERE c.owner_id = @owner_id AND NOT EXISTS (
        SELECT 1 FROM contact_point q JOIN contact o ON o.id = q.contact_id
        WHERE q.value = p.value AND o.owner_id = c.owner_id AND o.source = c.source AND lower(o.name) <> lower(c.name))
)
SELECT own.id AS contact_id, i.person_id FROM own JOIN identity i ON i.owner_id = @owner_id AND i.phone = own.value
WHERE sqlc.narg('points')::text[] IS NULL OR own.id IN (SELECT o.id FROM own o WHERE o.value = ANY (sqlc.narg('points')::text[]))
UNION
SELECT own.id AS contact_id, i.person_id FROM own JOIN identity i ON i.owner_id = @owner_id AND i.email = own.value
WHERE sqlc.narg('points')::text[] IS NULL OR own.id IN (SELECT o.id FROM own o WHERE o.value = ANY (sqlc.narg('points')::text[]))
ORDER BY contact_id, person_id;

-- name: FindContactName :one
-- The names that the owner wrote come first.
SELECT c.name FROM contact c JOIN contact_point p ON p.contact_id = c.id
WHERE c.owner_id = @owner_id AND p.value = ANY (@points::text[]) AND c.name <> ''
ORDER BY (c.source = 'tutti') DESC, c.id LIMIT 1;

-- name: ListMergedPersons :many
SELECT id, merged_into::text AS merged_into FROM person WHERE owner_id = $1 AND merged_into IS NOT NULL;
