-- name: NextTemplateVersion :one
SELECT COALESCE(max(version_number),0)+1 AS version FROM document_templates WHERE template_type=$1;

-- name: DeactivateTemplates :exec
UPDATE document_templates SET is_active=false,updated_at=CURRENT_TIMESTAMP WHERE template_type=$1;

-- name: CreateTemplate :one
INSERT INTO document_templates (template_type,version_number,file_name,content_type,content,sha256_hash,is_active,created_by)
VALUES ($1,$2,$3,$4,$5,$6,true,$7) RETURNING id::bigint;

-- name: ListTemplates :many
SELECT id::bigint AS id,template_type AS template_type,version_number AS version_number,file_name AS file_name,sha256_hash AS sha256_hash,is_active AS is_active,created_at AS created_at
FROM document_templates ORDER BY template_type,version_number DESC;

-- name: GetActiveTemplate :one
SELECT id,content,content_type FROM document_templates
WHERE template_type=$1 AND is_active ORDER BY version_number DESC LIMIT 1;

-- name: CreateGeneratedDocument :one
WITH inserted AS (
    INSERT INTO generated_documents (research_card_id,template_id,document_number,document_date,content_type,content,sha256_hash,generated_by,generation_metadata)
    VALUES (CASE WHEN jsonb_array_length(sqlc.arg('card_ids')::jsonb) = 1 THEN sqlc.arg('research_card_id')::int ELSE NULL END,
            sqlc.arg('template_id'),sqlc.arg('document_number'),CURRENT_DATE,sqlc.arg('content_type'),sqlc.arg('content'),
            sqlc.arg('sha256_hash'),sqlc.arg('generated_by'),sqlc.arg('generation_metadata')) RETURNING id
), links AS (
    INSERT INTO generated_document_cards (generated_document_id,research_card_id,position)
    SELECT inserted.id, ids.value::int, ids.ordinality::int FROM inserted,
    jsonb_array_elements_text(sqlc.arg('card_ids')::jsonb) WITH ORDINALITY AS ids(value, ordinality)
    RETURNING generated_document_id
)
SELECT id FROM inserted WHERE EXISTS (SELECT 1 FROM links WHERE links.generated_document_id = inserted.id);

-- name: GetGeneratedDocument :one
SELECT d.research_card_id AS research_card_id,d.document_number AS document_number,d.content_type AS content_type,d.content AS content
FROM generated_documents d
WHERE d.id=sqlc.arg('id')::bigint
AND EXISTS (SELECT 1 FROM generated_document_cards link WHERE link.generated_document_id = d.id)
AND NOT EXISTS (
  SELECT 1 FROM generated_document_cards link
  LEFT JOIN research_cards c ON c.id = link.research_card_id
  LEFT JOIN users owner ON owner.id = c.created_by
  WHERE link.generated_document_id = d.id AND (
    c.id IS NULL OR (sqlc.arg('role')::text <> 'admin' AND NOT (
      (sqlc.arg('role')::text='researcher' AND c.created_by=sqlc.arg('user_id')::int)
      OR (sqlc.arg('role')::text='lab_manager' AND owner.department_id=sqlc.arg('department_id')::int)
    ))
  )
);

-- name: GetDocumentCard :one
SELECT c.card_number AS card_number,c.title AS title,COALESCE(c.catch_period_text,'') AS catch_period_text,COALESCE(c.catch_date_start::text,'')::varchar AS catch_date_start,COALESCE(c.catch_date_end::text,'')::varchar AS catch_date_end,COALESCE(c.analysis_date_start::text,'')::varchar AS analysis_date_start,COALESCE(c.analysis_date_end::text,'')::varchar AS analysis_date_end,COALESCE(c.conclusion,'') AS conclusion,rt.name AS research_type,wb.name AS water_body,st.code AS status,COALESCE(z.code,'')::varchar AS zone,COALESCE(c.clinical_summary,'') AS clinical_summary,COALESCE(methods.names,'')::text AS methods,COALESCE(import_card.value,'{}'::jsonb) AS import_card
FROM research_cards c
JOIN research_types rt ON rt.id=c.research_type_id
JOIN water_bodies wb ON wb.id=c.water_body_id
JOIN card_statuses st ON st.id=c.status_id
LEFT JOIN zones z ON z.id=wb.zone_id
LEFT JOIN LATERAL (
    SELECT string_agg(rm.name, ', ' ORDER BY rcm.id) AS names
    FROM research_card_methods rcm
    JOIN research_methods rm ON rm.id=rcm.method_id
    WHERE rcm.research_card_id=c.id
) methods ON true
LEFT JOIN LATERAL (
    SELECT f.result->'cards'->(ifc.position-1) AS value
    FROM import_file_cards ifc
    JOIN import_files f ON f.id=ifc.import_file_id
    WHERE ifc.research_card_id=c.id AND f.result->>'profile'='protocol'
    ORDER BY ifc.import_file_id
    LIMIT 1
) import_card ON true
WHERE c.id=$1;

