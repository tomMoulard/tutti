-- +goose Up
-- What a new user starts with. A person who is here already keeps all the options.
ALTER TABLE settings ALTER COLUMN options SET DEFAULT '{
    "enterIsSend": true, "autoLockMinutes": 5, "autoFold": true, "noMotion": true, "openLastChat": true,
    "keepOrder": true, "archiveAfterDays": 30, "askFirst": true, "undoSendSeconds": 5, "composerSwipe": true}';

-- The Return key of a phone has its own option now, and it does what it did.
UPDATE settings SET options = options || '{"phoneEnterSends": true}' WHERE options @> '{"enterIsSend": true}';
UPDATE settings SET base_options = base_options || '{"phoneEnterSends": true}' WHERE base_options @> '{"enterIsSend": true}';
UPDATE settings_version SET options = options || '{"phoneEnterSends": true}' WHERE options @> '{"enterIsSend": true}';
UPDATE profile SET options = options || '{"phoneEnterSends": true}' WHERE options @> '{"enterIsSend": true}';

-- +goose Down
ALTER TABLE settings ALTER COLUMN options SET DEFAULT '{"enterIsSend": true, "autoLockMinutes": 5}';
UPDATE settings SET options = options - 'phoneEnterSends', base_options = base_options - 'phoneEnterSends';
UPDATE settings_version SET options = options - 'phoneEnterSends';
UPDATE profile SET options = options - 'phoneEnterSends';
