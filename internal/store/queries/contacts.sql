-- name: DeleteContacts :exec
DELETE FROM contact WHERE owner_id = $1;

-- name: CreateContacts :exec
INSERT INTO contact (id, owner_id, name)
SELECT unnest(@ids::text[]), @owner_id, unnest(@names::text[]);

-- name: CreateContactPoints :exec
INSERT INTO contact_point (contact_id, value)
SELECT unnest(@contact_ids::text[]), unnest(@point_values::text[]);

-- name: GetContactInfo :one
SELECT count(*) AS count, coalesce(max(imported_at), 'epoch')::timestamptz AS imported_at
FROM contact WHERE owner_id = $1;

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

-- name: FindContactName :one
SELECT c.name FROM contact c JOIN contact_point p ON p.contact_id = c.id
WHERE c.owner_id = $1 AND p.value = $2 ORDER BY c.id LIMIT 1;
