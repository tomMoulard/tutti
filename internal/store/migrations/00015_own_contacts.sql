-- +goose Up
-- The user can make a contact in Tutti, and a device can give its address book.
-- An import replaces only the contacts of the same source.
ALTER TABLE contact ADD COLUMN source text NOT NULL DEFAULT 'computer'
    CHECK (source IN ('tutti', 'computer', 'phone', 'mac', 'added'));
-- The next columns are only for a contact of the source "tutti".
ALTER TABLE contact ADD COLUMN first_name text NOT NULL DEFAULT '';
ALTER TABLE contact ADD COLUMN last_name text NOT NULL DEFAULT '';
ALTER TABLE contact ADD COLUMN note text NOT NULL DEFAULT '';
-- The person that the contact names. It can be a person who is merged now.
ALTER TABLE contact ADD COLUMN person_id text REFERENCES person (id) ON DELETE SET NULL;

-- +goose Down
DELETE FROM contact WHERE source <> 'computer';
ALTER TABLE contact DROP COLUMN person_id;
ALTER TABLE contact DROP COLUMN note;
ALTER TABLE contact DROP COLUMN last_name;
ALTER TABLE contact DROP COLUMN first_name;
ALTER TABLE contact DROP COLUMN source;
