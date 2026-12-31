-- name: ListPhotoSources :many
-- The photos of the persons, from the networks and from the address books. An
-- address book has an empty network, and its first contact comes first.
SELECT i.person_id, i.id AS source, i.network, p.blob_id::text AS photo_id
FROM photo p JOIN identity i ON i.id = p.identity_id
WHERE p.owner_id = @owner_id AND p.blob_id IS NOT NULL AND (@person_id::text = '' OR i.person_id = @person_id::text)
UNION
SELECT i.person_id, 'contacts' AS source, '' AS network,
       (array_agg(p.blob_id ORDER BY p.contact_id))[1]::text AS photo_id
FROM photo p
JOIN contact_point cp ON cp.contact_id = p.contact_id
JOIN (SELECT a.person_id, a.phone AS value FROM identity a WHERE a.owner_id = @owner_id
      UNION SELECT b.person_id, b.email FROM identity b WHERE b.owner_id = @owner_id) i ON i.value = cp.value
WHERE p.owner_id = @owner_id AND p.blob_id IS NOT NULL AND (@person_id::text = '' OR i.person_id = @person_id::text)
GROUP BY i.person_id;

-- name: ListPhotoChoices :many
-- A merged person keeps its choice for an undo, but does not show it.
SELECT p.id AS person_id, coalesce(f.blob_id, '')::text AS photo_id, f.follows
FROM photo f JOIN person p ON p.id = f.person_id
WHERE f.owner_id = @owner_id AND p.merged_into IS NULL AND (@person_id::text = '' OR p.id = @person_id::text);

-- name: ListDirectPersons :many
-- The persons with a direct chat. A conversation that only carries a team is not one.
SELECT DISTINCT i.person_id
FROM conversation c JOIN identity i ON i.id = c.identity_id
WHERE c.owner_id = $1
  AND (NOT EXISTS (SELECT 1 FROM team_leg l WHERE l.conversation_id = c.id)
       OR EXISTS (SELECT 1 FROM message m WHERE m.conversation_id = c.id AND m.team_id IS NULL));

-- name: ListTeamPhotos :many
SELECT l.team_id, p.blob_id::text AS photo_id
FROM photo p JOIN team_leg l ON l.conversation_id = p.conversation_id
WHERE p.owner_id = $1 AND p.blob_id IS NOT NULL
ORDER BY p.conversation_id;

-- name: GetPhotos :many
-- Each row has the chats of one owner of the photo. It is an empty text for an
-- address of a contact without a chat.
SELECT p.blob_id::text AS photo_id,
       array_agg(coalesce(p.person_id, i.person_id, l.team_id, x.person_id, ''))::text[] AS chat_ids
FROM photo p
LEFT JOIN person o ON o.id = p.person_id
LEFT JOIN identity i ON i.id = p.identity_id
LEFT JOIN team_leg l ON l.conversation_id = p.conversation_id
LEFT JOIN contact_point cp ON cp.contact_id = p.contact_id
LEFT JOIN (SELECT a.person_id, a.phone AS value FROM identity a WHERE a.owner_id = @owner_id
           UNION SELECT b.person_id, b.email FROM identity b WHERE b.owner_id = @owner_id) x ON x.value = cp.value
WHERE p.owner_id = @owner_id AND p.blob_id = ANY (@photos::text[]) AND o.merged_into IS NULL
GROUP BY p.blob_id, p.identity_id, p.conversation_id, p.contact_id, p.person_id, l.team_id;

