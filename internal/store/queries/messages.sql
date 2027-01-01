-- name: UpsertConversation :one
INSERT INTO conversation (id, owner_id, account_id, network, external_id, identity_id)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (account_id, external_id) DO UPDATE SET external_id = excluded.external_id
RETURNING *;

-- name: FindConversation :one
SELECT * FROM conversation WHERE owner_id = $1 AND account_id = $2 AND external_id = $3;

-- name: CreateMessage :one
-- Returns no row when the message exists already.
INSERT INTO message (id, owner_id, conversation_id, team_id, sender_identity_id, external_id,
                     client_id, body, notice, topic_is_manual, topic_id, sent_at, scheduled_at, automated,
                     unread, reply_to_id, thread_id, also_in_chat, forwarded_from, held, subject, only_identity_id, mentions, workflow_name, copied, timer_seconds, expires_at, place,
                     from_quote, quoted_text, quoted_name, quoted_mine, planned_at, written_at, only_some, card)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33, $34, $35, $36)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: IsKnownMessage :one
-- True when the hub has this message of a network already.
SELECT EXISTS (
    SELECT 1 FROM message m JOIN conversation c ON c.id = m.conversation_id
    WHERE c.owner_id = @owner_id AND c.account_id = @account_id AND c.external_id = @conversation_external_id
      AND m.external_id = @external_id::text
);

-- name: HasLaterTeamMessage :one
-- True when a conversation has a message of a team from this time or later.
SELECT EXISTS (
    SELECT 1 FROM message
    WHERE owner_id = @owner_id AND conversation_id = @conversation_id AND team_id IS NOT NULL AND sent_at >= @at
);

-- name: FindMessageByClientID :one
SELECT id FROM message WHERE owner_id = $1 AND client_id = $2;

-- name: FindMessagesByClientIDs :many
SELECT id, client_id::text AS client_id FROM message
WHERE owner_id = @owner_id AND client_id = ANY(@client_ids::text[]);

-- name: EditMessage :one
-- A message that Tutti sent has its network ID in the delivery. A change of the
-- network applies to it only when it left in one conversation and with its own
-- text: the text of a relay, or of a quote as text, is not the text of the
-- message. After a first change, the text of the delivery is old. The signature
-- is below the text on the network only. A message below its question gets
-- answer, which is the text without the question.
UPDATE message SET body = CASE WHEN reply_to_id IS NULL AND quoted_text = '' THEN @body ELSE @answer::text END, mentions = @mentions, edited_at = @at
WHERE message.owner_id = @owner_id AND message.id = (
    SELECT m.id FROM message m
    WHERE m.owner_id = @owner_id AND m.conversation_id = @conversation_id AND m.external_id = @external_id::text
    UNION ALL
    SELECT m.id FROM delivery d JOIN message m ON m.id = d.message_id
    WHERE d.owner_id = @owner_id AND d.conversation_id = @conversation_id AND d.external_id = @external_id::text
      AND m.sender_identity_id IS NULL AND (d.body = m.body || @signature::text OR m.edited_at IS NOT NULL)
      AND NOT EXISTS (SELECT 1 FROM delivery o WHERE o.message_id = m.id AND o.id <> d.id)
    LIMIT 1) AND message.deleted_at IS NULL
RETURNING id, team_id;

-- name: FindDeliveredText :one
-- The text that the network has of a message of the user, and the text in Tutti.
SELECT d.id, d.body AS sent, m.body FROM delivery d JOIN message m ON m.id = d.message_id
WHERE d.owner_id = @owner_id AND d.conversation_id = @conversation_id AND d.external_id = @external_id::text AND m.sender_identity_id IS NULL;

-- name: SetMessageTopic :one
-- Without a manual topic, the assistant can sort the message again.
UPDATE message SET topic_is_manual = $3, topic_id = $4, topic_sorted = $3
WHERE message.owner_id = $1 AND message.id = $2 AND team_id IS NULL
RETURNING conversation_id;

-- name: ListPersonMessages :many
-- The direct messages of all identities of one person. A manual topic wins over
-- the rule for the network, and the rule wins over the choice of the assistant.
-- no_topic selects the messages without a topic. The replies of a thread are in the thread only,
-- unless the user wants them in the chat, and quotes tells it for the threads
-- that Tutti builds from quotes. private adds the answers to only this
-- person of an email with many people, but not from the hidden teams. A removed
-- message takes no place of the page, see GetMessages.
-- Each conversation gives its newest rows with the index, and the newest of
-- these are the page. One sort of all the messages of the person is not necessary.
SELECT x.id FROM (
    SELECT m.id, m.sent_at
    FROM identity peer
    JOIN conversation c ON c.identity_id = peer.id
    LEFT JOIN topic_rule r ON r.person_id = peer.person_id AND r.network = c.network
    JOIN LATERAL (
        SELECT n.id, n.sent_at FROM message n
        WHERE n.conversation_id = c.id AND n.owner_id = @owner_id AND n.team_id IS NULL
          AND n.scheduled_at IS NULL
          AND (@replies::boolean OR n.thread_id IS NULL OR (n.also_in_chat AND (@quotes::boolean OR NOT n.from_quote)))
          AND ((@topic_id::text = '' AND NOT @no_topic::boolean)
               OR coalesce(CASE WHEN n.topic_is_manual THEN n.topic_id ELSE coalesce(r.topic_id, n.topic_id) END, '') = @topic_id::text)
          AND (NOT n.removed OR EXISTS (SELECT 1 FROM message a WHERE a.thread_id = n.id AND NOT a.removed))
        ORDER BY n.sent_at DESC, n.id DESC
        LIMIT @max_rows
    ) m ON true
    WHERE peer.owner_id = @owner_id AND peer.person_id = @person_id AND NOT c.account_id = ANY (@closed::text[])
      AND (cardinality(@networks::text[]) = 0 OR c.network = ANY (@networks::text[]))
    UNION ALL
    SELECT m.id, m.sent_at
    FROM message m
    JOIN identity one ON one.id = m.only_identity_id
    WHERE @private::boolean AND m.owner_id = @owner_id AND one.person_id = @person_id
      AND m.scheduled_at IS NULL AND @topic_id::text = '' AND NOT @no_topic::boolean
      AND (cardinality(@networks::text[]) = 0 OR one.network = ANY (@networks::text[]))
      AND NOT m.team_id = ANY (@hidden_teams::text[])
      AND (NOT m.removed OR EXISTS (SELECT 1 FROM message a WHERE a.thread_id = m.id AND NOT a.removed))
) x
ORDER BY x.sent_at DESC, x.id DESC
LIMIT @max_rows;

-- name: ListPersonScheduled :many
-- The direct messages that wait for their time. They are few, and they have
-- their own index.
SELECT x.id FROM (
    SELECT m.id, m.sent_at, m.removed
    FROM message m
    JOIN conversation c ON c.id = m.conversation_id
    JOIN identity peer ON peer.id = c.identity_id
    LEFT JOIN topic_rule r ON r.person_id = peer.person_id AND r.network = c.network
    WHERE m.owner_id = @owner_id AND m.scheduled_at IS NOT NULL AND peer.person_id = @person_id AND m.team_id IS NULL
      AND NOT c.account_id = ANY (@closed::text[])
      AND (cardinality(@networks::text[]) = 0 OR c.network = ANY (@networks::text[]))
      AND ((@topic_id::text = '' AND NOT @no_topic::boolean)
           OR coalesce(CASE WHEN m.topic_is_manual THEN m.topic_id ELSE coalesce(r.topic_id, m.topic_id) END, '') = @topic_id::text)
    UNION ALL
    SELECT m.id, m.sent_at, m.removed
    FROM message m
    JOIN identity one ON one.id = m.only_identity_id
    WHERE m.owner_id = @owner_id AND m.scheduled_at IS NOT NULL AND one.person_id = @person_id
      AND @topic_id::text = '' AND NOT @no_topic::boolean
      AND (cardinality(@networks::text[]) = 0 OR one.network = ANY (@networks::text[]))
      AND NOT m.team_id = ANY (@hidden_teams::text[])
) x
WHERE NOT x.removed OR EXISTS (SELECT 1 FROM message r WHERE r.thread_id = x.id AND NOT r.removed)
ORDER BY x.sent_at DESC, x.id DESC
LIMIT @max_rows;

