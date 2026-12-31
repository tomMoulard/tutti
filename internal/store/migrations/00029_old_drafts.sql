-- +goose Up

-- An older version kept a draft of the assistant after a newer message. The chat
-- now shows each draft that waits, so the old ones end here.
UPDATE workflow_run r
SET status = 'dismissed',
    steps = jsonb_set(jsonb_set(r.steps, '{-1,status}', '4'), '{-1,detail}', '"The chat got a newer message"')
WHERE r.workflow_id IS NULL AND r.status = 'waiting' AND (r.message_id IS NULL OR EXISTS (
    SELECT 1 FROM message m JOIN message n ON n.conversation_id = m.conversation_id AND n.id > m.id
    WHERE m.id = r.message_id AND n.sent_at >= m.sent_at
));

-- +goose Down
