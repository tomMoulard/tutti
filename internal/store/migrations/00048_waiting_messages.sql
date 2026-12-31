-- +goose Up
-- When the message began to wait for its network, or for an answer of the user.
ALTER TABLE delivery ADD COLUMN waits_since timestamptz;
-- How many times Tutti tried again by itself, and when it does it next.
ALTER TABLE delivery ADD COLUMN tries int NOT NULL DEFAULT 0;
ALTER TABLE delivery ADD COLUMN next_try_at timestamptz;
CREATE INDEX delivery_waits ON delivery (owner_id) WHERE waits_since IS NOT NULL;

-- +goose Down
DROP INDEX delivery_waits;
ALTER TABLE delivery DROP COLUMN next_try_at;
ALTER TABLE delivery DROP COLUMN tries;
ALTER TABLE delivery DROP COLUMN waits_since;
