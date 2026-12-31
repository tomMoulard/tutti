-- +goose Up

-- The hours of a space. Without a weekday, it has none. 0 is Sunday.
ALTER TABLE space
    ADD COLUMN weekdays integer[] NOT NULL DEFAULT '{}',
    ADD COLUMN start_minute integer NOT NULL DEFAULT 0,
    ADD COLUMN end_minute integer NOT NULL DEFAULT 0,
    -- True when the hours open and close the space.
    ADD COLUMN switches boolean NOT NULL DEFAULT false;

ALTER TABLE settings
    -- The time when the user or the hours opened the space. The hours act only
    -- at a start or an end after it.
    ADD COLUMN space_since timestamptz NOT NULL DEFAULT now(),
    -- True after "Stay": the hours do not close the open space.
    ADD COLUMN space_stays boolean NOT NULL DEFAULT false,
    -- The space that the hours closed, until the user saw it.
    ADD COLUMN space_left_id text REFERENCES space (id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE settings DROP COLUMN space_left_id, DROP COLUMN space_stays, DROP COLUMN space_since;
ALTER TABLE space DROP COLUMN switches, DROP COLUMN end_minute, DROP COLUMN start_minute, DROP COLUMN weekdays;
