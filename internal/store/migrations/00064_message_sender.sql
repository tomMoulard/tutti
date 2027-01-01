-- +goose NO TRANSACTION
-- +goose Up

-- The search starts from the messages of the people whose name has the word. The
-- index is built without a lock on the writes, see 00022_speed_indexes.sql.
DROP INDEX CONCURRENTLY IF EXISTS message_sender;
CREATE INDEX CONCURRENTLY message_sender ON message (sender_identity_id) WHERE sender_identity_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS message_sender;
