-- +goose Up
-- While a deletion waits, deleted_at is set and the content stays, because the
-- user can undo it until delete_due. delete_error is the last refusal of the
-- network for a message that a different app sent. The other messages have it in
-- their deliveries. delete_asked is set for the networks that the user saw in the
-- question, so a network that disconnects during the wait cannot get lost.
ALTER TABLE message
    ADD COLUMN delete_due timestamptz,
    ADD COLUMN delete_error text NOT NULL DEFAULT '',
    ADD COLUMN author_deleted_at timestamptz;
CREATE INDEX message_delete_due ON message (owner_id, delete_due) WHERE delete_due IS NOT NULL;

ALTER TABLE delivery
    ADD COLUMN deleted_at timestamptz,
    ADD COLUMN delete_asked boolean NOT NULL DEFAULT false,
    ADD COLUMN delete_error text NOT NULL DEFAULT '';
-- Until now, a message was deleted only after each network had deleted it.
UPDATE delivery d SET deleted_at = m.deleted_at FROM message m
WHERE m.id = d.message_id AND m.deleted_at IS NOT NULL AND NOT m.removed AND d.status = 'sent';

-- +goose Down
ALTER TABLE delivery DROP COLUMN delete_error, DROP COLUMN delete_asked, DROP COLUMN deleted_at;
DROP INDEX message_delete_due;
ALTER TABLE message DROP COLUMN author_deleted_at, DROP COLUMN delete_error, DROP COLUMN delete_due;
