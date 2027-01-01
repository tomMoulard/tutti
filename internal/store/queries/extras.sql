-- The files, the reactions, and the activity.

-- name: CreateBlob :exec
INSERT INTO blob (id, data) VALUES ($1, $2);

-- name: GetBlob :one
SELECT data FROM blob WHERE id = $1;

-- name: CreateAttachment :exec
INSERT INTO attachment (id, owner_id, message_id, name, media_type, size, voice, duration_ms, blob_id, remote, once, camera_roll, clear, gif)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: GetAttachment :one
SELECT a.*, coalesce(m.team_id, i.person_id, '')::text AS chat_id, coalesce(c.network, '')::text AS network,
       coalesce(c.account_id, '')::text AS account_id
FROM attachment a
LEFT JOIN message m ON m.id = a.message_id
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE a.owner_id = $1 AND a.id = $2 AND m.deleted_at IS NULL;

-- name: ListAttachments :many
SELECT a.*, coalesce(l.secret, '')::text AS secret, l.ends_at AS link_ends_at
FROM attachment a LEFT JOIN file_link l ON l.attachment_id = a.id
WHERE a.owner_id = $1 AND a.message_id = ANY (@message_ids::text[]) ORDER BY a.id;

-- name: ListNewPhotos :many
-- The photos that people sent. A photo that arrived long after its message is a
-- part of the history. A file that opens one time never leaves Tutti.
SELECT a.id, a.name, a.media_type, a.created_at, a.camera_roll, coalesce(m.team_id, i.person_id, '')::text AS chat_id, c.network
FROM message m
JOIN attachment a ON a.message_id = m.id
JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE m.owner_id = @owner_id AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
  AND m.sender_identity_id IS NOT NULL AND m.sent_at > @after::timestamptz
  AND m.deleted_at IS NULL AND NOT a.once
  AND a.media_type = ANY (@media_types::text[]) AND a.created_at < m.sent_at + interval '2 days'
ORDER BY a.id;

-- name: ListUploads :many
-- Files that no message has yet.
SELECT * FROM attachment WHERE owner_id = $1 AND id = ANY (@ids::text[]) AND message_id IS NULL;

-- name: AttachFiles :execrows
UPDATE attachment SET message_id = @message_id::text
WHERE owner_id = @owner_id AND id = ANY (@ids::text[]) AND message_id IS NULL;

-- name: DetachFiles :many
-- The files are uploads again. Their time starts again, because the clean-up
-- removes an upload that waits too long for a message. An old link ends.
WITH links AS (DELETE FROM file_link l USING attachment a WHERE a.id = l.attachment_id AND a.owner_id = $1 AND a.message_id = @message_id::text)
UPDATE attachment f SET message_id = NULL, created_at = now() WHERE f.owner_id = $1 AND f.message_id = @message_id::text RETURNING f.id;

-- name: SetAttachmentBlob :execrows
-- Changes no row when a different request kept the file first.
UPDATE attachment SET blob_id = $2, size = $3 WHERE id = $1 AND blob_id IS NULL;

-- name: SetClear :exec
UPDATE attachment SET clear = @clear::text WHERE owner_id = @owner_id AND id = @id;

-- name: OpenOnce :one
-- Takes a file that opens one time, for a download. It returns no row for a
-- file that is open already, that a different request downloads now, or that
-- Tutti cannot get. The place stays until FinishOnce. Thus a hub that stops
-- during the download loses nothing: after two minutes, which is longer than a
-- download can be, the file is free again.
UPDATE attachment SET opened_at = now()
WHERE owner_id = @owner_id AND id = @id AND once AND remote <> ''
    AND (opened_at IS NULL OR opened_at < now() - interval '2 minutes')
RETURNING remote;

-- name: FinishOnce :exec
-- The download ended, and the user sees the file: forgets its place.
UPDATE attachment SET opened_at = now(), remote = '' WHERE owner_id = @owner_id AND id = @id AND once;

-- name: CloseOnce :exec
-- After a download that failed: the user can try again.
UPDATE attachment SET opened_at = NULL WHERE owner_id = @owner_id AND id = @id AND once AND remote <> '';

-- name: SetTranscript :exec
UPDATE attachment SET transcript = @transcript::text WHERE owner_id = @owner_id AND id = @id;

-- name: DeleteAttachments :exec
DELETE FROM attachment WHERE message_id = @message_id::text;

-- name: DeleteOldUploads :exec
-- A draft keeps its files on the hub while the user writes it, so an upload
-- has one week to get a message. A workflow, a run that waits, and the
-- conversation with the assistant keep their files.
DELETE FROM attachment a WHERE a.message_id IS NULL AND a.workflow_id IS NULL AND a.created_at < now() - interval '7 days'
  AND NOT EXISTS (SELECT 1 FROM workflow_run r WHERE r.file_id = a.id AND r.status IN ('waiting', 'running', 'paused'))
  AND NOT EXISTS (SELECT 1 FROM assistant_message m WHERE m.file_id = a.id);

