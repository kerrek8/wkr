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
        'file_name', COALESCE(gd.document_number, c.card_number)) AS provenance
FROM document_embeddings e
LEFT JOIN generated_documents gd ON gd.id = e.generated_document_id
JOIN research_cards c ON c.id = COALESCE(e.research_card_id, gd.research_card_id)
JOIN users owner ON owner.id = c.created_by
WHERE (sqlc.arg('role')::varchar = 'admin'
    OR (sqlc.arg('role')::varchar = 'researcher' AND c.created_by = sqlc.arg('user_id')::integer)
    OR (sqlc.arg('role')::varchar = 'lab_manager' AND owner.department_id = sqlc.arg('department_id')::integer))
  AND (sqlc.arg('card_id')::integer = 0 OR c.id = sqlc.arg('card_id')::integer)
  AND e.model_name = sqlc.arg('model_name')::varchar
  AND e.pipeline_version = sqlc.arg('pipeline_version')::varchar
  AND e.source_text IS NOT NULL AND btrim(e.source_text) <> ''
ORDER BY e.embedding <=> sqlc.arg('query_vector')::text::vector(384), e.id
LIMIT LEAST(20, GREATEST(1, sqlc.arg('result_limit')::integer));

-- name: ListVisibleCardEmbeddingSources :many
SELECT e.id, ('chunk:' || e.id::text)::text AS source_id, c.id AS research_card_id,
    e.generated_document_id, e.chunk_number,
    COALESCE(e.source_text, '')::text AS source_text, COALESCE(e.content_hash, '')::text AS content_hash,
    e.model_name, e.pipeline_version,
    jsonb_build_object('source_id', 'chunk:' || e.id::text, 'research_card_id', c.id,
        'generated_document_id', e.generated_document_id, 'chunk_number', e.chunk_number,
        'content_hash', e.content_hash, 'model_name', e.model_name,
        'pipeline_version', e.pipeline_version,
        'file_name', COALESCE(gd.document_number, c.card_number)) AS provenance
FROM document_embeddings e
LEFT JOIN generated_documents gd ON gd.id = e.generated_document_id
JOIN research_cards c ON c.id = COALESCE(e.research_card_id, gd.research_card_id)
JOIN users owner ON owner.id = c.created_by
WHERE c.id = sqlc.arg('card_id')::integer
  AND (sqlc.arg('role')::varchar = 'admin'
    OR (sqlc.arg('role')::varchar = 'researcher' AND c.created_by = sqlc.arg('user_id')::integer)
    OR (sqlc.arg('role')::varchar = 'lab_manager' AND owner.department_id = sqlc.arg('department_id')::integer))
  AND e.model_name = sqlc.arg('model_name')::varchar
  AND e.pipeline_version = sqlc.arg('pipeline_version')::varchar
  AND e.source_text IS NOT NULL AND btrim(e.source_text) <> ''
ORDER BY e.id
LIMIT LEAST(20, GREATEST(1, sqlc.arg('result_limit')::integer));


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
