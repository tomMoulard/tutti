-- +goose Up
-- The value that the client gave to a new team, so that a second try after a
-- lost answer makes no second team.
ALTER TABLE team ADD COLUMN client_id text;
ALTER TABLE team ADD UNIQUE (owner_id, client_id);

-- +goose Down
ALTER TABLE team DROP COLUMN client_id;