-- name: DeleteUnusedBlobs :exec
DELETE FROM blob b WHERE NOT EXISTS (SELECT 1 FROM attachment a WHERE a.blob_id = b.id)
  AND NOT EXISTS (SELECT 1 FROM photo p WHERE p.blob_id = b.id);

-- name: AddReaction :execrows
INSERT INTO reaction (id, owner_id, message_id, identity_id, emoji) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT DO NOTHING;

-- name: RemoveReaction :execrows
-- Some networks do not tell which reaction a person removed: every removes
-- all the reactions of this person on the message.
DELETE FROM reaction
WHERE owner_id = $1 AND message_id = $2 AND identity_id IS NOT DISTINCT FROM sqlc.narg('identity_id')::text
  AND (emoji = @emoji OR @every::boolean);

-- name: RemoveOtherReactions :exec
-- Some networks permit one reaction for each person.
DELETE FROM reaction
WHERE owner_id = $1 AND message_id = $2 AND identity_id IS NOT DISTINCT FROM sqlc.narg('identity_id')::text AND emoji <> @emoji;

-- name: ListOwnReactions :many
SELECT emoji FROM reaction WHERE owner_id = $1 AND message_id = $2 AND identity_id IS NULL ORDER BY id;

-- name: GetTopEmoji :many
-- The one emoji that the user reacts with most, or no row.
SELECT emoji FROM reaction WHERE owner_id = $1 AND identity_id IS NULL
GROUP BY emoji ORDER BY count(*) DESC, max(created_at) DESC LIMIT 1;

-- name: ClearUnnamedReactions :exec
DELETE FROM unnamed_reaction WHERE owner_id = $1 AND message_id = $2;

-- name: SetUnnamedReactions :exec
-- people is all the people with this emoji. The ones that the network names are
-- in the table reaction.
INSERT INTO unnamed_reaction (owner_id, message_id, emoji, people)
SELECT @owner_id, @message_id::text, @emoji::text, @people::integer - count(*)
FROM reaction r WHERE r.message_id = @message_id::text AND r.emoji = @emoji::text
HAVING @people::integer > count(*);

-- name: RemoveUnnamedReaction :exec
-- A person without a name removed the reaction, so one less is unknown.
UPDATE unnamed_reaction SET people = people - 1 WHERE owner_id = $1 AND message_id = $2 AND emoji = $3 AND people > 0;

-- name: ListUnnamedReactions :many
SELECT message_id, emoji, people FROM unnamed_reaction
WHERE owner_id = $1 AND message_id = ANY (@message_ids::text[]) AND people > 0
ORDER BY message_id, emoji;

-- name: ListReactions :many
SELECT r.message_id, r.emoji, r.identity_id, coalesce(i.display_name, '')::text AS name, coalesce(i.person_id, '')::text AS person_id
FROM reaction r LEFT JOIN identity i ON i.id = r.identity_id
WHERE r.owner_id = $1 AND r.message_id = ANY (@message_ids::text[])
ORDER BY r.id;

-- name: CreateActivity :exec
INSERT INTO activity (id, owner_id, kind, identity_id, message_id, call_id, emoji, created_at, unread)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOT @is_read::boolean);

-- name: DeleteFailedActivity :exec
DELETE FROM activity WHERE owner_id = $1 AND message_id = @message_id::text AND kind = 'failed';

-- name: DeleteSolvedActivity :exec
-- After a new try. The line stays while a different delivery of the message is
-- failed, because a message of a team can fail on many networks.
DELETE FROM activity a WHERE a.owner_id = $1 AND a.message_id = @message_id::text AND a.kind = 'failed'
  AND NOT EXISTS (SELECT 1 FROM delivery d WHERE d.message_id = a.message_id AND d.status = 'failed');

-- name: DeleteReactionActivity :exec
-- other removes the lines of all the other reactions of this person on the
-- message, and every removes all the lines.
DELETE FROM activity
WHERE owner_id = $1 AND message_id = @message_id::text AND kind = 'reaction' AND identity_id = @identity_id::text
  AND (@every::boolean OR (emoji = @emoji) <> @other::boolean);

