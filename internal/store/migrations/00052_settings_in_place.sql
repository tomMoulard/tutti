-- +goose Up
-- The choice of the user for one thread, on its first message. NULL follows the
-- options.
ALTER TABLE message ADD COLUMN followed boolean;
-- The emoji that the owner uses most.
CREATE INDEX reaction_own ON reaction (owner_id, emoji) WHERE identity_id IS NULL;

-- +goose Down
DROP INDEX reaction_own;
ALTER TABLE message DROP COLUMN followed;
