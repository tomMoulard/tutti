-- +goose NO TRANSACTION
-- +goose Up

-- The text without the accents, so that a search for "ines" finds "Inès".
-- escapeLike in internal/core/search.go does the same to the words.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fold_text(t text) RETURNS text LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
SELECT CASE WHEN octet_length(t) = length(t) THEN t
  ELSE regexp_replace(normalize(t, NFD), '[\u0300-\u036f]', '', 'g') END
$$;
-- +goose StatementEnd

-- The search reads only the text without accents. The index is built without a
-- lock on the writes, see 00022_speed_indexes.sql.
DROP INDEX CONCURRENTLY IF EXISTS message_folded;
CREATE INDEX CONCURRENTLY message_folded ON message USING gin (fold_text(body) gin_trgm_ops);
DROP INDEX CONCURRENTLY IF EXISTS message_text;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS message_text;
CREATE INDEX CONCURRENTLY message_text ON message USING gin (body gin_trgm_ops);
DROP INDEX CONCURRENTLY IF EXISTS message_folded;
DROP FUNCTION IF EXISTS fold_text(text);