-- name: ListActivity :many
SELECT a.id, a.kind, a.emoji, a.unread, a.created_at, coalesce(ip.name, '')::text AS name, coalesce(i.person_id, '')::text AS sender_id,
       -- The same words as in the chat list, because a message can have only a picture.
       coalesce(CASE WHEN m.deleted_at IS NOT NULL THEN 'Deleted message' ELSE nullif(m.body, '') END,
                (SELECT f.name FROM attachment f WHERE f.message_id = m.id ORDER BY f.id LIMIT 1),
                (SELECT 'Live location' FROM live_location l WHERE l.message_id = m.id),
                CASE WHEN m.place IS NOT NULL THEN 'Location' END, m.card ->> 'title', '')::text AS body,
       m.team_id, coalesce(m.thread_id, '')::text AS thread_id,
       (CASE WHEN m.deleted_at IS NULL THEN coalesce(m.subject, '') ELSE '' END)::text AS subject,
       -- Your message in a team is on many networks. A reaction to it has the one of its person.
       coalesce(c.network, k.network, i.network, '')::text AS network,
       coalesce(peer.person_id, ki.person_id, '')::text AS person_id,
       coalesce(ceil(extract(epoch FROM k.ended_at - k.started_at)), 0)::integer AS rang_seconds,
       coalesce(t.name, pp.name, ip.name, '')::text AS title
FROM activity a
LEFT JOIN identity i ON i.id = a.identity_id
LEFT JOIN person ip ON ip.id = i.person_id
LEFT JOIN message m ON m.id = a.message_id
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN person pp ON pp.id = peer.person_id
LEFT JOIN team t ON t.id = m.team_id
LEFT JOIN call k ON k.id = a.call_id
LEFT JOIN identity ki ON ki.id = k.identity_id
WHERE a.owner_id = @owner_id
  AND (cardinality(@kinds::text[]) = 0 OR a.kind = ANY (@kinds::text[]))
  AND (a.unread OR NOT @only_unread::boolean)
  AND (cardinality(@networks::text[]) = 0 OR coalesce(c.network, k.network, i.network, '') = ANY (@networks::text[]))
  AND (@words::text = '' OR strpos(lower(concat_ws(E'\n', m.body, ip.name, coalesce(t.name, pp.name))), lower(@words)) > 0)
  AND NOT coalesce(m.team_id, peer.person_id, ki.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, k.account_id, '') = ANY (@closed::text[])
  AND NOT a.kind = ANY (@without::text[]) AND NOT coalesce(m.removed, false)
ORDER BY a.created_at DESC, a.id DESC LIMIT 100;

-- name: CountUnreadActivity :one
SELECT count(*)::integer AS unread, (count(*) FILTER (WHERE NOT a.seen))::integer AS unseen FROM activity a
LEFT JOIN message m ON m.id = a.message_id
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN call k ON k.id = a.call_id
LEFT JOIN identity ki ON ki.id = k.identity_id
WHERE a.owner_id = @owner_id AND a.unread
  AND NOT coalesce(m.team_id, peer.person_id, ki.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, k.account_id, '') = ANY (@closed::text[])
  AND NOT a.kind = ANY (@without::text[]) AND NOT coalesce(m.removed, false);

-- name: CountUnansweredActivity :one
-- The lines that wait for the owner. An answer in the chat ends a line about a
-- message, and a line about something else ends when the owner read it. After a
-- week, the owner does not want to answer.
SELECT count(*)::integer FROM activity a
LEFT JOIN message m ON m.id = a.message_id
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN call k ON k.id = a.call_id
LEFT JOIN identity ki ON ki.id = k.identity_id
WHERE a.owner_id = @owner_id AND a.created_at > now() - interval '7 days'
  AND NOT coalesce(m.team_id, peer.person_id, ki.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, k.account_id, '') = ANY (@closed::text[])
  AND NOT a.kind = ANY (@without::text[]) AND NOT coalesce(m.removed, false)
  AND CASE WHEN a.kind IN ('message', 'mention', 'thread') THEN NOT EXISTS (
        SELECT 1 FROM message mine
        LEFT JOIN conversation mc ON mc.id = mine.conversation_id
        LEFT JOIN identity mp ON mp.id = mc.identity_id
        WHERE mine.owner_id = @owner_id AND mine.sent_at > m.sent_at
          AND mine.sender_identity_id IS NULL AND mine.scheduled_at IS NULL
          AND (mine.team_id = m.team_id OR (mine.team_id IS NULL AND m.team_id IS NULL AND mp.person_id = peer.person_id)))
      ELSE a.unread END;

-- name: MarkActivitySeen :exec
-- The lines of a closed account stay new.
UPDATE activity a SET seen = true WHERE a.owner_id = @owner_id AND NOT a.seen
  AND NOT EXISTS (SELECT 1 FROM call k WHERE k.id = a.call_id AND k.account_id = ANY (@closed::text[]))
  AND NOT EXISTS (SELECT 1 FROM message m LEFT JOIN conversation c ON c.id = m.conversation_id
                  WHERE m.id = a.message_id AND (m.team_id = ANY (@closed_teams::text[]) OR c.account_id = ANY (@closed::text[])));

