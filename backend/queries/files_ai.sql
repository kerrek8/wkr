-- name: CreateAIRequest :one
INSERT INTO ai_requests (requested_by, operation_type, status, model_name, prompt_version_id, input_metadata)
VALUES (sqlc.arg('requested_by')::integer, sqlc.arg('operation_type')::varchar, 'running', sqlc.arg('model_name')::varchar, sqlc.narg('prompt_version_id')::bigint, sqlc.arg('input_metadata')::jsonb)
RETURNING id;

-- name: FailAIRequest :exec
UPDATE ai_requests
SET status = 'failed', finished_at = CURRENT_TIMESTAMP, failure_code = sqlc.arg('failure_code')::varchar, failure_message = sqlc.arg('failure_message')::text
WHERE id = sqlc.arg('id')::bigint AND status IN ('queued', 'running');

-- name: SucceedAIRequest :exec
UPDATE ai_requests
SET status = 'succeeded', finished_at = CURRENT_TIMESTAMP
WHERE id = sqlc.arg('id')::bigint AND status IN ('queued', 'running');

-- name: CreateAIResult :exec
INSERT INTO ai_results (ai_request_id, status, result_json, model_name, pipeline_version, source_references, error_code, error_message)
VALUES (sqlc.arg('ai_request_id')::bigint, sqlc.arg('status')::varchar, sqlc.arg('result_json')::jsonb, sqlc.arg('model_name')::varchar, sqlc.arg('pipeline_version')::varchar, sqlc.arg('source_references')::jsonb, sqlc.narg('error_code')::varchar, sqlc.narg('error_message')::text);


-- name: RetrieveVisibleEmbeddings :many
SELECT e.id, ('chunk:' || e.id::text)::text AS source_id, c.id AS research_card_id,
    e.generated_document_id, e.chunk_number,
    COALESCE(e.source_text, '')::text AS source_text, COALESCE(e.content_hash, '')::text AS content_hash,
    e.model_name, e.pipeline_version,
    (e.embedding <=> sqlc.arg('query_vector')::text::vector(384))::double precision AS distance,
    jsonb_build_object('source_id', 'chunk:' || e.id::text, 'research_card_id', c.id,
        'generated_document_id', e.generated_document_id, 'chunk_number', e.chunk_number,
        'content_hash', e.content_hash, 'model_name', e.model_name,
        'pipeline_version', e.pipeline_version, 'retrieval_pipeline_version', 'retrieval-v1',
        'file_name', c.card_number) AS provenance
FROM document_embeddings e
JOIN research_cards c ON c.id = e.research_card_id
JOIN users owner ON owner.id = c.created_by AND owner.is_active
WHERE (sqlc.arg('role')::varchar = 'admin'
    OR (sqlc.arg('role')::varchar = 'researcher' AND c.created_by = sqlc.arg('user_id')::integer)
    OR (sqlc.arg('role')::varchar = 'lab_manager' AND owner.department_id = sqlc.arg('department_id')::integer))
  AND (sqlc.arg('card_id')::integer = 0 OR c.id = sqlc.arg('card_id')::integer)
  AND e.model_name = sqlc.arg('model_name')::varchar
  AND e.pipeline_version = sqlc.arg('pipeline_version')::varchar
  AND e.source_text IS NOT NULL AND btrim(e.source_text) <> ''
-- Use exact ranking: an approximate ivfflat scan can exhaust its lists before
-- finding the next authorized, current card.
ORDER BY (e.embedding <=> sqlc.arg('query_vector')::text::vector(384)) + 0, e.id
LIMIT LEAST(20, GREATEST(1, sqlc.arg('result_limit')::integer))
OFFSET sqlc.arg('result_offset')::bigint;

-- name: ListVisibleCardEmbeddingSources :many
SELECT e.id, ('chunk:' || e.id::text)::text AS source_id, c.id AS research_card_id,
    e.generated_document_id, e.chunk_number,
    COALESCE(e.source_text, '')::text AS source_text, COALESCE(e.content_hash, '')::text AS content_hash,
    e.model_name, e.pipeline_version,
    jsonb_build_object('source_id', 'chunk:' || e.id::text, 'research_card_id', c.id,
        'generated_document_id', e.generated_document_id, 'chunk_number', e.chunk_number,
        'content_hash', e.content_hash, 'model_name', e.model_name,
        'pipeline_version', e.pipeline_version,
        'file_name', c.card_number) AS provenance
