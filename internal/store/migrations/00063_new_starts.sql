-- +goose Up

-- A new user starts with a summary by the assistant and with buttons on the
-- notifications. A user from before keeps "Never", "None", and the list of names.
-- The badge counts a failed workflow, so "Everything" and "Nothing" also set it.
-- +goose StatementBegin
CREATE FUNCTION with_old_starts(options jsonb) RETURNS jsonb LANGUAGE sql AS $$
    SELECT options || jsonb_build_object('notifications', news
        || CASE WHEN news ? 'summaryMinutes' THEN '{}' ELSE '{"noSummary": true}' END::jsonb
        || CASE WHEN news ? 'summaryByAssistant' THEN '{}' ELSE '{"summaryByNames": true}' END::jsonb
        || CASE WHEN news ? 'buttons' THEN '{}' ELSE '{"noButtons": true}' END::jsonb
        || CASE WHEN news -> 'ways' ? 'workflow' AND NOT news #> '{ways,workflow}' ? 'badge'
            THEN jsonb_build_object('ways', jsonb_set(news -> 'ways', '{workflow,badge}', coalesce(news #> '{ways,workflow,banner}', 'false')))
            ELSE '{}' END::jsonb)
    FROM coalesce(options -> 'notifications', '{}') AS news
$$;
-- +goose StatementEnd
UPDATE settings SET options = with_old_starts(options), base_options = with_old_starts(base_options);
UPDATE settings_version SET options = with_old_starts(options);
UPDATE profile SET options = with_old_starts(options);
DROP FUNCTION with_old_starts;

-- +goose Down
-- +goose StatementBegin
CREATE FUNCTION without_starts(options jsonb) RETURNS jsonb LANGUAGE sql AS $$
    SELECT options #- '{notifications,noSummary}' #- '{notifications,summaryByNames}' #- '{notifications,noButtons}'
$$;
-- +goose StatementEnd
UPDATE settings SET options = without_starts(options), base_options = without_starts(base_options);
UPDATE settings_version SET options = without_starts(options);
UPDATE profile SET options = without_starts(options);
DROP FUNCTION without_starts;
