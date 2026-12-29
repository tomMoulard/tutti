-- +goose Up

-- The language of the message. Empty when the model did not tell it.
ALTER TABLE message_translation ADD COLUMN source_language text NOT NULL DEFAULT '';

-- A chat and a device can have their own language, so a message can have more
-- than one translation. The column languages now starts with the language of the
-- translation. An old row has no effect.
ALTER TABLE message_translation DROP CONSTRAINT message_translation_pkey;
ALTER TABLE message_translation ADD PRIMARY KEY (message_id, languages);

-- +goose Down
DELETE FROM message_translation;
ALTER TABLE message_translation DROP CONSTRAINT message_translation_pkey;
ALTER TABLE message_translation ADD PRIMARY KEY (message_id);
ALTER TABLE message_translation DROP COLUMN source_language;