FROM document_embeddings e
JOIN research_cards c ON c.id = e.research_card_id
JOIN users owner ON owner.id = c.created_by AND owner.is_active
WHERE c.id = sqlc.arg('card_id')::integer
  AND (sqlc.arg('role')::varchar = 'admin'
    OR (sqlc.arg('role')::varchar = 'researcher' AND c.created_by = sqlc.arg('user_id')::integer)
    OR (sqlc.arg('role')::varchar = 'lab_manager' AND owner.department_id = sqlc.arg('department_id')::integer))
  AND e.model_name = sqlc.arg('model_name')::varchar
  AND e.pipeline_version = sqlc.arg('pipeline_version')::varchar
ORDER BY e.chunk_number
LIMIT sqlc.arg('result_limit')::integer;

-- name: LockCardForAIIndex :one
SELECT c.id
FROM research_cards c JOIN users owner ON owner.id=c.created_by AND owner.is_active
WHERE c.id=sqlc.arg('card_id')::integer
  AND (sqlc.arg('role')::varchar = 'admin'
    OR (sqlc.arg('role')::varchar = 'researcher' AND c.created_by = sqlc.arg('user_id')::integer)
    OR (sqlc.arg('role')::varchar = 'lab_manager' AND owner.department_id = sqlc.arg('department_id')::integer))
FOR UPDATE OF c;

-- name: GetCardIndexLabels :one
-- Human-readable labels for references returned only as IDs by GetCardJSON.
WITH samples AS (SELECT id, fish_species_id, sanitary_status_id FROM fish_samples WHERE research_card_id=$1)
SELECT jsonb_build_object(
    'fish_codes', (SELECT jsonb_object_agg(s.id, f.code) FROM samples s JOIN fish_species f ON f.id=s.fish_species_id),
    'statuses', (SELECT jsonb_object_agg(s.id, st.name) FROM samples s JOIN sanitary_statuses st ON st.id=s.sanitary_status_id),
    'localizations', (SELECT jsonb_object_agg(p.id, l.name) FROM samples s
        JOIN parasitology_findings p ON p.fish_sample_id=s.id JOIN organ_localizations l ON l.id=p.localization_id),
    'units', (SELECT jsonb_object_agg(m.id, COALESCE(u.symbol, u.name)) FROM samples s
        JOIN indicator_measurements m ON m.fish_sample_id=s.id JOIN indicator_definitions i ON i.id=m.indicator_id
        JOIN units u ON u.id=i.unit_id)
)::jsonb AS labels;


-- name: GetActiveAIPromptVersion :one
SELECT id, version, model_name, prompt_or_pipeline
FROM ai_prompt_versions
WHERE operation_type = sqlc.arg('operation_type')::varchar AND is_active;

-- name: CreateAIAudit :exec
INSERT INTO audit_logs (actor_user_id, action, entity_name, entity_id, request_correlation_id, metadata)
VALUES (sqlc.arg('actor_user_id')::integer, 'ai_operation', 'ai_requests', sqlc.arg('ai_request_id')::bigint::text,
    sqlc.arg('request_correlation_id')::varchar, sqlc.arg('metadata')::jsonb);

-- name: DeleteResearchCardEmbeddings :exec
DELETE FROM document_embeddings
WHERE research_card_id = sqlc.arg('research_card_id')::integer;

-- name: CreateResearchCardEmbedding :exec
INSERT INTO document_embeddings (
    research_card_id, chunk_number, content_hash, source_text, embedding, model_name, pipeline_version
)
VALUES (
    sqlc.arg('research_card_id')::integer,
    sqlc.arg('chunk_number')::integer,
    sqlc.arg('content_hash')::varchar,
    sqlc.arg('source_text')::text,
    sqlc.arg('embedding')::text::vector(384),
    sqlc.arg('model_name')::varchar,
    sqlc.arg('pipeline_version')::varchar
);
