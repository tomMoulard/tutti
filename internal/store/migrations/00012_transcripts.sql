-- +goose Up

-- The words of a voice message. NULL before the first try, and empty when the
-- recording has no words.
ALTER TABLE attachment ADD COLUMN transcript text;