-- name: AddSilentMessage :exec
INSERT INTO silent_message (owner_id, message_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListSilentMessages :many
SELECT s.message_id, (m.unread AND m.deleted_at IS NULL)::boolean AS is_new, c.network, c.account_id, coalesce(m.team_id, '')::text AS team_id,
       coalesce(peer.person_id, '')::text AS person_id, coalesce(t.name, pp.name, '')::text AS title
FROM silent_message s
JOIN message m ON m.id = s.message_id
JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN person pp ON pp.id = peer.person_id
LEFT JOIN team t ON t.id = m.team_id
WHERE s.owner_id = $1
ORDER BY m.sent_at, m.id;

-- name: DeleteSilentMessages :exec
DELETE FROM silent_message WHERE owner_id = $1 AND message_id = ANY (@message_ids::text[]);

-- name: MarkActivityRead :exec
-- The lines of a closed account do not change.
UPDATE activity a SET unread = @unread
WHERE a.owner_id = @owner_id AND a.unread <> @unread AND (cardinality(@ids::text[]) = 0 OR a.id = ANY (@ids::text[]))
  AND NOT EXISTS (SELECT 1 FROM call k WHERE k.id = a.call_id AND k.account_id = ANY (@closed::text[]))
  AND NOT EXISTS (SELECT 1 FROM message m LEFT JOIN conversation c ON c.id = m.conversation_id
                  WHERE m.id = a.message_id AND (m.team_id = ANY (@closed_teams::text[]) OR c.account_id = ANY (@closed::text[])));

-- name: MarkMessageActivityRead :exec
UPDATE activity SET unread = false
WHERE owner_id = $1 AND unread AND kind <> 'failed' AND message_id = ANY (@message_ids::text[]);

-- name: MarkChatActivityRead :exec
-- The reactions and the calls of a chat are visible when the user opens it. The
-- query starts from the few new lines, and reads the message or the call of
-- each one.
UPDATE activity a SET unread = false
WHERE a.id IN (
    SELECT u.id FROM activity u
    LEFT JOIN message m ON m.id = u.message_id
    LEFT JOIN conversation c ON c.id = m.conversation_id
    LEFT JOIN identity i ON i.id = c.identity_id
    LEFT JOIN call k ON k.id = u.call_id
    LEFT JOIN identity ki ON ki.id = k.identity_id
    WHERE u.owner_id = @owner_id AND u.unread AND u.kind IN ('reaction', 'call')
      AND (m.team_id = ANY (@team_ids::text[])
           OR (m.id IS NOT NULL AND m.team_id IS NULL AND i.person_id = ANY (@person_ids::text[]) AND NOT c.account_id = ANY (@closed::text[]))
           OR (ki.person_id = ANY (@person_ids::text[]) AND NOT coalesce(k.account_id, '') = ANY (@closed::text[]))));

-- name: GetLinkPreview :one
-- An old page is loaded again.
SELECT * FROM link_preview WHERE url = $1 AND created_at > now() - CASE WHEN title = '' THEN interval '1 day' ELSE interval '30 days' END;

-- name: SaveLinkPreview :exec
INSERT INTO link_preview (url, title, description, image, image_type) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (url) DO UPDATE SET title = excluded.title, description = excluded.description,
    image = excluded.image, image_type = excluded.image_type, created_at = now();

-- name: SetReminder :exec
UPDATE message SET remind_at = sqlc.narg('at')::timestamptz WHERE owner_id = @owner_id AND id = @id;

-- name: EndReminder :execrows
-- A reminder that the user changed has a different time, and its own job.
UPDATE message SET remind_at = NULL WHERE owner_id = $1 AND id = $2 AND remind_at = @at::timestamptz;

-- name: ListExportMessages :many
SELECT m.id, coalesce(m.team_id, i.person_id, '')::text AS chat_id, coalesce(i.person_id, '')::text AS person_id
FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE m.owner_id = @owner_id AND m.id > @after_id AND NOT coalesce(m.team_id, i.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
ORDER BY m.id LIMIT 500;

-- name: SaveTranslation :exec
INSERT INTO message_translation (message_id, owner_id, languages, source, body, source_language)
VALUES ($1, $2, $3, md5(@original::text), $4, $5)
ON CONFLICT (message_id, languages) DO UPDATE SET source = excluded.source, body = excluded.body, source_language = excluded.source_language;

-- name: ListTranslations :many
-- A message without a translation has one row with empty languages.
SELECT m.id AS message_id, coalesce(m.team_id, i.person_id, '')::text AS chat_id,
       coalesce(t.languages, '')::text AS languages, coalesce(t.body, '')::text AS body, coalesce(t.source_language, '')::text AS source_language
FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
LEFT JOIN message_translation t ON t.message_id = m.id AND t.source = md5(m.body)
WHERE m.owner_id = $1 AND m.id = ANY (@message_ids::text[]);
