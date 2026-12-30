-- +goose Up
-- A workflow without a person and without a team: each person can start it, or
-- it reads many chats. See WorkflowPlan in the API.
ALTER TABLE workflow DROP CONSTRAINT workflow_check2;
ALTER TABLE workflow ADD CONSTRAINT workflow_target CHECK (person_id IS NULL OR team_id IS NULL);

ALTER TABLE workflow_run DROP CONSTRAINT workflow_run_status_check;
ALTER TABLE workflow_run ADD CONSTRAINT workflow_run_status_check CHECK (status IN
    ('waiting', 'sent', 'dismissed', 'skipped', 'failed', 'told', 'drafted', 'paused', 'running', 'stopped'));
-- What a run needs to continue after an answer. Empty when it did its last step.
ALTER TABLE workflow_run ADD COLUMN state jsonb;
ALTER TABLE workflow_run ADD COLUMN resume_at timestamptz;
-- A run that waited read all the messages before this ID, so none of them starts
-- a second run. It stays after the end of the run.
ALTER TABLE workflow_run ADD COLUMN read_to text NOT NULL DEFAULT '';
ALTER TABLE workflow_run ADD COLUMN sent integer NOT NULL DEFAULT 0;
ALTER TABLE workflow_run ADD COLUMN last_sent_at timestamptz;
-- One message field has the draft.
ALTER TABLE workflow_run ADD COLUMN draft_taken boolean NOT NULL DEFAULT false;
CREATE INDEX workflow_run_open ON workflow_run (owner_id, status) WHERE status IN ('waiting', 'paused', 'running', 'drafted');

-- The workflow that wrote a text for the user only.
ALTER TABLE assistant_message ADD COLUMN workflow_name text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE assistant_message DROP COLUMN workflow_name;
DROP INDEX workflow_run_open;
DELETE FROM workflow_run WHERE status IN ('told', 'drafted', 'paused', 'running', 'stopped');
ALTER TABLE workflow_run DROP COLUMN draft_taken, DROP COLUMN last_sent_at, DROP COLUMN sent, DROP COLUMN read_to, DROP COLUMN resume_at, DROP COLUMN state;
ALTER TABLE workflow_run DROP CONSTRAINT workflow_run_status_check;
ALTER TABLE workflow_run ADD CONSTRAINT workflow_run_status_check CHECK (status IN ('waiting', 'sent', 'dismissed', 'skipped', 'failed'));
DELETE FROM workflow WHERE person_id IS NULL AND team_id IS NULL;
ALTER TABLE workflow DROP CONSTRAINT workflow_target;
ALTER TABLE workflow ADD CONSTRAINT workflow_check2 CHECK ((person_id IS NULL) <> (team_id IS NULL));
