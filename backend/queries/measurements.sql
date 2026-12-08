-- name: CreateMeasurement :one
INSERT INTO indicator_measurements (
    fish_sample_id, indicator_id, value_qualifier, numeric_value,
    text_value, boolean_value, uncertainty_value, raw_display_value
)
VALUES ($1, $2, COALESCE(NULLIF($3, ''), 'exact'), $4, $5, $6, $7, $8)
RETURNING id;