-- name: ListMessagesToSort :many
-- The newest direct messages with a person, for the sort by topic. waits tells
-- that the assistant did not look at the message yet.
SELECT x.id, x.waits FROM (
    SELECT m.id, m.sent_at, m.waits
    FROM identity peer
    JOIN conversation c ON c.identity_id = peer.id
    JOIN LATERAL (
        SELECT n.id, n.sent_at, (NOT n.topic_sorted AND NOT n.topic_is_manual)::boolean AS waits FROM message n
        WHERE n.conversation_id = c.id AND n.owner_id = @owner_id AND n.team_id IS NULL
          AND n.scheduled_at IS NULL AND n.deleted_at IS NULL AND n.author_deleted_at IS NULL AND NOT n.removed AND NOT n.notice
        ORDER BY n.sent_at DESC, n.id DESC
        LIMIT @max_rows
    ) m ON true
    WHERE peer.owner_id = @owner_id AND peer.person_id = @person_id AND c.network = ANY (@networks::text[])
      AND NOT c.account_id = ANY (@closed::text[])
      AND NOT EXISTS (SELECT 1 FROM topic_rule r WHERE r.person_id = peer.person_id AND r.network = c.network)
) x
ORDER BY x.sent_at DESC, x.id DESC
LIMIT @max_rows;

-- name: SortMessages :exec
-- The choice of the assistant. The user can be faster, and the choice of the
-- user stays.
UPDATE message SET topic_sorted = true, topic_id = coalesce(topic_id, sqlc.narg('topic_id'))
WHERE owner_id = @owner_id AND id = ANY (@ids::text[]) AND NOT topic_is_manual;

-- name: MoveMessagesToTopic :exec
-- Without a new topic, the messages that the chat shows in the old one stay
-- without a topic: it is a choice of the user. The rule of a network gives the
-- old topic too, so this comes before the change of the rules. A message that a
-- different rule covers only forgets the choice of the assistant.
UPDATE message m SET topic_id = sqlc.narg('to_topic_id'),
    topic_is_manual = m.topic_is_manual OR (sqlc.narg('to_topic_id')::text IS NULL AND coalesce(r.topic_id, m.topic_id) = @from_topic_id::text)
FROM conversation c
JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN topic_rule r ON r.person_id = peer.person_id AND r.network = c.network
WHERE m.conversation_id = c.id AND m.owner_id = @owner_id AND m.team_id IS NULL AND peer.person_id = @person_id
  AND (m.topic_id = @from_topic_id::text
       OR (sqlc.narg('to_topic_id')::text IS NULL AND NOT m.topic_is_manual AND r.topic_id = @from_topic_id::text));

-- name: CountPersonTopics :many
-- The direct messages and the files of each topic of a person. An empty topic
-- has all the others. The replies count only where the chat shows them, see
-- ListPersonMessages.
SELECT coalesce(CASE WHEN m.topic_is_manual THEN m.topic_id ELSE coalesce(r.topic_id, m.topic_id) END, '')::text AS topic_id,
       count(*)::integer AS messages, coalesce(sum(f.files), 0)::integer AS files
FROM identity peer
JOIN conversation c ON c.identity_id = peer.id
JOIN message m ON m.conversation_id = c.id
LEFT JOIN topic_rule r ON r.person_id = peer.person_id AND r.network = c.network
LEFT JOIN (SELECT a.message_id, count(*) AS files FROM attachment a WHERE a.owner_id = @owner_id AND NOT a.voice GROUP BY a.message_id) f
       ON f.message_id = m.id
WHERE peer.owner_id = @owner_id AND peer.person_id = @person_id AND m.owner_id = @owner_id AND m.team_id IS NULL
  AND NOT c.account_id = ANY (@closed::text[])
  AND m.scheduled_at IS NULL AND m.deleted_at IS NULL AND NOT m.removed AND NOT m.notice
  AND (@replies::boolean OR m.thread_id IS NULL OR (m.also_in_chat AND (@quotes::boolean OR NOT m.from_quote)))
GROUP BY 1;

-- name: ListChatFiles :many
-- The messages of a chat with a file or a link. A chat is a person or some
-- teams. The answers to only this person of an email are also in the chat of the
-- person, but not from the hidden teams. A voice message is not a file. An email
-- has too many links that nobody wants to see.
SELECT m.id
FROM (
    SELECT d.*, c.network FROM identity peer
    JOIN conversation c ON c.identity_id = peer.id
    JOIN message d ON d.conversation_id = c.id AND d.team_id IS NULL
    WHERE peer.owner_id = @owner_id AND peer.person_id = ANY (@chats::text[]) AND NOT c.account_id = ANY (@closed::text[])
    UNION ALL
    SELECT g.*, coalesce(c.network, '') FROM message g
    LEFT JOIN conversation c ON c.id = g.conversation_id
    WHERE (g.team_id = ANY (@chats::text[])
           OR g.only_identity_id = ANY (ARRAY(SELECT id FROM identity WHERE person_id = ANY (@chats::text[]))))
      AND NOT g.team_id = ANY (@hidden_teams::text[])
) m
WHERE m.owner_id = @owner_id AND m.scheduled_at IS NULL AND m.deleted_at IS NULL AND NOT m.notice
  AND (EXISTS (SELECT 1 FROM attachment a WHERE a.message_id = m.id AND NOT a.voice)
       OR (m.network <> 'email' AND m.body ~* 'https?://[^[:space:]]'))
ORDER BY m.sent_at DESC, m.id DESC
LIMIT @max_rows;

-- name: CountChat :one
-- What Tutti has of a chat, see ListChatFiles. A reply counts only where the chat
-- shows it, and each thread one time.
WITH said AS (
    SELECT d.id, d.sent_at, CASE WHEN NOT (@quotes::boolean AND d.from_quote) THEN d.thread_id END AS thread_id,
           (@replies::boolean OR d.thread_id IS NULL OR (d.also_in_chat AND (@quotes::boolean OR NOT d.from_quote))) AS shown
    FROM identity peer
    JOIN conversation c ON c.identity_id = peer.id
    JOIN message d ON d.conversation_id = c.id AND d.team_id IS NULL
    WHERE peer.owner_id = @owner_id AND peer.person_id = ANY (@chats::text[]) AND NOT c.account_id = ANY (@closed::text[])
      AND d.scheduled_at IS NULL AND d.deleted_at IS NULL AND NOT d.removed AND NOT d.notice
    UNION ALL
    SELECT g.id, g.sent_at, CASE WHEN NOT (@quotes::boolean AND g.from_quote) THEN g.thread_id END,
           (@replies::boolean OR g.thread_id IS NULL OR (g.also_in_chat AND (@quotes::boolean OR NOT g.from_quote)))
    FROM message g
    WHERE g.owner_id = @owner_id
      AND (g.team_id = ANY (@chats::text[])
           OR g.only_identity_id = ANY (ARRAY(SELECT id FROM identity WHERE person_id = ANY (@chats::text[]))))
      AND NOT g.team_id = ANY (@hidden_teams::text[])
      AND g.scheduled_at IS NULL AND g.deleted_at IS NULL AND NOT g.removed AND NOT g.notice
)
SELECT (count(*) FILTER (WHERE shown))::integer AS messages, count(DISTINCT thread_id)::integer AS threads,
       (SELECT count(*) FROM attachment a JOIN said s ON s.id = a.message_id WHERE NOT a.voice)::integer AS files,
       coalesce((SELECT s.id FROM said s ORDER BY s.sent_at, s.id LIMIT 1), '')::text AS first_id
FROM said;

-- name: ListTeamMessages :many
-- private adds the answers to only some people of an email. A removed message
-- takes no place of the page, see GetMessages.
SELECT m.id
FROM message m
WHERE m.owner_id = @owner_id AND m.team_id = ANY (@team_ids::text[])
  AND (@private::boolean OR (m.only_identity_id IS NULL AND NOT m.only_some))
  AND (m.scheduled_at IS NOT NULL) = @scheduled::boolean
  AND (@replies::boolean OR m.thread_id IS NULL OR (m.also_in_chat AND (@quotes::boolean OR NOT m.from_quote)))
  AND (NOT m.removed OR EXISTS (SELECT 1 FROM message r WHERE r.thread_id = m.id AND NOT r.removed))
ORDER BY m.sent_at DESC, m.id DESC
LIMIT @max_rows;

-- name: ListThreadMessages :many
-- The first message and its replies, oldest first.
SELECT m.id FROM message m
WHERE m.owner_id = $1 AND (m.id = @thread_id::text OR m.thread_id = @thread_id::text) AND m.scheduled_at IS NULL
ORDER BY (m.id = @thread_id::text) DESC, m.sent_at, m.id;

