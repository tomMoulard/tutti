-- +goose Up
ALTER TABLE call ADD COLUMN muted boolean NOT NULL DEFAULT false;
ALTER TABLE call ADD COLUMN video boolean NOT NULL DEFAULT false;
-- The camera was on at some time, for the list of the calls.
ALTER TABLE call ADD COLUMN had_video boolean NOT NULL DEFAULT false;
-- The user ended or declined it, so it is not a missed call.
ALTER TABLE call ADD COLUMN ended_by_me boolean NOT NULL DEFAULT false;
CREATE INDEX call_history ON call (owner_id, started_at DESC);

-- +goose Down
DROP INDEX call_history;
ALTER TABLE call DROP COLUMN ended_by_me, DROP COLUMN had_video, DROP COLUMN video, DROP COLUMN muted;
