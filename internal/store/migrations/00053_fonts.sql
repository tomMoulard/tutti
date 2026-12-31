-- +goose Up

-- A font of the user, from a file. The name is the one in the list of fonts.
CREATE TABLE font (
    owner_id text NOT NULL REFERENCES owner (id),
    name     text NOT NULL,
    data     bytea NOT NULL,
    added_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (owner_id, name)
);

-- A font was one of six choices for all the texts. It is now the name of a
-- font, and the messages and the emails each have their own. The choice of the
-- user stays in all the places.
-- +goose StatementBegin
CREATE FUNCTION named_font(font text) RETURNS text LANGUAGE sql AS $$
    SELECT CASE font
        WHEN 'FONT_SYSTEM' THEN 'Font of the device'
        WHEN 'FONT_SERIF' THEN 'Lora'
        WHEN 'FONT_ROUND' THEN 'Nunito'
        WHEN 'FONT_MONO' THEN 'JetBrains Mono'
        WHEN 'FONT_READABLE' THEN 'Atkinson Hyperlegible Next'
        ELSE ''
    END
$$;
CREATE FUNCTION named_fonts(options jsonb) RETURNS jsonb LANGUAGE sql AS $$
    SELECT options || jsonb_build_object('font', name, 'messageFont', name, 'emailFont', name)
    FROM (SELECT named_font(options ->> 'font') AS name) AS named
$$;
-- +goose StatementEnd
UPDATE settings SET options = named_fonts(options) WHERE options ? 'font';
UPDATE settings SET base_options = named_fonts(base_options) WHERE base_options ? 'font';
UPDATE settings_version SET options = named_fonts(options) WHERE options ? 'font';
UPDATE profile SET options = named_fonts(options) WHERE options ? 'font';
-- Geist was a choice of its own for a chat, and an empty name is as in the settings.
UPDATE chat_flags
SET options = jsonb_set(options, '{font}', to_jsonb(coalesce(nullif(named_font(options ->> 'font'), ''), 'Geist')))
WHERE options ? 'font';
DROP FUNCTION named_fonts;
DROP FUNCTION named_font;

-- +goose Down
DROP TABLE font;
UPDATE settings SET options = options - '{font,messageFont,emailFont,codeFont}'::text[], base_options = base_options - '{font,messageFont,emailFont,codeFont}'::text[];
UPDATE settings_version SET options = options - '{font,messageFont,emailFont,codeFont}'::text[];
UPDATE profile SET options = options - '{font,messageFont,emailFont,codeFont}'::text[];
UPDATE chat_flags SET options = options - 'font';