-- name: GetMessages :many
-- All that a screen shows of a message, in no order. A message that the user
-- removed is not here, but the first message of a thread stays without its text.
SELECT m.*, coalesce(c.network, '')::text AS network, coalesce(c.account_id, '')::text AS account_id, coalesce(i.display_name, '')::text AS sender_name,
       coalesce(i.address, '')::text AS sender_address, coalesce(i.person_id, '')::text AS sender_person_id, coalesce(one.person_id, '')::text AS only_person_id,
       coalesce(peer.person_id, '')::text AS person_id, coalesce(peer.display_name, '')::text AS peer_name,
       coalesce(CASE WHEN m.topic_is_manual THEN m.topic_id ELSE coalesce(r.topic_id, m.topic_id) END, '')::text AS topic,
       (CASE WHEN q.deleted_at IS NULL AND q.author_deleted_at IS NULL THEN coalesce(nullif(q.body, ''), q.card ->> 'title', '') ELSE '' END)::text AS quote_body, (q.sender_identity_id IS NULL)::boolean AS quote_from_me,
       coalesce(qi.display_name, '')::text AS quote_name, (q.deleted_at IS NOT NULL OR q.author_deleted_at IS NOT NULL)::boolean AS quote_deleted,
       (q.place IS NOT NULL OR EXISTS (SELECT 1 FROM live_location l WHERE l.message_id = q.id))::boolean AS quote_place
FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN identity i ON i.id = m.sender_identity_id
LEFT JOIN identity one ON one.id = m.only_identity_id
LEFT JOIN topic_rule r ON m.team_id IS NULL AND r.person_id = peer.person_id AND r.network = c.network
LEFT JOIN message q ON q.id = m.reply_to_id
LEFT JOIN identity qi ON qi.id = q.sender_identity_id
WHERE m.owner_id = $1 AND m.id = ANY (@ids::text[])
  AND (NOT m.removed OR EXISTS (SELECT 1 FROM message r WHERE r.thread_id = m.id AND NOT r.removed));

-- name: ListThreadSummaries :many
-- The names have the order of the first replies.
SELECT m.thread_id, count(*)::integer AS replies, (count(*) FILTER (WHERE m.unread))::integer AS unread,
       max(m.sent_at)::timestamptz AS last_at,
       ARRAY(SELECT i.display_name FROM message r JOIN identity i ON i.id = r.sender_identity_id
             WHERE r.thread_id = m.thread_id AND r.scheduled_at IS NULL AND NOT r.removed GROUP BY i.display_name ORDER BY min(r.sent_at), i.display_name)::text[] AS names,
       ARRAY(SELECT min(i.person_id) FROM message r JOIN identity i ON i.id = r.sender_identity_id
             WHERE r.thread_id = m.thread_id AND r.scheduled_at IS NULL AND NOT r.removed GROUP BY i.display_name ORDER BY min(r.sent_at), i.display_name)::text[] AS person_ids,
       bool_and(m.from_quote)::boolean AS from_quotes, bool_or(m.sender_identity_id IS NULL)::boolean AS mine,
       bool_or(m.deleted_at IS NULL AND EXISTS (SELECT 1 FROM delivery d WHERE d.message_id = m.id AND d.status = 'failed'))::boolean AS failed,
       t.followed
FROM message m JOIN message t ON t.id = m.thread_id
WHERE m.owner_id = $1 AND m.thread_id = ANY (@ids::text[]) AND m.scheduled_at IS NULL AND NOT m.removed
GROUP BY m.thread_id, t.followed;

-- name: ListThreads :many
-- All the threads that the user can see, the newest first, with their chat. mine
-- tells that the owner takes part: in each thread of a direct conversation, and
-- in the threads of a team where the owner wrote. The network of a thread of a
-- team is empty when the owner started it on many networks. The query starts
-- from the replies, which are few, and not from all the messages.
SELECT t.id, t.team_id, coalesce(peer.person_id, '')::text AS person_id, coalesce(team.name, p.name, '')::text AS title,
       coalesce(c.network, leg.network, '')::text AS network, x.from_quotes, x.unread,
       coalesce(t.followed, t.team_id IS NULL OR t.sender_identity_id IS NULL OR x.mine)::boolean AS mine
