CREATE TABLE import_file_cards (
    import_file_id bigint NOT NULL REFERENCES import_files(id) ON DELETE RESTRICT,
    research_card_id integer NOT NULL REFERENCES research_cards(id) ON DELETE RESTRICT,
    position integer NOT NULL CHECK (position > 0),
    PRIMARY KEY (import_file_id, research_card_id),
    UNIQUE (import_file_id, position)
);
CREATE INDEX ix_import_file_cards_card ON import_file_cards(research_card_id);
INSERT INTO import_file_cards (import_file_id, research_card_id, position)
SELECT id, research_card_id, 1 FROM import_files WHERE research_card_id IS NOT NULL;

UPDATE import_files f SET status = 'validated'
FROM import_batches b WHERE b.id = f.import_batch_id AND b.mode = 'validate_only'
AND f.status = 'created' AND f.research_card_id IS NULL;

CREATE TABLE generated_document_cards (
    generated_document_id bigint NOT NULL REFERENCES generated_documents(id) ON DELETE RESTRICT,
    research_card_id integer NOT NULL REFERENCES research_cards(id) ON DELETE RESTRICT,
    position integer NOT NULL CHECK (position > 0),
    PRIMARY KEY (generated_document_id, research_card_id),
    UNIQUE (generated_document_id, position)
);
CREATE INDEX ix_generated_document_cards_card ON generated_document_cards(research_card_id);

-- Older batch documents already list every selected card in generation_metadata.
INSERT INTO generated_document_cards (generated_document_id, research_card_id, position)
SELECT d.id, selected.id::integer, selected.ordinality::integer
FROM generated_documents d CROSS JOIN LATERAL jsonb_array_elements_text(
    CASE WHEN jsonb_typeof(d.generation_metadata->'card_ids') = 'array' THEN d.generation_metadata->'card_ids'
         WHEN d.research_card_id IS NOT NULL THEN jsonb_build_array(d.research_card_id) ELSE '[]'::jsonb END
) WITH ORDINALITY AS selected(id, ordinality);
UPDATE generated_documents d SET research_card_id = NULL
WHERE EXISTS (SELECT 1 FROM generated_document_cards link WHERE link.generated_document_id = d.id AND link.position > 1);
