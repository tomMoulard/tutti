-- +goose Up

-- A message that the user marked with a star.
ALTER TABLE message ADD COLUMN starred_at timestamptz;
CREATE INDEX message_starred ON message (owner_id, starred_at) WHERE starred_at IS NOT NULL;

-- A message that the user deleted only in Tutti. The row stays without its
-- content, because the network can give the same message again.
ALTER TABLE message ADD COLUMN removed boolean NOT NULL DEFAULT false;

-- The name that the workflow had when it wrote the message.
ALTER TABLE message ADD COLUMN workflow_name text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE message DROP COLUMN workflow_name;
ALTER TABLE message DROP COLUMN removed;
ALTER TABLE message DROP COLUMN starred_at;
