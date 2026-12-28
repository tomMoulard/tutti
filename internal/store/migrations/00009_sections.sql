-- +goose Up

-- True when the chats of the section are silent at night and on weekends.
ALTER TABLE section ADD COLUMN quiet boolean NOT NULL DEFAULT false;

-- The pinned chats are a group with a place between the sections. They come
-- before each section with the same position or a higher one.
ALTER TABLE owner ADD COLUMN pinned_position integer NOT NULL DEFAULT 0;
