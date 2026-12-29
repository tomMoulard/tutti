-- +goose NO TRANSACTION
-- +goose Up

-- Each index is built without a lock on the writes, because the message table
-- of a user can have 200,000 rows. That is not possible inside a transaction.
-- A build that stopped leaves an index that is not valid, so each one is
-- removed first.

-- The replies of the threads of one user, for the list and the number of the threads.
DROP INDEX CONCURRENTLY IF EXISTS message_owner_thread;
CREATE INDEX CONCURRENTLY message_owner_thread ON message (owner_id, thread_id) WHERE thread_id IS NOT NULL;

-- The newest messages of one user, for the assistant, the search and the old messages.
DROP INDEX CONCURRENTLY IF EXISTS message_owner_time;
CREATE INDEX CONCURRENTLY message_owner_time ON message (owner_id, sent_at DESC, id DESC);

-- The few messages that wait for their time.
DROP INDEX CONCURRENTLY IF EXISTS message_scheduled;
CREATE INDEX CONCURRENTLY message_scheduled ON message (owner_id) WHERE scheduled_at IS NOT NULL;

-- The few new lines of the activity. The table keeps one row for each received message.
DROP INDEX CONCURRENTLY IF EXISTS activity_unread;
CREATE INDEX CONCURRENTLY activity_unread ON activity (owner_id) WHERE unread;
DROP INDEX CONCURRENTLY IF EXISTS activity_unseen;
CREATE INDEX CONCURRENTLY activity_unseen ON activity (owner_id) WHERE NOT seen;

-- The few messages that did not leave.
DROP INDEX CONCURRENTLY IF EXISTS delivery_failed;
CREATE INDEX CONCURRENTLY delivery_failed ON delivery (owner_id) WHERE status = 'failed';

-- An email that answers an email that Tutti sent.
DROP INDEX CONCURRENTLY IF EXISTS delivery_external;
CREATE INDEX CONCURRENTLY delivery_external ON delivery (owner_id, external_id) WHERE external_id IS NOT NULL;

-- Postgres looks for the rows that use a blob or a message before it deletes one.
DROP INDEX CONCURRENTLY IF EXISTS attachment_blob;
CREATE INDEX CONCURRENTLY attachment_blob ON attachment (blob_id) WHERE blob_id IS NOT NULL;
DROP INDEX CONCURRENTLY IF EXISTS workflow_run_message;
CREATE INDEX CONCURRENTLY workflow_run_message ON workflow_run (message_id) WHERE message_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS workflow_run_message;
DROP INDEX CONCURRENTLY IF EXISTS attachment_blob;
DROP INDEX CONCURRENTLY IF EXISTS delivery_external;
DROP INDEX CONCURRENTLY IF EXISTS delivery_failed;
DROP INDEX CONCURRENTLY IF EXISTS activity_unseen;
DROP INDEX CONCURRENTLY IF EXISTS activity_unread;
DROP INDEX CONCURRENTLY IF EXISTS message_scheduled;
DROP INDEX CONCURRENTLY IF EXISTS message_owner_time;
DROP INDEX CONCURRENTLY IF EXISTS message_owner_thread;
