-- +goose Up

-- The name that the user gave the account. It stays in Tutti.
ALTER TABLE account ADD COLUMN name text NOT NULL DEFAULT '';
-- A new chat on the network starts with this account.
ALTER TABLE account ADD COLUMN new_chats boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX account_new_chats ON account (owner_id, network) WHERE new_chats;
-- The last time that the network gave something.
ALTER TABLE account ADD COLUMN last_sync timestamptz;
-- The import of the older messages is complete for this many days.
ALTER TABLE account ADD COLUMN imported_days integer NOT NULL DEFAULT 0;

-- Where the next read of older messages starts. Without a value, it starts
-- before the oldest message.
ALTER TABLE conversation ADD COLUMN older_at timestamptz;
ALTER TABLE conversation ADD COLUMN older_id text;
-- The network has no older message.
ALTER TABLE conversation ADD COLUMN older_done boolean NOT NULL DEFAULT false;

-- A copy of the message of a different person. It never gets a signature.
ALTER TABLE message ADD COLUMN copied boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE message DROP COLUMN copied;
ALTER TABLE conversation DROP COLUMN older_done;
ALTER TABLE conversation DROP COLUMN older_id;
ALTER TABLE conversation DROP COLUMN older_at;
ALTER TABLE account DROP COLUMN imported_days;
ALTER TABLE account DROP COLUMN last_sync;
ALTER TABLE account DROP COLUMN new_chats;
ALTER TABLE account DROP COLUMN name;