-- name: ListOldPhotos :many
-- The persons and the groups of these accounts that the hub did not look at
-- since a time. The persons with a direct chat and the groups come first, and
-- then the members of the groups: a large group does not delay the photo of
-- each other chat. In each part, the latest chats come first.
WITH place AS (
    SELECT c.account_id, c.id AS chat, i.id AS identity_id, '' AS conversation_id, i.address AS target, false AS member
    FROM conversation c JOIN identity i ON i.id = c.identity_id
    WHERE c.owner_id = @owner_id AND c.account_id = ANY (@accounts::text[])
    UNION ALL
    SELECT c.account_id, c.id, i.id, '', i.address, true
    FROM conversation c
    JOIN team_leg l ON l.conversation_id = c.id
    JOIN team_member m ON m.team_id = l.team_id
    JOIN identity i ON i.id = m.identity_id AND i.network = c.network
    WHERE c.owner_id = @owner_id AND c.account_id = ANY (@accounts::text[]) AND c.identity_id IS NULL
    UNION ALL
    SELECT c.account_id, c.id, '', c.id, c.external_id, false
    FROM conversation c
    WHERE c.owner_id = @owner_id AND c.account_id = ANY (@accounts::text[]) AND c.identity_id IS NULL
), latest AS (
    SELECT DISTINCT ON (p.identity_id, p.conversation_id) p.*, m.sent_at
    FROM place p
    LEFT JOIN LATERAL (
        SELECT sent_at FROM message WHERE conversation_id = p.chat ORDER BY sent_at DESC, id DESC LIMIT 1
    ) m ON true
    ORDER BY p.identity_id, p.conversation_id, p.member, m.sent_at DESC NULLS LAST
)
SELECT x.account_id, x.identity_id::text AS identity_id, x.conversation_id::text AS conversation_id, x.target,
       coalesce(ph.version, '')::text AS version, coalesce(ph.blob_id, '')::text AS photo_id
FROM latest x
LEFT JOIN photo ph ON ph.identity_id = x.identity_id OR ph.conversation_id = x.conversation_id
WHERE ph.checked_at IS NULL OR ph.checked_at < @before::timestamptz
ORDER BY x.member, x.sent_at DESC NULLS LAST, x.identity_id, x.conversation_id
LIMIT @most;

-- name: SaveIdentityPhoto :exec
INSERT INTO photo (owner_id, identity_id, blob_id, version, checked_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (identity_id) DO UPDATE SET blob_id = excluded.blob_id, version = excluded.version, checked_at = excluded.checked_at;

-- name: SaveGroupPhoto :exec
INSERT INTO photo (owner_id, conversation_id, blob_id, version, checked_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (conversation_id) DO UPDATE SET blob_id = excluded.blob_id, version = excluded.version, checked_at = excluded.checked_at;

-- name: SavePhotoChoice :exec
INSERT INTO photo (owner_id, person_id, blob_id, follows) VALUES ($1, $2, $3, $4)
ON CONFLICT (person_id) DO UPDATE SET blob_id = excluded.blob_id, follows = excluded.follows;

-- name: ListContactPhotos :many
-- Without a source, the photos of all the address books.
SELECT p.contact_id::text AS contact_id, coalesce(p.blob_id, '')::text AS photo_id, p.version
FROM photo p JOIN contact c ON c.id = p.contact_id
WHERE p.owner_id = @owner_id AND (@source::text = '' OR c.source = @source::text);

-- name: CreateContactPhotos :exec
-- An empty photo is one that the device gives later.
INSERT INTO photo (owner_id, contact_id, blob_id, version)
SELECT @owner_id, unnest(@contacts::text[]), nullif(unnest(@photos::text[]), ''), unnest(@versions::text[]);

-- name: FillContactPhotos :execrows
UPDATE photo SET blob_id = @photo_id::text
WHERE owner_id = @owner_id AND contact_id IS NOT NULL AND blob_id IS NULL AND version = @version;

-- name: ForgetPhotoCheck :exec
-- A network told that a person or a group changed the photo: the hub looks at
-- it again.
UPDATE photo p SET checked_at = 'epoch'
WHERE p.owner_id = @owner_id
  AND (p.identity_id IN (SELECT i.id FROM identity i WHERE i.owner_id = @owner_id AND i.network = @network AND i.address = @address)
       OR p.conversation_id IN (SELECT c.id FROM conversation c WHERE c.owner_id = @owner_id AND c.network = @network AND c.external_id = @address));
