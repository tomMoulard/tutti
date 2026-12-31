-- +goose Up
-- True when the network gave the complete list of the members. Without it, the
-- members are only the people that Tutti knows.
ALTER TABLE team ADD COLUMN members_known boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE team DROP COLUMN members_known;
