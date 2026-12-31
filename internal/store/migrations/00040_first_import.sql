-- +goose Up

-- The first 30 days of an account are now an import with an end. The accounts
-- that exist have these messages.
UPDATE account SET imported_days = 30 WHERE imported_days < 30;

-- +goose Down
UPDATE account SET imported_days = 0 WHERE imported_days = 30;
