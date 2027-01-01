-- +goose Up
-- The summary, the messages to many chats, or the person of a notice: an
-- AssistantMessage of the API as JSON, which has these parts only.
ALTER TABLE assistant_message ADD COLUMN card jsonb;

-- +goose Down
ALTER TABLE assistant_message DROP COLUMN card;
