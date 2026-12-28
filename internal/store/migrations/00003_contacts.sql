-- +goose Up
-- A copy of the address book. It only makes the merge suggestions better.
CREATE TABLE contact (
    id          text PRIMARY KEY,
    owner_id    text NOT NULL REFERENCES owner (id),
    name        text NOT NULL,
    imported_at timestamptz NOT NULL DEFAULT now()
);

-- One normalized phone number or email address of a contact.
CREATE TABLE contact_point (
    contact_id text NOT NULL REFERENCES contact (id) ON DELETE CASCADE,
    value      text NOT NULL,
    PRIMARY KEY (contact_id, value)
);
CREATE INDEX contact_point_value ON contact_point (value);