-- name: ListDocumentSamples :many
SELECT fs.id AS id,COALESCE(f.common_name,'') AS fish_species,COALESCE(f.code,'') AS fish_code,COALESCE(fs.fish_age,'') AS fish_age,fs.examined_count AS examined_count,COALESCE(fs.sample_weight_or_size,'') AS weight,COALESCE(fs.note,'') AS note,COALESCE(ss.name,'') AS sanitary
FROM fish_samples fs
JOIN fish_species f ON f.id=fs.fish_species_id
LEFT JOIN sanitary_statuses ss ON ss.id=fs.sanitary_status_id
WHERE fs.research_card_id=$1 ORDER BY fs.id;

-- name: ListDocumentMeasurementsForCard :many
SELECT fs.id AS fish_sample_id,im.id AS id,COALESCE(i.code,'') AS code,COALESCE(i.name,'') AS name,im.value_qualifier AS qualifier,COALESCE(im.numeric_value::text,'')::varchar AS numeric_value,COALESCE(im.text_value,'') AS text_value,COALESCE(im.boolean_value::text,'')::varchar AS boolean_value,COALESCE(im.raw_display_value,'') AS raw_display_value
FROM fish_samples fs
JOIN indicator_measurements im ON im.fish_sample_id=fs.id
JOIN indicator_definitions i ON i.id=im.indicator_id
WHERE fs.research_card_id=$1 ORDER BY fs.id,im.id;

-- name: ListDocumentFindingsForCard :many
SELECT fs.id AS fish_sample_id,pf.id AS id,COALESCE(p.code,'') AS code,COALESCE(p.name,'') AS name,COALESCE(ol.id::text,'')::varchar AS localization_id,COALESCE(ol.name,'') AS localization,COALESCE(pf.infected_count::text,'')::varchar AS infected_count,COALESCE(pf.extensity_percent::text,'')::varchar AS extensity_percent,COALESCE(pf.intensity_mean::text,'')::varchar AS intensity_mean,COALESCE(pf.amplitude_min::text,'')::varchar AS amplitude_min,COALESCE(pf.amplitude_max::text,'')::varchar AS amplitude_max,COALESCE(pf.abundance_index::text,'')::varchar AS abundance_index,COALESCE(pf.average_number::text,'')::varchar AS average_number
FROM fish_samples fs
JOIN parasitology_findings pf ON pf.fish_sample_id=fs.id
JOIN parasites p ON p.id=pf.parasite_id
LEFT JOIN organ_localizations ol ON ol.id=pf.localization_id
WHERE fs.research_card_id=$1 ORDER BY fs.id,pf.id;

-- name: CreateImportBatch :one
INSERT INTO import_batches (started_by,mode,status) VALUES ($1,$2,'running') RETURNING id;

-- name: LockImportFileHash :exec
SELECT pg_advisory_xact_lock(hashtextextended('vniro-import-file:' || $1, 0));

-- name: ImportFileExists :one
SELECT EXISTS (
    SELECT 1
    FROM import_files
    WHERE sha256_hash = $2
      AND (sqlc.arg(exclude_file_id)::bigint = 0 OR id <> sqlc.arg(exclude_file_id))
      AND (
          import_batch_id = $1
          OR (sqlc.arg(mode)::text = 'direct_write' AND status = 'created')
      )
);

-- name: CreateSkippedImportFile :exec
INSERT INTO import_files (import_batch_id,file_name,file_size_bytes,sha256_hash,content,status,result)
VALUES ($1,$2,$3,$4,$5,'skipped',$6);
-- name: MarkSkippedImportFile :exec
UPDATE import_files
SET status = 'skipped', error_count = 0, result = $2, updated_at = CURRENT_TIMESTAMP
WHERE id = $1;

-- name: CreateProcessingImportFile :one
INSERT INTO import_files (import_batch_id,file_name,file_size_bytes,sha256_hash,content,status)
VALUES ($1,$2,$3,$4,$5,'processing') RETURNING id;

-- name: CreateRejectedImportFile :one
INSERT INTO import_files (import_batch_id,file_name,file_size_bytes,status,error_count,result)
VALUES ($1,$2,$3,'error',1,$4) RETURNING id;

