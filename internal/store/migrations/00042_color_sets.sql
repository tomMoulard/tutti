-- +goose Up

-- A set of colors was a copy of its colors. It is now the name of the set, so
-- the set that a user selected stays selected.
UPDATE settings
SET options = (options - 'colors') || jsonb_build_object('colorSet', old.name)
FROM (VALUES
    ('COLOR_SET_SEPIA', '{"background": "#FBF5E9", "list": "#F3EAD7", "text": "#3B2F22", "myMessages": "#6B4A2B", "highlight": "#F0B429"}'::jsonb),
    ('COLOR_SET_OCEAN', '{"background": "#F5FAFD", "list": "#E6F1F8", "text": "#0F2B3D", "myMessages": "#0B5C8A", "highlight": "#FFC94D"}'),
    ('COLOR_SET_FOREST', '{"background": "#F6FAF5", "list": "#E7F0E4", "text": "#1B2E1F", "myMessages": "#2C6239", "highlight": "#FFD84D"}'),
    ('COLOR_SET_ROSE', '{"background": "#FFF8FA", "list": "#FBEAF0", "text": "#3A1A27", "myMessages": "#A03060", "highlight": "#FFD166"}'),
    ('COLOR_SET_MIDNIGHT', '{"background": "#0F1626", "list": "#0A101D", "text": "#E8EDF7", "myMessages": "#3D63C9", "highlight": "#FFD84D"}'),
    ('COLOR_SET_PLUM', '{"background": "#1D1424", "list": "#150E1B", "text": "#F2EAF7", "myMessages": "#8A4FB3", "highlight": "#FFCF5C"}')
) AS old (name, colors)
WHERE settings.options -> 'colors' = old.colors;

-- Two of the destination colors have a new value.
UPDATE settings SET options = jsonb_set(options, '{colors,highlight}', '"#8FC7FF"')
WHERE options #>> '{colors,highlight}' = '#8EC5FF';
UPDATE settings SET options = jsonb_set(options, '{colors,highlight}', '"#FFB37A"')
WHERE options #>> '{colors,highlight}' = '#FFB07A';

-- +goose Down
UPDATE settings SET options = options - 'colorSet';
