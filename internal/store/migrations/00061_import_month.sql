-- +goose Up

-- The period of a user who selects nothing was a month, and is now a year. The
-- accounts that exist keep their month. These two networks have no old messages.
-- +goose StatementBegin
CREATE FUNCTION with_month(options jsonb, owner text) RETURNS jsonb LANGUAGE sql AS $$
    SELECT options || jsonb_build_object('networkRules', coalesce(options -> 'networkRules', '{}') || jsonb_object_agg(
        network, coalesce(options #> ARRAY['networkRules', network], '{}') || '{"importDays": 30}'
    ))
    FROM (SELECT DISTINCT network FROM account WHERE owner_id = owner AND network NOT IN ('signal', 'googlechat')) AS networks
    WHERE coalesce(options #>> ARRAY['networkRules', network, 'importDays'], '0') = '0'
    HAVING count(*) > 0
$$;
-- +goose StatementEnd
UPDATE settings SET options = coalesce(with_month(options, owner_id), options);
UPDATE settings_version SET options = coalesce(with_month(options, owner_id), options);
DROP FUNCTION with_month;

-- +goose Down
-- +goose StatementBegin
CREATE FUNCTION without_month(options jsonb) RETURNS jsonb LANGUAGE sql AS $$
    SELECT options || jsonb_build_object('networkRules', jsonb_object_agg(
        network, CASE WHEN rule ->> 'importDays' = '30' THEN rule - 'importDays' ELSE rule END
    ))
    FROM jsonb_each(options -> 'networkRules') AS rules (network, rule)
    HAVING count(*) > 0
$$;
-- +goose StatementEnd
UPDATE settings SET options = coalesce(without_month(options), options);
UPDATE settings_version SET options = coalesce(without_month(options), options);
DROP FUNCTION without_month;
