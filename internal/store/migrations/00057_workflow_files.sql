-- +goose Up

-- The files that the steps of a workflow send. A copy leaves each time.
ALTER TABLE attachment ADD COLUMN workflow_id text REFERENCES workflow (id) ON DELETE SET NULL;
CREATE INDEX attachment_workflow ON attachment (workflow_id) WHERE workflow_id IS NOT NULL;

-- What waits for the user: a file with the text, or a call in place of a message.
ALTER TABLE workflow_run ADD COLUMN file_id text REFERENCES attachment (id) ON DELETE SET NULL;
ALTER TABLE workflow_run ADD COLUMN calls boolean NOT NULL DEFAULT false;
CREATE INDEX workflow_run_file ON workflow_run (file_id) WHERE file_id IS NOT NULL;

-- The picture that the user showed to the assistant.
ALTER TABLE assistant_message ADD COLUMN file_id text REFERENCES attachment (id) ON DELETE SET NULL;
CREATE INDEX assistant_message_file ON assistant_message (file_id) WHERE file_id IS NOT NULL;

-- The hub wrote the times of the text, so the client shows them with its clock.
ALTER TABLE assistant_message ADD COLUMN has_times boolean NOT NULL DEFAULT false;

-- +goose Down

ALTER TABLE assistant_message DROP COLUMN has_times;
ALTER TABLE assistant_message DROP COLUMN file_id;
ALTER TABLE workflow_run DROP COLUMN calls;
ALTER TABLE workflow_run DROP COLUMN file_id;
ALTER TABLE attachment DROP COLUMN workflow_id;
