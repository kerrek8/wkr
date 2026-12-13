-- name: CreateCardMethod :one
INSERT INTO research_card_methods (research_card_id, method_id, note)
VALUES (sqlc.arg('research_card_id')::int, sqlc.arg('method_id')::int, NULLIF(sqlc.arg('note')::text, ''))
RETURNING id;

-- name: GetSampleContext :one
SELECT fs.research_card_id, st.code AS status
FROM fish_samples fs
JOIN research_cards c ON c.id = fs.research_card_id
JOIN card_statuses st ON st.id = c.status_id
WHERE fs.id = $1;

-- name: CreateParasitologyFinding :one
INSERT INTO parasitology_findings (
    fish_sample_id, parasite_id, localization_id, infected_count,
    extensity_percent, intensity_mean, amplitude_min, amplitude_max,
    abundance_index, average_number
)
VALUES (
    sqlc.arg('fish_sample_id')::int,
    sqlc.arg('parasite_id')::int,
    sqlc.narg('localization_id')::int,
    sqlc.narg('infected_count')::int,
    sqlc.narg('extensity_percent')::numeric,
    sqlc.narg('intensity_mean')::numeric,
    sqlc.narg('amplitude_min')::int,
    sqlc.narg('amplitude_max')::int,
    sqlc.narg('abundance_index')::numeric,
    sqlc.narg('average_number')::numeric
)
RETURNING id;

-- name: UpdateSample :execresult
UPDATE fish_samples
SET fish_age = COALESCE(sqlc.narg('fish_age')::text, fish_age),
    sanitary_status_id = COALESCE(sqlc.narg('sanitary_status_id')::int, sanitary_status_id),
    examined_count = COALESCE(sqlc.narg('examined_count')::int, examined_count),
    sample_weight_or_size = COALESCE(sqlc.narg('sample_weight_or_size')::text, sample_weight_or_size),
    parasites_in_muscles_absent = COALESCE(sqlc.narg('parasites_in_muscles_absent')::bool, parasites_in_muscles_absent),
    note = COALESCE(sqlc.narg('note')::text, note),
    updated_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg('id')::int;