-- name: CreateFileImportError :exec
INSERT INTO import_errors (import_file_id,error_code,message,details)
VALUES ($1,$2,$3,$4);

-- name: MarkImportFileError :exec
UPDATE import_files SET status='error',error_count=1,result=$2 WHERE id=$1;

-- name: CreateImportError :exec
INSERT INTO import_errors (import_file_id,error_code,message,document_path,details)
VALUES ($1,$2,$3,'word/document.xml',$4);

-- name: MarkValidatedImportFile :exec
UPDATE import_files SET status='validated',result=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1;

-- name: CreateImportedCard :one
INSERT INTO research_cards (card_number,research_type_id,water_body_id,status_id,created_by,title,catch_period_text,catch_date_start,catch_date_end,analysis_date_start,analysis_date_end,clinical_summary,conclusion)
VALUES (sqlc.arg('card_number')::varchar,sqlc.arg('research_type_id')::int,sqlc.arg('water_body_id')::int,(SELECT id FROM card_statuses WHERE code='draft'),sqlc.arg('created_by')::int,sqlc.arg('title')::varchar,NULLIF(sqlc.arg('catch_period_text')::text,''),NULLIF(sqlc.arg('catch_date_start')::text,'')::date,NULLIF(sqlc.arg('catch_date_end')::text,'')::date,NULLIF(sqlc.arg('analysis_date_start')::text,'')::date,NULLIF(sqlc.arg('analysis_date_end')::text,'')::date,NULLIF(sqlc.arg('clinical_summary')::text,''),NULLIF(sqlc.arg('conclusion')::text,'')) RETURNING id;
 
-- name: LinkImportedCard :exec
INSERT INTO import_file_cards (import_file_id, research_card_id, position) VALUES ($1,$2,$3);

-- name: FindFishSpecies :one
SELECT id FROM fish_species WHERE lower(code)=lower($1) OR lower(common_name)=lower($1) ORDER BY id LIMIT 1;

-- name: CreateImportedSample :one
INSERT INTO fish_samples (research_card_id,fish_species_id,fish_age,examined_count,sample_weight_or_size,parasites_in_muscles_absent,note)
VALUES (sqlc.arg('research_card_id')::int,sqlc.arg('fish_species_id')::int,NULLIF(sqlc.arg('fish_age')::text,''),sqlc.narg('examined_count')::int,NULLIF(sqlc.arg('sample_weight_or_size')::text,''),sqlc.arg('parasites_in_muscles_absent')::bool,NULLIF(sqlc.arg('note')::text,'')) RETURNING id;

-- name: MarkCreatedImportFile :exec
UPDATE import_files SET status='created',research_card_id=$2,result=$3 WHERE id=$1;

-- name: FinishImportBatch :exec
UPDATE import_batches SET status=$2,finished_at=CURRENT_TIMESTAMP,summary=$3 WHERE id=$1;

-- name: GetImportBatch :one
SELECT started_by AS started_by,status AS status,mode AS mode,COALESCE(summary,'{}'::jsonb) AS summary FROM import_batches WHERE id=$1;
-- name: ListImportFiles :many
SELECT id AS id,file_name AS file_name,file_size_bytes AS file_size_bytes,COALESCE(sha256_hash,'')::varchar AS sha256_hash,status AS status,research_card_id AS research_card_id,error_count AS error_count,COALESCE(result,'{}'::jsonb) AS result
FROM import_files WHERE import_batch_id=$1 ORDER BY id;

-- name: ListImportErrors :many
SELECT id AS id,error_code AS error_code,message AS message,document_path AS document_path,COALESCE(details,'{}'::jsonb) AS details
FROM import_errors WHERE import_file_id=$1 ORDER BY id;

-- name: ListAuditLogs :many
SELECT a.id AS id,a.actor_user_id AS actor_user_id,a.action AS action,a.entity_name AS entity_name,a.entity_id AS entity_id,a.occurred_at AS occurred_at,COALESCE(actor.full_name,'') AS actor_name,a.request_correlation_id AS request_correlation_id
FROM audit_logs a LEFT JOIN users actor ON actor.id=a.actor_user_id
ORDER BY a.occurred_at DESC, a.id DESC
LIMIT sqlc.arg('limit')::int OFFSET sqlc.arg('offset')::int;

-- name: CountAuditLogs :one
SELECT count(*)::int FROM audit_logs;
-- name: GetAuditLog :one
SELECT before_json AS before_json,after_json AS after_json
FROM audit_logs WHERE id=$1;
