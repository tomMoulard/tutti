-- name: ListSpaces :many
SELECT * FROM space WHERE owner_id = $1 ORDER BY id;

-- name: GetSpace :one
SELECT * FROM space WHERE owner_id = $1 AND id = $2;

-- name: SaveSpace :one
INSERT INTO space (id, owner_id, name, accounts, ask_passkey, weekdays, start_minute, end_minute, switches)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (id) DO UPDATE SET name = excluded.name, accounts = excluded.accounts, ask_passkey = excluded.ask_passkey,
    weekdays = excluded.weekdays, start_minute = excluded.start_minute, end_minute = excluded.end_minute, switches = excluded.switches
WHERE space.owner_id = excluded.owner_id
RETURNING *;

-- name: StopSpaceWorkflows :exec
UPDATE workflow SET enabled = false, next_run_at = NULL WHERE owner_id = $1 AND space_id = $2;

-- name: DeleteSpace :execrows
DELETE FROM space WHERE owner_id = $1 AND id = $2;

-- name: SetOpenSpace :exec
UPDATE settings SET open_space_id = sqlc.narg('space_id'), space_stays = @stays, space_since = now(), space_left_id = NULL
WHERE owner_id = @owner_id;

-- name: SwitchSpace :exec
-- It does nothing when the user opened a space in the meantime.
UPDATE settings SET open_space_id = @to_id::text, space_since = @at, space_left_id = open_space_id
WHERE owner_id = @owner_id AND open_space_id = @from_id::text AND space_since = @since AND NOT space_stays;

-- name: RestartSpaceHours :exec
-- New hours count from now, and not for the times that are over.
UPDATE settings SET space_since = now(), space_left_id = NULL WHERE owner_id = $1;

-- name: ListConversationAccounts :many
SELECT DISTINCT account_id FROM conversation WHERE owner_id = $1 AND id = ANY (@ids::text[]) ORDER BY account_id;

-- name: ListMessageAccounts :many
-- The accounts that have a message. A message that the owner wrote in a team
-- has them only in its deliveries.
SELECT DISTINCT c.account_id FROM conversation c
WHERE c.owner_id = @owner_id AND (
    EXISTS (SELECT 1 FROM message m WHERE m.id = @message_id AND m.conversation_id = c.id)
    OR EXISTS (SELECT 1 FROM delivery d WHERE d.message_id = @message_id AND d.conversation_id = c.id))
ORDER BY c.account_id;

-- name: ListOwnAccounts :many
-- The accounts of these IDs that belong to the owner.
SELECT id FROM account WHERE owner_id = $1 AND id = ANY (@ids::text[]);

-- name: ListOpenAccounts :many
SELECT id FROM account WHERE owner_id = @owner_id AND NOT id = ANY (@closed::text[]) ORDER BY id;

-- name: ListClosedAccounts :many
-- The accounts that a view does not show: the ones that are not in its space,
-- and without an unlock the ones that are only in spaces with the passkey. An
-- empty space_id is the view of all the accounts.
SELECT a.id FROM account a
WHERE a.owner_id = @owner_id AND (
    (@space_id::text <> '' AND NOT EXISTS (SELECT 1 FROM space s WHERE s.id = @space_id::text AND a.id = ANY (s.accounts)))
    OR (NOT @unlocked::boolean AND coalesce((
        SELECT bool_and(s.ask_passkey) FROM space s WHERE s.owner_id = @owner_id AND a.id = ANY (s.accounts)), false)));

-- name: ListChatAccounts :many
-- The accounts that have a direct chat with a person on a network.
SELECT DISTINCT c.account_id
FROM identity i JOIN conversation c ON c.identity_id = i.id
WHERE i.owner_id = @owner_id AND i.person_id = @person_id AND c.network = @network
  AND NOT c.account_id = ANY (@closed::text[])
ORDER BY c.account_id;

-- name: ListClosedTeams :many
-- A team with one closed account is closed, because each message to it also
-- leaves from this account. The messages tell the account of a team that the
-- owner left.
SELECT t.id FROM team t
WHERE t.owner_id = @owner_id AND CASE
    WHEN EXISTS (SELECT 1 FROM team_leg l WHERE l.team_id = t.id)
    THEN EXISTS (SELECT 1 FROM team_leg l JOIN conversation c ON c.id = l.conversation_id
                 WHERE l.team_id = t.id AND c.account_id = ANY (@closed::text[]))
    ELSE EXISTS (SELECT 1 FROM message m JOIN conversation c ON c.id = m.conversation_id
                 WHERE m.team_id = t.id AND c.account_id = ANY (@closed::text[]))
    END;

