-- Refuse incompatible stored vectors. Re-index those sources with the local
-- 384-dimensional model before deployment; never truncate, pad, or delete them.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM document_embeddings WHERE vector_dims(embedding) <> 384) THEN
        RAISE EXCEPTION 'embedding_dimension_mismatch: document_embeddings must be explicitly re-indexed with a 384-dimensional local model before migration'
            USING ERRCODE = '22023';
    END IF;
END
$$;

DROP INDEX ix_document_embeddings_vector;
ALTER TABLE document_embeddings ALTER COLUMN embedding TYPE vector(384) USING embedding::vector(384);
ALTER TABLE document_embeddings
    ADD COLUMN attachment_id bigint,
    ADD CONSTRAINT fk_document_embeddings_attachment
        FOREIGN KEY (attachment_id) REFERENCES attachments (id) ON DELETE RESTRICT,
    DROP CONSTRAINT ck_document_embeddings_single_source;
ALTER TABLE document_embeddings
    ADD CONSTRAINT ck_document_embeddings_single_source CHECK (
        num_nonnulls(research_card_id, generated_document_id, attachment_id) = 1
    );

-- NULL sources must not collide with chunks belonging to other source kinds.
DROP INDEX uq_document_embeddings_card_chunk;
DROP INDEX uq_document_embeddings_document_chunk;
CREATE UNIQUE INDEX uq_document_embeddings_card_chunk
    ON document_embeddings (research_card_id, chunk_number) WHERE research_card_id IS NOT NULL;
CREATE UNIQUE INDEX uq_document_embeddings_document_chunk
    ON document_embeddings (generated_document_id, chunk_number) WHERE generated_document_id IS NOT NULL;
CREATE UNIQUE INDEX uq_document_embeddings_attachment_chunk
    ON document_embeddings (attachment_id, chunk_number) WHERE attachment_id IS NOT NULL;
CREATE INDEX ix_document_embeddings_vector
    ON document_embeddings USING ivfflat (embedding vector_cosine_ops) WITH (lists = 100);

ALTER TABLE ai_prompt_versions DROP CONSTRAINT ai_prompt_versions_operation_type_check;
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_operation_type_check;
-- Rename the retired document-analysis operation, retaining request/prompt IDs.
UPDATE ai_prompt_versions SET operation_type = 'ner'
WHERE operation_type NOT IN ('llm_conclusion_draft', 'natural_language_search', 'ner', 'embedding', 'rag');
UPDATE ai_requests SET operation_type = 'ner'
WHERE operation_type NOT IN ('llm_conclusion_draft', 'natural_language_search', 'ner', 'embedding', 'rag');
ALTER TABLE ai_prompt_versions ADD CONSTRAINT ai_prompt_versions_operation_type_check CHECK (
    operation_type IN ('llm_conclusion_draft', 'natural_language_search', 'ner', 'embedding', 'rag')
);
ALTER TABLE ai_requests ADD CONSTRAINT ai_requests_operation_type_check CHECK (
    operation_type IN ('llm_conclusion_draft', 'natural_language_search', 'ner', 'embedding', 'rag')
);

UPDATE ai_prompt_versions SET is_active = false, updated_at = CURRENT_TIMESTAMP
WHERE is_active;
INSERT INTO ai_prompt_versions (operation_type, version, model_name, prompt_or_pipeline, is_active)
VALUES
    ('llm_conclusion_draft', 'conclusion-draft-v2', NULL,
        'Generate a source-constrained conclusion draft from authorized card data and verified snippets.', true),
    ('natural_language_search', 'nl-search-v2', NULL,
        'Translate a natural-language query into whitelisted card filters; never produce SQL.', true),
    ('ner', 'document-ner-v1', 'Davlan/xlm-roberta-base-ner-hrl',
        'Extract document text locally, identify entities locally, and embed bounded text chunks locally.', true),
    ('embedding', 'embedding-v1', 'sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2',
        'Encode bounded text locally as finite 384-dimensional sentence embeddings; authorized cosine retrieval uses retrieval-v1.', true),
    ('rag', 'rag-v2', NULL,
        'Answer only from backend-authorized retrieved chunks and cite only their verified source IDs.', true)
ON CONFLICT (operation_type, version) DO UPDATE
SET model_name = EXCLUDED.model_name, prompt_or_pipeline = EXCLUDED.prompt_or_pipeline,
    is_active = true, updated_at = CURRENT_TIMESTAMP;

COMMENT ON TABLE document_embeddings IS 'Векторное представление карточки, документа или вложения';
COMMENT ON COLUMN document_embeddings.embedding IS 'Локальный вектор pgvector размерности 384';
