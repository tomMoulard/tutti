-- +goose Up
-- The encrypted login of the owner. NULL when the account is not connected, or
-- when the network is simulated.
ALTER TABLE account ADD COLUMN login bytea;
