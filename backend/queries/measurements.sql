-- name: CreateMeasurement :one
INSERT INTO indicator_measurements (
    fish_sample_id, indicator_id, value_qualifier, numeric_value,
    text_value, boolean_value, uncertainty_value, raw_display_value
)
VALUES (
    sqlc.arg('fish_sample_id')::int,
    sqlc.arg('indicator_id')::int,
    COALESCE(NULLIF(sqlc.arg('value_qualifier')::text, ''), 'exact'),
    sqlc.narg('numeric_value')::numeric,
    sqlc.narg('text_value')::text,
    sqlc.narg('boolean_value')::bool,
    sqlc.narg('uncertainty_value')::numeric,
    sqlc.narg('raw_display_value')::text
)
RETURNING id;
