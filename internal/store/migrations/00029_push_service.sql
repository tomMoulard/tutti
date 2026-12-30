-- +goose Up
-- What carries the notifications of a device: 'firebase' for the Android app,
-- 'apple' for the iPhone app, or empty for the push service of the browser.
ALTER TABLE push_device ADD COLUMN service text NOT NULL DEFAULT '';
UPDATE push_device SET service = 'firebase' WHERE firebase;
ALTER TABLE push_device DROP COLUMN firebase;

-- +goose Down
ALTER TABLE push_device ADD COLUMN firebase boolean NOT NULL DEFAULT false;
DELETE FROM push_device WHERE service = 'apple';
UPDATE push_device SET firebase = true WHERE service = 'firebase';
ALTER TABLE push_device DROP COLUMN service;