FROM (
    SELECT m.thread_id, max(m.sent_at) AS last_at, bool_or(m.sender_identity_id IS NULL) AS mine,
           bool_or(m.unread)::boolean AS unread, bool_and(m.from_quote)::boolean AS from_quotes
    FROM message m WHERE m.owner_id = @owner_id AND m.thread_id IS NOT NULL AND m.scheduled_at IS NULL AND NOT m.removed
    GROUP BY m.thread_id
) x JOIN message t ON t.id = x.thread_id
LEFT JOIN conversation c ON c.id = t.conversation_id
LEFT JOIN identity peer ON t.team_id IS NULL AND peer.id = c.identity_id
LEFT JOIN person p ON p.id = peer.person_id
LEFT JOIN team ON team.id = t.team_id
LEFT JOIN LATERAL (
    SELECT min(lc.network) AS network FROM team_leg l JOIN conversation lc ON lc.id = l.conversation_id
    WHERE l.team_id = t.team_id HAVING count(DISTINCT lc.network) = 1
) leg ON true
WHERE t.owner_id = @owner_id AND NOT (@quotes::boolean AND x.from_quotes)
  AND NOT coalesce(t.team_id, peer.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
  AND (cardinality(@only_chats::text[]) = 0 OR coalesce(t.team_id, peer.person_id, '') = ANY (@only_chats::text[]))
ORDER BY x.last_at DESC, t.id DESC;

-- name: CountUnreadThreads :one
-- The threads of ListThreads with an unread answer, where the owner takes part.
-- The activity counts them after each new message, so the query starts from the
-- unread messages, which are few.
SELECT count(*)::integer FROM (
    SELECT DISTINCT m.thread_id FROM message m
    WHERE m.owner_id = @owner_id AND m.unread AND m.thread_id IS NOT NULL AND m.scheduled_at IS NULL AND NOT m.removed
      AND NOT (@quotes::boolean AND m.from_quote)
) x
JOIN message t ON t.id = x.thread_id
LEFT JOIN conversation c ON c.id = t.conversation_id
LEFT JOIN identity peer ON t.team_id IS NULL AND peer.id = c.identity_id
WHERE t.owner_id = @owner_id
  AND coalesce(t.followed, t.team_id IS NULL OR t.sender_identity_id IS NULL OR EXISTS (
      SELECT 1 FROM message r WHERE r.thread_id = t.id AND r.scheduled_at IS NULL AND NOT r.removed AND r.sender_identity_id IS NULL))
  AND NOT coalesce(t.team_id, peer.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[]);

-- name: ListThreadEnds :many
-- The last two answers of each thread, the newest first. An answer that the
-- user removed is not one of them.
SELECT x.thread_id::text AS thread_id, x.id FROM (
    SELECT m.thread_id, m.id, m.sent_at, row_number() OVER (PARTITION BY m.thread_id ORDER BY m.sent_at DESC, m.id DESC) AS place
    FROM message m WHERE m.owner_id = $1 AND m.thread_id = ANY (@ids::text[]) AND m.scheduled_at IS NULL AND NOT m.removed
) x WHERE x.place <= 2
ORDER BY x.thread_id, x.sent_at DESC, x.id DESC;

-- name: SearchMessages :many
-- A word can be in the text, in the name of the chat, or in the name of the
-- sender. In one chat, the names are in each message, so they do not count.
-- Each row also has the number of all the results.
SELECT m.id, (count(*) OVER ())::integer AS total FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN identity i ON i.id = m.sender_identity_id
LEFT JOIN person p ON p.id = peer.person_id AND m.team_id IS NULL
LEFT JOIN team t ON t.id = m.team_id
WHERE m.owner_id = @owner_id AND m.scheduled_at IS NULL AND m.deleted_at IS NULL AND NOT m.notice
  AND fold_text(concat_ws(E'\n', m.body, CASE WHEN cardinality(@only_chats::text[]) = 0 THEN concat_ws(E'\n', t.name, p.name, i.display_name) END)) ILIKE ALL (@patterns::text[])
  AND (cardinality(@networks::text[]) = 0 OR c.network = ANY (@networks::text[]))
  AND (NOT @from_me::boolean OR m.sender_identity_id IS NULL)
  AND (@from_name::text = '' OR fold_text(i.display_name) ILIKE @from_name::text)
  AND (NOT @has_file::boolean OR EXISTS (SELECT 1 FROM attachment a WHERE a.message_id = m.id))
  AND m.sent_at >= @since::timestamptz
  AND NOT coalesce(m.team_id, peer.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
  AND (cardinality(@only_chats::text[]) = 0 OR coalesce(m.team_id, peer.person_id, '') = ANY (@only_chats::text[])
       OR m.only_identity_id IN (SELECT id FROM identity WHERE person_id = ANY (@only_chats::text[])))
ORDER BY m.sent_at DESC, m.id DESC LIMIT @max_rows;

-- name: SearchMessagesByWord :many
-- The same search, for a word of three characters or more. It starts from the
-- messages that the indexes find for this word, and not from each message of the
-- owner. Each list of names is an array, because only then an index can use it.
SELECT m.id, (count(*) OVER ())::integer AS total FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN identity i ON i.id = m.sender_identity_id
LEFT JOIN person p ON p.id = peer.person_id AND m.team_id IS NULL
LEFT JOIN team t ON t.id = m.team_id
WHERE m.owner_id = @owner_id AND m.scheduled_at IS NULL AND m.deleted_at IS NULL AND NOT m.notice
  AND (fold_text(m.body) ILIKE @word::text
       OR m.sender_identity_id = ANY (ARRAY(
           SELECT x.id FROM identity x WHERE x.owner_id = @owner_id AND fold_text(x.display_name) ILIKE @word::text))
       OR m.conversation_id = ANY (ARRAY(
           SELECT x.id FROM conversation x JOIN identity xi ON xi.id = x.identity_id JOIN person xp ON xp.id = xi.person_id
           WHERE xp.owner_id = @owner_id AND fold_text(xp.name) ILIKE @word::text))
       OR m.team_id = ANY (ARRAY(
           SELECT x.id FROM team x WHERE x.owner_id = @owner_id AND fold_text(x.name) ILIKE @word::text)))
  AND fold_text(concat_ws(E'\n', m.body, CASE WHEN cardinality(@only_chats::text[]) = 0 THEN concat_ws(E'\n', t.name, p.name, i.display_name) END)) ILIKE ALL (@patterns::text[])
  AND (cardinality(@networks::text[]) = 0 OR c.network = ANY (@networks::text[]))
  AND (NOT @from_me::boolean OR m.sender_identity_id IS NULL)
  AND (@from_name::text = '' OR fold_text(i.display_name) ILIKE @from_name::text)
  AND (NOT @has_file::boolean OR EXISTS (SELECT 1 FROM attachment a WHERE a.message_id = m.id))
  AND m.sent_at >= @since::timestamptz
  AND NOT coalesce(m.team_id, peer.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
  AND (cardinality(@only_chats::text[]) = 0 OR coalesce(m.team_id, peer.person_id, '') = ANY (@only_chats::text[])
       OR m.only_identity_id IN (SELECT id FROM identity WHERE person_id = ANY (@only_chats::text[])))
ORDER BY m.sent_at DESC, m.id DESC LIMIT @max_rows;

-- name: SearchFiles :many
-- The files with the words in their name, or in the names of SearchMessages. A
-- recording has no name of its own, and a file that opens one time opens only in
-- its chat.
SELECT a.id, a.message_id::text AS message_id, (count(*) OVER ())::integer AS total FROM attachment a
JOIN message m ON m.id = a.message_id
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
LEFT JOIN identity i ON i.id = m.sender_identity_id
LEFT JOIN person p ON p.id = peer.person_id AND m.team_id IS NULL
LEFT JOIN team t ON t.id = m.team_id
WHERE a.owner_id = @owner_id AND NOT a.voice AND NOT a.once AND m.scheduled_at IS NULL AND m.deleted_at IS NULL AND NOT m.notice
  AND fold_text(concat_ws(E'\n', a.name, CASE WHEN cardinality(@only_chats::text[]) = 0 THEN concat_ws(E'\n', t.name, p.name, i.display_name) END)) ILIKE ALL (@patterns::text[])
  AND (cardinality(@networks::text[]) = 0 OR c.network = ANY (@networks::text[]))
  AND (NOT @from_me::boolean OR m.sender_identity_id IS NULL)
  AND (@from_name::text = '' OR fold_text(i.display_name) ILIKE @from_name::text)
  AND m.sent_at >= @since::timestamptz
  AND NOT coalesce(m.team_id, peer.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
  AND (cardinality(@only_chats::text[]) = 0 OR coalesce(m.team_id, peer.person_id, '') = ANY (@only_chats::text[])
       OR m.only_identity_id IN (SELECT id FROM identity WHERE person_id = ANY (@only_chats::text[])))
ORDER BY m.sent_at DESC, m.id DESC, a.id LIMIT @max_rows;

-- name: OldestMessage :many
-- The time of the first message that a search can find.
SELECT m.sent_at FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
WHERE m.owner_id = @owner_id AND m.scheduled_at IS NULL AND m.deleted_at IS NULL AND NOT m.notice
  AND NOT coalesce(m.team_id, peer.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
  AND (cardinality(@only_chats::text[]) = 0 OR coalesce(m.team_id, peer.person_id, '') = ANY (@only_chats::text[])
       OR m.only_identity_id IN (SELECT id FROM identity WHERE person_id = ANY (@only_chats::text[])))
ORDER BY m.sent_at, m.id LIMIT 1;

-- name: ListLatestMessages :many
-- For the assistant. The hub removes the chats that it must not read. The row
-- has the chat of the message.
SELECT m.id, coalesce(m.team_id, '')::text AS team_id, coalesce(i.person_id, '')::text AS person_id,
       coalesce(c.network, '')::text AS network
FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON m.team_id IS NULL AND i.id = c.identity_id
WHERE m.owner_id = @owner_id AND m.scheduled_at IS NULL AND m.deleted_at IS NULL AND m.author_deleted_at IS NULL AND NOT m.notice
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
ORDER BY m.sent_at DESC, m.id DESC LIMIT 600;

-- name: ListMessagesSince :many
-- The same rows from a moment until now, with the last ones of each
-- conversation. So a busy conversation does not hide the others.
SELECT m.id, coalesce(m.team_id, '')::text AS team_id, coalesce(i.person_id, '')::text AS person_id,
       coalesce(c.network, '')::text AS network
FROM (
    SELECT x.*, row_number() OVER (PARTITION BY x.team_id, x.conversation_id ORDER BY x.sent_at DESC, x.id DESC) AS nth
    FROM message x
    WHERE x.owner_id = @owner_id AND x.sent_at >= @since AND x.scheduled_at IS NULL AND x.deleted_at IS NULL AND x.author_deleted_at IS NULL AND NOT x.notice
) m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON m.team_id IS NULL AND i.id = c.identity_id
WHERE m.nth <= @of_one::bigint AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
ORDER BY m.sent_at DESC, m.id DESC;

-- name: FindMessageByExternalID :one
-- A message of the network, or a message that Tutti sent there.
SELECT m.id, m.team_id, m.thread_id, m.sender_identity_id, m.body, m.sent_at FROM message m
WHERE m.owner_id = @owner_id AND m.conversation_id = @conversation_id AND m.external_id = @external_id::text
UNION ALL
SELECT m.id, m.team_id, m.thread_id, m.sender_identity_id, m.body, m.sent_at FROM delivery d JOIN message m ON m.id = d.message_id
WHERE d.owner_id = @owner_id AND d.conversation_id = @conversation_id AND d.external_id = @external_id::text
LIMIT 1;

-- name: FindQuotedMessage :one
-- The newest message of a conversation before an answer that quotes it as text.
-- start is the first part of a text that the quote cuts.
(SELECT m.id, m.team_id, m.thread_id, m.sender_identity_id, m.body, m.sent_at FROM message m
 WHERE m.owner_id = @owner_id AND m.conversation_id = @conversation_id AND m.sent_at <= @at AND NOT m.notice
   AND (trim(m.body) = @quote::text OR (@start::text <> '' AND starts_with(trim(m.body), @start::text)))
 ORDER BY m.sent_at DESC, m.id DESC LIMIT 1)
UNION ALL
(SELECT m.id, m.team_id, m.thread_id, m.sender_identity_id, m.body, m.sent_at FROM delivery d JOIN message m ON m.id = d.message_id
 WHERE d.owner_id = @owner_id AND d.conversation_id = @conversation_id AND d.status = 'sent' AND m.sent_at <= @at
   AND (trim(m.body) = @quote::text OR (@start::text <> '' AND starts_with(trim(m.body), @start::text)))
 ORDER BY m.sent_at DESC, m.id DESC LIMIT 1)
ORDER BY sent_at DESC, id DESC LIMIT 1;

-- name: ListExternalIDs :many
-- The places where a message is on the networks.
SELECT c.id AS conversation_id, c.network, c.account_id, c.external_id AS conversation_external_id, x.external_id
FROM (
    SELECT m.conversation_id, m.external_id FROM message m WHERE m.owner_id = $1 AND m.id = $2 AND m.external_id IS NOT NULL
    UNION
    SELECT d.conversation_id, d.external_id FROM delivery d WHERE d.owner_id = $1 AND d.message_id = $2 AND d.external_id IS NOT NULL
) x
JOIN conversation c ON c.id = x.conversation_id;

-- name: HasNewerMessage :one
-- True when a later message exists in the conversation, from any person. A
-- team is one chat on many conversations, and a message of the owner has none.
SELECT (EXISTS (
    SELECT 1 FROM message m JOIN message n ON n.conversation_id = m.conversation_id AND n.id > m.id
    WHERE m.id = $1 AND m.team_id IS NULL AND n.sent_at >= m.sent_at
) OR EXISTS (
    SELECT 1 FROM message m JOIN message n ON n.team_id = m.team_id AND n.id > m.id
    WHERE m.id = $1 AND n.sent_at >= m.sent_at
))::boolean AS newer;

-- name: HasOwnMessage :one
-- True when the owner wrote to a person on a network. It stops at the first message.
SELECT EXISTS (
    SELECT 1 FROM message m
    JOIN conversation c ON c.id = m.conversation_id
    JOIN identity i ON i.id = c.identity_id
    WHERE m.owner_id = $1 AND i.person_id = $2 AND c.network = $3 AND m.sender_identity_id IS NULL
      AND m.scheduled_at IS NULL AND NOT m.notice
);

-- name: MarkChatRead :many
-- The time of some messages starts when the owner reads them.
UPDATE message m SET unread = false, expires_at = coalesce(m.expires_at, CASE WHEN m.timer_seconds > 0 THEN now() + make_interval(secs => m.timer_seconds) END)
WHERE m.owner_id = @owner_id AND m.unread
  AND (m.team_id = ANY (@team_ids::text[])
       OR (m.team_id IS NULL AND m.conversation_id IN (
           SELECT c.id FROM conversation c JOIN identity i ON i.id = c.identity_id
           WHERE i.person_id = ANY (@person_ids::text[]) AND NOT c.account_id = ANY (@closed::text[]))))
  AND (@replies::boolean OR m.thread_id IS NULL OR (m.also_in_chat AND (@quotes::boolean OR NOT m.from_quote)))
  AND m.sent_at <= @until
RETURNING m.id;

-- name: MarkThreadRead :many
UPDATE message m SET unread = false, expires_at = coalesce(m.expires_at, CASE WHEN m.timer_seconds > 0 THEN now() + make_interval(secs => m.timer_seconds) END)
WHERE m.owner_id = @owner_id AND m.unread AND (m.id = @thread_id::text OR m.thread_id = @thread_id::text)
  AND m.sent_at <= (SELECT l.sent_at FROM message l WHERE l.id = @last_message_id)
RETURNING m.id;

-- name: FindLastMessageAt :one
-- The last message of a conversation at a time, also one that Tutti sent there.
(SELECT m.id, m.team_id, m.thread_id, m.sender_identity_id, m.body, m.sent_at FROM message m
 WHERE m.owner_id = @owner_id AND m.conversation_id = @conversation_id AND m.sent_at <= @at
 ORDER BY m.sent_at DESC, m.id DESC LIMIT 1)
UNION ALL
(SELECT m.id, m.team_id, m.thread_id, m.sender_identity_id, m.body, m.sent_at FROM delivery d JOIN message m ON m.id = d.message_id
 WHERE d.owner_id = @owner_id AND d.conversation_id = @conversation_id AND d.status = 'sent' AND m.sent_at <= @at
 ORDER BY m.sent_at DESC, m.id DESC LIMIT 1)
ORDER BY sent_at DESC, id DESC LIMIT 1;

-- name: MarkConversationRead :many
-- The owner answered with the native app, so the owner read the conversation.
UPDATE message SET unread = false, expires_at = coalesce(expires_at, CASE WHEN timer_seconds > 0 THEN now() + make_interval(secs => timer_seconds) END)
WHERE owner_id = $1 AND conversation_id = $2 AND unread AND sent_at <= $3
RETURNING id;

-- name: ListReached :many
-- The messages of the owner that a new receipt is about: one, or all of them
-- until this one. A message that is read has no arrival that is still to come.
SELECT own.id FROM (
    SELECT m.id, m.sent_at, d.received_at, d.read_at FROM delivery d JOIN message m ON m.id = d.message_id
    WHERE d.conversation_id = @conversation_id AND d.status = 'sent'
    UNION ALL
    SELECT m.id, m.sent_at, m.received_at, m.read_at FROM message m
    WHERE m.conversation_id = @conversation_id AND m.sender_identity_id IS NULL AND m.external_id IS NOT NULL
) own JOIN message l ON l.id = @last_message_id
WHERE (own.id = l.id OR (NOT @only::boolean AND own.sent_at <= l.sent_at)) AND own.sent_at >= @since::timestamptz
  AND own.read_at IS NULL AND (@is_read::boolean OR own.received_at IS NULL);

-- name: StoreReceipts :execrows
-- The receipts of one member of a group. The first time stays, and a person who
-- read a message gets no later arrival.
INSERT INTO message_receipt AS old (owner_id, message_id, identity_id, received_at, read_at)
SELECT @owner_id, id, @identity_id, CASE WHEN NOT @is_read::boolean THEN @at::timestamptz END, CASE WHEN @is_read::boolean THEN @at::timestamptz END
FROM unnest(@message_ids::text[]) id
ON CONFLICT (message_id, identity_id) DO UPDATE
SET received_at = coalesce(old.received_at, excluded.received_at), read_at = excluded.read_at
WHERE old.read_at IS NULL AND (excluded.read_at IS NOT NULL OR old.received_at IS NULL);

-- name: ListReachedByAll :many
-- The messages that each member of the group received, or read. A person who
-- read a message also received it.
WITH member AS (
    SELECT DISTINCT i.id FROM team_leg l
    JOIN conversation c ON c.id = l.conversation_id
    JOIN team_member tm ON tm.team_id = l.team_id
    JOIN identity i ON i.id = tm.identity_id AND i.network = c.network
    WHERE l.conversation_id = @conversation_id
)
SELECT r.message_id FROM message_receipt r JOIN member ON member.id = r.identity_id
WHERE r.message_id = ANY (@message_ids::text[]) AND (r.read_at IS NOT NULL OR NOT @is_read::boolean)
GROUP BY r.message_id HAVING count(*) = (SELECT count(*) FROM member);

-- name: MarkDeliveriesReached :exec
UPDATE delivery SET received_at = CASE WHEN @is_read::boolean THEN received_at ELSE coalesce(received_at, @at::timestamptz) END,
                    read_at = CASE WHEN @is_read::boolean THEN coalesce(read_at, @at::timestamptz) ELSE read_at END
WHERE conversation_id = @conversation_id AND message_id = ANY (@message_ids::text[]);

-- name: MarkNativeReached :exec
-- The same for the messages that the owner wrote in the native app.
UPDATE message SET received_at = CASE WHEN @is_read::boolean THEN received_at ELSE coalesce(received_at, @at::timestamptz) END,
                   read_at = CASE WHEN @is_read::boolean THEN coalesce(read_at, @at::timestamptz) ELSE read_at END
WHERE conversation_id = @conversation_id AND id = ANY (@message_ids::text[]) AND external_id IS NOT NULL;

-- name: ListReceipts :many
-- One row for each person that a message of the owner went to. When a network
-- tells that a group read a message, but not who, its members are not here.
WITH copy AS (
    SELECT d.conversation_id, d.status, coalesce(d.sent_at, m.sent_at)::timestamptz AS sent_at, d.received_at, d.read_at
    FROM delivery d JOIN message m ON m.id = d.message_id
    WHERE d.owner_id = @owner_id AND d.message_id = @message_id
    UNION ALL
    SELECT m.conversation_id, 'sent', m.sent_at, m.received_at, m.read_at
    FROM message m
    WHERE m.owner_id = @owner_id AND m.id = @message_id AND m.sender_identity_id IS NULL AND m.external_id IS NOT NULL
), told AS (
    SELECT r.identity_id, i.network, r.received_at, r.read_at
    FROM message_receipt r JOIN identity i ON i.id = r.identity_id WHERE r.message_id = @message_id
    UNION ALL
    SELECT c.identity_id, c.network, copy.received_at, copy.read_at
    FROM copy JOIN conversation c ON c.id = copy.conversation_id WHERE c.identity_id IS NOT NULL
)
SELECT i.id AS identity_id, i.display_name AS name, c.network, copy.status, copy.sent_at, told.received_at, told.read_at
FROM copy
JOIN conversation c ON c.id = copy.conversation_id
LEFT JOIN team_leg l ON l.conversation_id = c.id AND c.identity_id IS NULL
LEFT JOIN team_member tm ON tm.team_id = l.team_id
JOIN identity i ON i.id = coalesce(c.identity_id, tm.identity_id) AND i.network = c.network
LEFT JOIN told ON told.identity_id = i.id
WHERE (copy.received_at IS NULL AND copy.read_at IS NULL)
   OR EXISTS (SELECT 1 FROM told x WHERE x.network = c.network)
ORDER BY i.display_name, i.id;

-- name: ListReadPlaces :many
-- The last of these messages in each conversation.
SELECT DISTINCT ON (c.id) c.network, c.account_id, c.external_id AS conversation_external_id, m.external_id::text AS external_id
FROM message m JOIN conversation c ON c.id = m.conversation_id
WHERE m.id = ANY (@ids::text[]) AND m.external_id IS NOT NULL
ORDER BY c.id, m.sent_at DESC, m.id DESC;

-- name: ListUnreadCounts :many
-- vip is true when a VIP wrote one of the messages.
SELECT coalesce(m.team_id, i.person_id)::text AS chat_id, count(*)::integer AS unread,
       coalesce(bool_or((f.options ->> 'vip')::boolean), false)::boolean AS vip
FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
LEFT JOIN identity s ON s.id = m.sender_identity_id
LEFT JOIN chat_flags f ON f.owner_id = m.owner_id AND f.chat_id = s.person_id
WHERE m.owner_id = @owner_id AND m.unread AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
GROUP BY 1;

-- name: ListFailedChats :many
-- The network of the newest message that nobody got. It stays failed until the
-- owner sends it again or deletes it, also when a later message left.
SELECT DISTINCT ON (chat_id) coalesce(m.team_id, i.person_id)::text AS chat_id, c.network, m.sent_at
FROM delivery d
JOIN message m ON m.id = d.message_id
JOIN conversation c ON c.id = d.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE d.owner_id = @owner_id AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
  AND d.status = 'failed' AND m.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM delivery other WHERE other.message_id = d.message_id AND other.status = 'sent')
ORDER BY chat_id, m.sent_at DESC, c.network;

-- name: GetThreadFollow :one
-- What the user selected for the thread, and if the user wrote in it.
SELECT t.followed, EXISTS (
    SELECT 1 FROM message m WHERE (m.id = t.id OR m.thread_id = t.id) AND m.sender_identity_id IS NULL
) AS mine
FROM message t WHERE t.owner_id = $1 AND t.id = $2;

-- name: FollowThread :exec
UPDATE message SET followed = @follow::boolean WHERE owner_id = @owner_id AND id = @id;

-- name: ListLastFiles :many
-- The last message with a file of each chat. A voice message is not a file.
SELECT coalesce(m.team_id, i.person_id)::text AS chat_id, max(m.sent_at)::timestamptz AS last_at
FROM attachment a
JOIN message m ON m.id = a.message_id
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE a.owner_id = @owner_id AND NOT a.voice AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
  AND m.scheduled_at IS NULL AND m.deleted_at IS NULL AND NOT m.removed
  AND coalesce(m.team_id, i.person_id) IS NOT NULL
GROUP BY 1;

-- name: ListPersonChats :many
-- The last message of each person. Each conversation gives its last message
-- with the index, and the newest of these wins.
SELECT p.id, p.name, coalesce(m.body, '')::text AS body, coalesce(m.network, '')::text AS network,
       coalesce(m.sent_at, p.created_at)::timestamptz AS last_at,
       (m.sent_at IS NOT NULL)::boolean AS has_messages, coalesce(m.from_me, false)::boolean AS from_me,
       coalesce(m.notice, false)::boolean AS notice, coalesce(m.is_gif, false)::boolean AS is_gif
FROM person p
LEFT JOIN LATERAL (
    -- The index gives the last message of one conversation without a sort, so
    -- the query takes it for each conversation, and then the newest of these.
    SELECT coalesce(CASE WHEN msg.deleted_at IS NOT NULL THEN 'Deleted message' ELSE nullif(msg.body, '') END,
                    (SELECT a.name FROM attachment a WHERE a.message_id = msg.id ORDER BY a.id LIMIT 1),
                    (SELECT 'Live location' FROM live_location l WHERE l.message_id = msg.id),
                    CASE WHEN msg.place IS NOT NULL THEN 'Location' END, msg.card ->> 'title', '') AS body,
           msg.deleted_at IS NULL AND msg.body = '' AND EXISTS (SELECT 1 FROM attachment a WHERE a.message_id = msg.id AND (a.gif OR a.media_type = 'image/gif')) AS is_gif,
           c.network, msg.sent_at, msg.sender_identity_id IS NULL AS from_me, msg.notice
    FROM identity i
    JOIN conversation c ON c.identity_id = i.id
    JOIN LATERAL (
        SELECT one.id, one.body, one.place, one.card, one.sent_at, one.sender_identity_id, one.deleted_at, one.notice FROM message one
        WHERE one.conversation_id = c.id AND one.team_id IS NULL AND one.scheduled_at IS NULL AND NOT one.removed
        ORDER BY one.sent_at DESC, one.id DESC LIMIT 1
    ) msg ON true
    WHERE i.person_id = p.id AND NOT c.account_id = ANY (@closed::text[])
    ORDER BY msg.sent_at DESC, msg.id DESC LIMIT 1
) m ON true
WHERE p.owner_id = @owner_id AND p.merged_into IS NULL;

-- name: ListTeamChats :many
SELECT t.id, t.name, coalesce(m.body, '')::text AS body, coalesce(m.network, '')::text AS network,
       coalesce(m.sent_at, t.created_at)::timestamptz AS last_at,
       (m.sent_at IS NOT NULL)::boolean AS has_messages, coalesce(m.sender, '')::text AS sender,
       coalesce(m.notice, false)::boolean AS notice, coalesce(m.is_gif, false)::boolean AS is_gif
FROM team t
LEFT JOIN LATERAL (
    SELECT coalesce(CASE WHEN msg.deleted_at IS NOT NULL THEN 'Deleted message' ELSE nullif(msg.body, '') END,
                    (SELECT a.name FROM attachment a WHERE a.message_id = msg.id ORDER BY a.id LIMIT 1),
                    (SELECT 'Live location' FROM live_location l WHERE l.message_id = msg.id),
                    CASE WHEN msg.place IS NOT NULL THEN 'Location' END, msg.card ->> 'title', '') AS body,
           msg.deleted_at IS NULL AND msg.body = '' AND EXISTS (SELECT 1 FROM attachment a WHERE a.message_id = msg.id AND (a.gif OR a.media_type = 'image/gif')) AS is_gif,
           c.network, msg.sent_at, p.name AS sender, msg.notice
    FROM message msg LEFT JOIN conversation c ON c.id = msg.conversation_id
    LEFT JOIN identity i ON i.id = msg.sender_identity_id LEFT JOIN person p ON p.id = i.person_id
    WHERE msg.team_id = t.id AND msg.scheduled_at IS NULL AND NOT msg.removed
    ORDER BY msg.sent_at DESC, msg.id DESC LIMIT 1
) m ON true
WHERE t.owner_id = $1;

-- name: LastPersonNetwork :one
-- The network of the last message inside the current filter. mine looks for a
-- message of the owner first. Each conversation gives its last message and the
-- last one of the owner with the index.
SELECT x.network FROM (
    SELECT c.network, l.mine, l.sent_at, l.id
    FROM identity peer
    JOIN conversation c ON c.identity_id = peer.id
    JOIN LATERAL (
        (SELECT true AS mine, m.sent_at, m.id FROM message m
         WHERE @mine::boolean AND m.conversation_id = c.id AND m.owner_id = @owner_id AND m.team_id IS NULL
           AND m.scheduled_at IS NULL AND m.sender_identity_id IS NULL
         ORDER BY m.sent_at DESC, m.id DESC LIMIT 1)
        UNION ALL
        (SELECT false AS mine, m.sent_at, m.id FROM message m
         WHERE m.conversation_id = c.id AND m.owner_id = @owner_id AND m.team_id IS NULL AND m.scheduled_at IS NULL
         ORDER BY m.sent_at DESC, m.id DESC LIMIT 1)
    ) l ON true
    WHERE peer.owner_id = @owner_id AND peer.person_id = @person_id AND c.network = ANY (@networks::text[])
      AND NOT c.account_id = ANY (@closed::text[])
) x
ORDER BY x.mine DESC, x.sent_at DESC, x.id DESC
LIMIT 1;

-- name: MostUsedPersonNetwork :one
-- The network with the most messages of the owner to a person, inside the current filter.
SELECT c.network
FROM identity peer
JOIN conversation c ON c.identity_id = peer.id
JOIN message m ON m.conversation_id = c.id AND m.owner_id = @owner_id
WHERE peer.owner_id = @owner_id AND peer.person_id = @person_id AND c.network = ANY (@networks::text[])
  AND NOT c.account_id = ANY (@closed::text[])
  AND m.team_id IS NULL AND m.sender_identity_id IS NULL AND m.scheduled_at IS NULL
GROUP BY c.network
ORDER BY count(*) DESC, max(m.sent_at) DESC
LIMIT 1;

-- name: ListUsedNetworks :many
-- The networks where the owner wrote to a person. One message of the owner in a
-- conversation is sufficient.
SELECT DISTINCT c.network
FROM identity peer
JOIN conversation c ON c.identity_id = peer.id
WHERE peer.owner_id = @owner_id AND peer.person_id = @person_id AND NOT c.account_id = ANY (@closed::text[]) AND EXISTS (
    SELECT 1 FROM message m
    WHERE m.conversation_id = c.id AND m.owner_id = @owner_id AND m.sender_identity_id IS NULL AND m.scheduled_at IS NULL);

-- name: CreateDelivery :exec
INSERT INTO delivery (id, owner_id, message_id, conversation_id, body)
VALUES ($1, $2, $3, $4, $5);

-- name: ListDeliveries :many
SELECT d.id, d.message_id, d.status, d.error, d.sent_at, d.received_at, d.read_at, d.waits_since, d.next_try_at, d.deleted_at, d.delete_error, c.network, (d.external_id IS NOT NULL)::boolean AS is_known,
       coalesce(i.display_name, '')::text AS recipient,
       (CASE WHEN i.id IS NULL THEN (
           SELECT count(*) FROM message m
           JOIN team_member tm ON tm.team_id = m.team_id
           JOIN identity member ON member.id = tm.identity_id AND member.network = c.network
           WHERE m.id = d.message_id
       ) ELSE 1 END)::integer AS people
FROM delivery d
JOIN conversation c ON c.id = d.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
WHERE d.owner_id = $1 AND d.message_id = ANY (@message_ids::text[])
ORDER BY d.id;

-- name: GetDelivery :one
SELECT d.*, c.network, c.account_id, c.external_id AS conversation_external_id, m.team_id, m.reply_to_id, m.thread_id, m.subject,
       m.body AS message_body, m.mentions, m.place, m.card, l.place AS live_place, l.ends_at AS live_ends_at, (m.sender_identity_id IS NULL)::boolean AS from_me, (c.identity_id IS NULL)::boolean AS is_group,
       coalesce(i.person_id, '')::text AS person_id, c.timer_seconds, coalesce(i.blocked, false)::boolean AS blocked
FROM delivery d
JOIN conversation c ON c.id = d.conversation_id
JOIN message m ON m.id = d.message_id
LEFT JOIN identity i ON i.id = c.identity_id
LEFT JOIN live_location l ON l.message_id = m.id
WHERE d.id = $1;

-- name: ClaimDelivery :execrows
UPDATE delivery SET status = 'sending', next_try_at = NULL WHERE id = $1 AND status = 'queued';

-- name: FinishDelivery :exec
UPDATE delivery SET status = $2, external_id = $3, error = $4, unsure = unsure OR $5, waits_since = NULL,
    sent_at = CASE WHEN $2 = 'sent' THEN now() END WHERE id = $1;

-- name: HoldDelivery :exec
-- The network does not answer. A second wait continues the first one.
UPDATE delivery SET status = 'queued', waits_since = coalesce(waits_since, @now::timestamptz), next_try_at = NULL
WHERE id = @id AND status IN ('queued', 'sending');

-- name: TryDeliveryLater :exec
-- The wait starts at the first failure.
UPDATE delivery SET status = 'queued', tries = tries + 1, next_try_at = @at::timestamptz, waits_since = coalesce(waits_since, now()) WHERE id = @id;

-- name: ReleaseHeldDeliveries :many
-- Only what has no next try, so that a delivery never has two jobs. The oldest
-- message comes first, so that they leave in their order.
WITH released AS (
    UPDATE delivery d SET next_try_at = now() FROM conversation c
    WHERE c.id = d.conversation_id AND d.owner_id = @owner_id AND c.account_id = @account_id
      AND d.status = 'queued' AND d.waits_since IS NOT NULL AND d.next_try_at IS NULL
    RETURNING d.id, d.message_id)
SELECT r.id FROM released r JOIN message m ON m.id = r.message_id ORDER BY m.sent_at, m.id;

-- name: AskAboutDelivery :exec
-- It waited too long to leave without a question.
UPDATE delivery SET status = 'failed', error = @error, next_try_at = NULL WHERE id = @id AND status = 'queued';

-- name: DropWaitingDeliveries :execrows
DELETE FROM delivery
WHERE owner_id = @owner_id AND message_id = @message_id AND status IN ('queued', 'failed')
  AND waits_since IS NOT NULL;

-- name: HasDeliveries :one
SELECT EXISTS (SELECT 1 FROM delivery WHERE owner_id = $1 AND message_id = $2);

-- name: FailUnfinishedDelivery :execrows
-- The hub could not store the result of the send, so it is unknown.
UPDATE delivery SET status = 'failed', error = $2, unsure = true WHERE id = $1 AND status = 'sending';

-- name: RequeueDelivery :one
UPDATE delivery d SET status = 'queued', error = '', waits_since = NULL, tries = 0
FROM conversation c
WHERE d.conversation_id = c.id AND d.owner_id = $1 AND d.id = $2 AND d.status = 'failed'
RETURNING c.network, d.message_id;

-- name: IsOwnDelivery :one
-- True for the echo of a message that Tutti sent. A relay must never forward it.
SELECT EXISTS (
    SELECT 1 FROM delivery
    WHERE owner_id = @owner_id
      AND (id = @ref::text OR (conversation_id = @conversation_id AND external_id = @external_id::text))
);

-- name: HasSendingDelivery :one
SELECT EXISTS (
    SELECT 1 FROM delivery WHERE owner_id = $1 AND conversation_id = $2 AND status = 'sending'
);

-- name: FailInterruptedDeliveries :many
-- The hub calls this at startup. It is unknown if these messages left.
UPDATE delivery SET status = 'failed', error = $2, unsure = true WHERE owner_id = $1 AND status = 'sending'
RETURNING message_id;

-- name: GetMessageTarget :one
SELECT m.team_id, coalesce(i.person_id, '')::text AS person_id, coalesce(one.person_id, '')::text AS only_person_id,
       coalesce(c.account_id, '')::text AS account_id
FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
LEFT JOIN identity one ON one.id = m.only_identity_id
WHERE m.owner_id = $1 AND m.id = $2;

-- name: ListMessageTargets :many
-- The chat of each message, with its name, and the thread of the message.
SELECT m.id, m.team_id, m.thread_id, coalesce(i.person_id, '')::text AS person_id, coalesce(t.name, p.name, '')::text AS title
FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity i ON i.id = c.identity_id
LEFT JOIN person p ON p.id = i.person_id
LEFT JOIN team t ON t.id = m.team_id
WHERE m.owner_id = $1 AND m.id = ANY (@ids::text[]);

-- name: GetQuestionIdentity :one
-- The address of the direct conversation of a message.
SELECT i.* FROM message m
JOIN conversation c ON c.id = m.conversation_id
JOIN identity i ON i.id = c.identity_id
WHERE m.owner_id = $1 AND m.id = $2 AND m.team_id IS NULL;

-- name: LockScheduled :one
SELECT * FROM message WHERE id = $1 AND scheduled_at IS NOT NULL FOR UPDATE;

-- name: UpdateScheduled :exec
UPDATE message SET body = $2, mentions = $3, planned_at = $4, scheduled_at = @send_at::timestamptz, sent_at = @send_at::timestamptz
WHERE id = $1;

-- name: WroteSince :one
-- True when the owner wrote in the chat of a message after a time, on any of its
-- networks. A message that the owner planned does not count, and one that waits
-- for its undo time does.
SELECT EXISTS (
    SELECT 1 FROM message m
    LEFT JOIN conversation c ON c.id = m.conversation_id
    LEFT JOIN identity i ON i.id = c.identity_id
    WHERE m.owner_id = @owner_id AND m.sender_identity_id IS NULL AND coalesce(m.written_at, m.sent_at) > @since::timestamptz
      AND (m.scheduled_at IS NULL OR m.held) AND m.planned_at IS NULL AND NOT m.notice AND NOT m.automated
      AND coalesce(m.team_id, i.person_id, '') = @chat_id::text
);

-- name: ReleaseScheduled :exec
UPDATE message SET scheduled_at = NULL, held = false, sent_at = $2 WHERE id = $1;

-- name: SetDeliveryBody :exec
UPDATE delivery SET body = $2 WHERE id = $1;

-- name: FailMessageDeliveries :exec
UPDATE delivery SET status = 'failed', error = $2, waits_since = @waits_since::timestamptz WHERE message_id = $1 AND status = 'queued';

-- name: ListQueuedDeliveries :many
SELECT d.id, d.conversation_id, c.network, (c.identity_id IS NULL)::boolean AS is_group
FROM delivery d JOIN conversation c ON c.id = d.conversation_id
WHERE d.message_id = $1 AND d.status = 'queued' ORDER BY d.id;

-- name: GetText :one
SELECT * FROM message WHERE owner_id = $1 AND id = $2;

-- name: CopyText :exec
-- A second message with the text of the first one, right after it.
INSERT INTO message (id, owner_id, conversation_id, team_id, body, notice, topic_is_manual, topic_id, sent_at, automated,
                     unread, reply_to_id, thread_id, also_in_chat, from_quote, forwarded_from, subject, mentions, workflow_name, copied, planned_at, written_at, only_some)
SELECT @copy_id, m.owner_id, m.conversation_id, m.team_id, m.body, m.notice, m.topic_is_manual, m.topic_id, m.sent_at + interval '1 millisecond', m.automated,
       m.unread, m.reply_to_id, m.thread_id, m.also_in_chat, m.from_quote, m.forwarded_from, m.subject, m.mentions, m.workflow_name, m.copied, m.planned_at, m.written_at, m.only_some
FROM message m WHERE m.owner_id = @owner_id AND m.id = @id;

-- name: ClearText :exec
UPDATE message SET body = '', mentions = NULL WHERE owner_id = $1 AND id = $2;

-- name: DropDeliveries :exec
DELETE FROM delivery WHERE message_id = $1;

-- name: DropMessage :exec
DELETE FROM message WHERE id = $1;

-- name: GetFailedDelivery :one
SELECT d.id, d.message_id, m.team_id, m.body, m.topic_is_manual, m.topic_id, m.forwarded_from, m.copied,
       (d.unsure AND d.body = '')::boolean AS possibly_shown
FROM delivery d JOIN message m ON m.id = d.message_id
WHERE d.owner_id = $1 AND d.id = $2 AND d.status = 'failed' AND m.deleted_at IS NULL FOR UPDATE OF d;

-- name: PinMessage :exec
-- A second pin keeps the first time, and thus the place in the list.
UPDATE message SET pinned_at = CASE WHEN @pinned::boolean THEN coalesce(pinned_at, @at::timestamptz) END
WHERE owner_id = @owner_id AND id = @id;

-- name: ListPinnedMessages :many
-- The last pin first. A client opens the thread of a reply.
SELECT m.id FROM message m
WHERE m.owner_id = @owner_id AND m.pinned_at IS NOT NULL AND m.deleted_at IS NULL
  AND (m.team_id = ANY (@team_ids::text[])
       OR (m.team_id IS NULL AND m.conversation_id IN (
           SELECT c.id FROM conversation c JOIN identity i ON i.id = c.identity_id
           WHERE i.person_id = @person_id AND NOT c.account_id = ANY (@closed::text[]))))
ORDER BY m.pinned_at DESC, m.id DESC LIMIT 50;

-- name: StarMessage :exec
UPDATE message SET starred_at = CASE WHEN @starred::boolean THEN coalesce(starred_at, @at::timestamptz) END
WHERE owner_id = @owner_id AND id = @id;

-- name: ListStarredMessages :many
-- The last star first.
SELECT m.id FROM message m
LEFT JOIN conversation c ON c.id = m.conversation_id
LEFT JOIN identity peer ON peer.id = c.identity_id
WHERE m.owner_id = @owner_id AND m.starred_at IS NOT NULL AND m.deleted_at IS NULL
  AND NOT coalesce(m.team_id, peer.person_id, '') = ANY (@hidden::text[])
  AND NOT coalesce(c.account_id, '') = ANY (@closed::text[])
ORDER BY m.starred_at DESC, m.id DESC LIMIT 200;

-- name: ListPlaces :many
-- Each place where a message is on a network, or waits to be. The place of a
-- message from a different app has no delivery. must_delete is for a deletion for
-- everyone.
SELECT x.delivery_id, x.status, x.unsure, x.must_delete, x.external_id, x.body, c.id AS conversation_id, c.network, c.account_id, c.external_id AS conversation_external_id,
       (c.identity_id IS NULL)::boolean AS is_group
FROM (
    SELECT ''::text AS delivery_id, 'sent'::text AS status, false AS unsure, (m.sender_identity_id IS NULL)::boolean AS must_delete, m.conversation_id, m.external_id, ''::text AS body
    FROM message m WHERE m.owner_id = $1 AND m.id = $2 AND m.external_id IS NOT NULL
    UNION ALL
    SELECT d.id, d.status, d.unsure, d.delete_asked AND d.deleted_at IS NULL, d.conversation_id, d.external_id, d.body FROM delivery d WHERE d.owner_id = $1 AND d.message_id = $2
) x
JOIN conversation c ON c.id = x.conversation_id
ORDER BY x.delivery_id;

-- name: ChangeMessage :exec
UPDATE message SET body = @body, mentions = @mentions, edited_at = @at::timestamptz
WHERE owner_id = @owner_id AND id = @id AND deleted_at IS NULL;

-- name: EraseMessage :exec
-- Removes the content of a message, and all that Tutti keeps about it.
WITH deliveries AS (UPDATE delivery d SET body = '' WHERE d.message_id = @id::text),
     files AS (DELETE FROM attachment f WHERE f.message_id = @id::text),
     reactions AS (DELETE FROM reaction r WHERE r.message_id = @id::text),
     unnamed AS (DELETE FROM unnamed_reaction u WHERE u.message_id = @id::text),
     news AS (DELETE FROM activity a WHERE a.message_id = @id::text),
     quiet AS (DELETE FROM silent_message s WHERE s.message_id = @id::text),
     live AS (DELETE FROM live_location l WHERE l.message_id = @id::text),
     answers AS (DELETE FROM card_answer c WHERE c.message_id = @id::text),
     translations AS (DELETE FROM message_translation t WHERE t.message_id = @id::text)
UPDATE message m SET body = '', quoted_text = '', mentions = NULL, place = NULL, card = NULL, deleted_at = coalesce(m.deleted_at, @at::timestamptz), removed = m.removed OR @removed::boolean,
       delete_due = NULL, delete_error = '', unread = false, pinned_at = NULL, starred_at = NULL, remind_at = NULL
WHERE m.owner_id = @owner_id AND m.id = @id::text;

-- name: MarkUnread :execrows
-- One message and the later messages of its chat, without the ones of the owner. For a reply that is only in
-- its thread, the later replies of the thread.
UPDATE message m SET unread = true FROM message l
WHERE l.owner_id = @owner_id AND l.id = @id AND m.owner_id = @owner_id AND m.sent_at >= l.sent_at
  AND m.sender_identity_id IS NOT NULL AND m.deleted_at IS NULL AND NOT m.notice AND NOT m.unread
  AND CASE WHEN l.thread_id IS NOT NULL AND NOT (l.also_in_chat AND (@quotes::boolean OR NOT l.from_quote)) AND NOT @replies::boolean
      THEN m.thread_id = l.thread_id
      ELSE (@replies::boolean OR m.thread_id IS NULL OR (m.also_in_chat AND (@quotes::boolean OR NOT m.from_quote)))
       AND (m.team_id = ANY (@team_ids::text[])
            OR (m.team_id IS NULL AND m.conversation_id IN (
                SELECT c.id FROM conversation c JOIN identity i ON i.id = c.identity_id
                WHERE i.person_id = @person_id AND NOT c.account_id = ANY (@closed::text[]))))
      END;
