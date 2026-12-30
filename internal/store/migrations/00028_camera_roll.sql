-- +goose Up

-- True when the options put the photo in the photos of the phone at its arrival.
-- A later change of an option does not take the older photos.
ALTER TABLE attachment ADD COLUMN camera_roll boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE attachment DROP COLUMN camera_roll;