-- name: ListClosedIdentities :many
-- The addresses that belong to the closed accounts. The chat or the team of an
-- address tells its accounts. A new address belongs to each account of its
-- network. An empty person_id means all the persons.
WITH known AS (
    SELECT c.identity_id, c.account_id FROM conversation c WHERE c.owner_id = @owner_id AND c.identity_id IS NOT NULL
    UNION ALL
    SELECT tm.identity_id, c.account_id
    FROM team_member tm
    JOIN identity mi ON mi.id = tm.identity_id
    JOIN team_leg l ON l.team_id = tm.team_id
    JOIN conversation c ON c.id = l.conversation_id AND c.network = mi.network
    WHERE tm.owner_id = @owner_id
), places AS (
    SELECT k.identity_id, bool_or(NOT k.account_id = ANY (@closed::text[])) AS is_open FROM known k GROUP BY k.identity_id
)
SELECT i.id FROM identity i LEFT JOIN places p ON p.identity_id = i.id
WHERE i.owner_id = @owner_id AND (@person_id::text = '' OR i.person_id = @person_id::text)
  AND NOT coalesce(p.is_open, EXISTS (
      SELECT 1 FROM account a WHERE a.owner_id = @owner_id AND a.network = i.network AND NOT a.id = ANY (@closed::text[])));

-- name: ListElsewhere :many
-- The networks where a closed space has a chat with a person. It does not tell
-- about a space with the passkey.
SELECT DISTINCT ON (c.network) c.network, s.id AS space_id, s.name AS space_name
FROM identity i
JOIN conversation c ON c.identity_id = i.id
JOIN space s ON s.owner_id = i.owner_id AND c.account_id = ANY (s.accounts) AND NOT s.ask_passkey
WHERE i.owner_id = @owner_id AND i.person_id = @person_id AND c.account_id = ANY (@closed::text[])
  AND EXISTS (SELECT 1 FROM message m WHERE m.conversation_id = c.id AND m.team_id IS NULL)
ORDER BY c.network, s.id;

-- name: CountClosedUnread :many
-- The new messages of the closed accounts, without the ones of some chats.
SELECT c.account_id, count(*)::integer AS unread
FROM message m
JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE m.owner_id = @owner_id AND m.unread AND c.account_id = ANY (@closed::text[])
  AND NOT coalesce(m.team_id, i.person_id) = ANY (@without::text[])
GROUP BY c.account_id;

-- name: CountClosedFailed :many
-- The messages that did not leave from the closed accounts, see ListFailedChats.
SELECT c.account_id, c.network, count(DISTINCT m.id)::integer AS messages
FROM delivery d
JOIN message m ON m.id = d.message_id
JOIN conversation c ON c.id = d.conversation_id
WHERE d.owner_id = @owner_id AND d.status = 'failed' AND m.deleted_at IS NULL AND c.account_id = ANY (@closed::text[])
  AND NOT EXISTS (
      SELECT 1 FROM delivery later JOIN message n ON n.id = later.message_id
      WHERE later.conversation_id = d.conversation_id AND later.status = 'sent' AND n.sent_at > m.sent_at)
GROUP BY c.account_id, c.network
ORDER BY c.account_id;

-- name: ListSpaceChats :many
SELECT * FROM space_chat WHERE owner_id = $1 AND space_id = $2;

-- name: PinSpaceChat :exec
INSERT INTO space_chat (owner_id, space_id, chat_id, pinned) VALUES ($1, $2, $3, $4)
ON CONFLICT (space_id, chat_id) DO UPDATE SET pinned = excluded.pinned;

-- name: SetSpaceChatSection :exec
INSERT INTO space_chat (owner_id, space_id, chat_id, section_by_hand, section_id) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (space_id, chat_id) DO UPDATE
SET section_by_hand = excluded.section_by_hand, section_id = excluded.section_id;

-- name: OrderSpacePinned :exec
UPDATE space SET pinned_position = $3 WHERE owner_id = $1 AND id = $2;

-- name: ListChatNetworks :many
-- The networks of a chat, with the spaces of its accounts. The name is empty for
-- an account in no space.
SELECT DISTINCT c.network, coalesce(s.name, '')::text AS space_name FROM conversation c
LEFT JOIN space s ON s.owner_id = c.owner_id AND c.account_id = ANY (s.accounts)
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN team_leg l ON l.conversation_id = c.id
WHERE c.owner_id = @owner_id AND (peer.person_id = ANY (@chats::text[]) OR l.team_id = ANY (@chats::text[]))
  AND NOT c.account_id = ANY (@closed::text[])
ORDER BY space_name, c.network;
