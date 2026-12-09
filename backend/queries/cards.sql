-- name: CountCards :one
SELECT count(*)::int FROM research_cards c JOIN card_statuses st ON st.id=c.status_id JOIN users owner ON owner.id=c.created_by
WHERE (sqlc.arg('role')::text = '' OR sqlc.arg('role')::text = 'admin' OR (sqlc.arg('role')::text = 'researcher' AND c.created_by=sqlc.arg('user_id')::int) OR (sqlc.arg('role')::text = 'lab_manager' AND owner.department_id=sqlc.arg('department_id')::int))
  AND (sqlc.arg('status')::text = '' OR st.code=sqlc.arg('status')::text)
  AND (
    sqlc.arg('search')::text = ''
    OR c.title ILIKE '%' || sqlc.arg('search')::text || '%'
    OR c.conclusion ILIKE '%' || sqlc.arg('search')::text || '%'
    OR c.card_number ILIKE '%' || sqlc.arg('search')::text || '%'
    OR EXISTS (
      SELECT 1 FROM water_bodies search_body
      JOIN water_basins search_basin ON search_basin.id = search_body.basin_id
      LEFT JOIN zones search_zone ON search_zone.id = search_body.zone_id
      WHERE search_body.id = c.water_body_id
        AND (search_body.name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_basin.name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_zone.name ILIKE '%' || sqlc.arg('search')::text || '%')
    )
    OR EXISTS (
      SELECT 1 FROM fish_samples search_sample
      JOIN fish_species search_species ON search_species.id = search_sample.fish_species_id
      WHERE search_sample.research_card_id = c.id
        AND (search_species.common_name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_species.latin_name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_species.code ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_sample.note ILIKE '%' || sqlc.arg('search')::text || '%')
    )
  )
  AND (sqlc.arg('water_body_id')::int = 0 OR c.water_body_id = sqlc.arg('water_body_id')::int)
  AND (sqlc.arg('zone_id')::int = 0 OR EXISTS (SELECT 1 FROM water_bodies filter_body WHERE filter_body.id = c.water_body_id AND filter_body.zone_id = sqlc.arg('zone_id')::int))
  AND (sqlc.arg('fish_species_id')::int = 0 OR EXISTS (SELECT 1 FROM fish_samples filter_sample WHERE filter_sample.research_card_id = c.id AND filter_sample.fish_species_id = sqlc.arg('fish_species_id')::int))
  AND (sqlc.arg('filter_department_id')::int = 0 OR owner.department_id = sqlc.arg('filter_department_id')::int)
  AND (sqlc.arg('executor_id')::int = 0 OR c.created_by = sqlc.arg('executor_id')::int)
  AND (sqlc.arg('date_from')::text = '' OR c.catch_date_start >= NULLIF(sqlc.arg('date_from')::text,'')::date) AND (sqlc.arg('date_to')::text = '' OR c.catch_date_start <= NULLIF(sqlc.arg('date_to')::text,'')::date);

-- name: ListCards :many
SELECT c.id, c.card_number, c.title, st.code AS status, st.name AS status_name, rt.name AS research_type, wb.name AS water_body, c.updated_at
FROM research_cards c JOIN card_statuses st ON st.id=c.status_id JOIN users owner ON owner.id=c.created_by
JOIN research_types rt ON rt.id=c.research_type_id JOIN water_bodies wb ON wb.id=c.water_body_id
WHERE (sqlc.arg('role')::text = '' OR sqlc.arg('role')::text = 'admin' OR (sqlc.arg('role')::text = 'researcher' AND c.created_by=sqlc.arg('user_id')::int) OR (sqlc.arg('role')::text = 'lab_manager' AND owner.department_id=sqlc.arg('department_id')::int))
  AND (sqlc.arg('status')::text = '' OR st.code=sqlc.arg('status')::text)
  AND (
    sqlc.arg('search')::text = ''
    OR c.title ILIKE '%' || sqlc.arg('search')::text || '%'
    OR c.conclusion ILIKE '%' || sqlc.arg('search')::text || '%'
    OR c.card_number ILIKE '%' || sqlc.arg('search')::text || '%'
    OR EXISTS (
      SELECT 1 FROM water_bodies search_body
      JOIN water_basins search_basin ON search_basin.id = search_body.basin_id
      LEFT JOIN zones search_zone ON search_zone.id = search_body.zone_id
      WHERE search_body.id = c.water_body_id
        AND (search_body.name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_basin.name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_zone.name ILIKE '%' || sqlc.arg('search')::text || '%')
    )
    OR EXISTS (
      SELECT 1 FROM fish_samples search_sample
      JOIN fish_species search_species ON search_species.id = search_sample.fish_species_id
      WHERE search_sample.research_card_id = c.id
        AND (search_species.common_name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_species.latin_name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_species.code ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_sample.note ILIKE '%' || sqlc.arg('search')::text || '%')
    )
  )
  AND (sqlc.arg('water_body_id')::int = 0 OR c.water_body_id = sqlc.arg('water_body_id')::int)
  AND (sqlc.arg('zone_id')::int = 0 OR EXISTS (SELECT 1 FROM water_bodies filter_body WHERE filter_body.id = c.water_body_id AND filter_body.zone_id = sqlc.arg('zone_id')::int))
  AND (sqlc.arg('fish_species_id')::int = 0 OR EXISTS (SELECT 1 FROM fish_samples filter_sample WHERE filter_sample.research_card_id = c.id AND filter_sample.fish_species_id = sqlc.arg('fish_species_id')::int))
  AND (sqlc.arg('filter_department_id')::int = 0 OR owner.department_id = sqlc.arg('filter_department_id')::int)
  AND (sqlc.arg('executor_id')::int = 0 OR c.created_by = sqlc.arg('executor_id')::int)
  AND (sqlc.arg('date_from')::text = '' OR c.catch_date_start >= NULLIF(sqlc.arg('date_from')::text,'')::date) AND (sqlc.arg('date_to')::text = '' OR c.catch_date_start <= NULLIF(sqlc.arg('date_to')::text,'')::date)
ORDER BY c.updated_at DESC LIMIT sqlc.arg('limit')::int OFFSET sqlc.arg('offset')::int;

-- name: GetCardJSON :one
SELECT jsonb_build_object(
'id', c.id, 'card_number', c.card_number, 'title', c.title, 'research_type_id', c.research_type_id, 'research_type', rt.name, 'water_body_id', c.water_body_id, 'water_body', wb.name, 'fishing_gear_id', c.fishing_gear_id, 'status', st.code, 'status_name', st.name, 'created_by', c.created_by, 'catch_period_text', c.catch_period_text, 'catch_date_start', c.catch_date_start, 'catch_date_end', c.catch_date_end, 'analysis_date_start', c.analysis_date_start, 'analysis_date_end', c.analysis_date_end, 'clinical_summary', c.clinical_summary, 'conclusion', c.conclusion, 'review_comment', c.review_comment, 'approved_at', c.approved_at, 'created_at', c.created_at, 'updated_at', c.updated_at,
'samples', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', fs.id, 'fish_species_id', fs.fish_species_id, 'fish_species', sp.common_name, 'sanitary_status_id', fs.sanitary_status_id, 'fish_age', fs.fish_age, 'examined_count', fs.examined_count, 'sample_weight_or_size', fs.sample_weight_or_size, 'parasites_in_muscles_absent', fs.parasites_in_muscles_absent, 'note', fs.note, 'measurements', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', im.id, 'indicator_id', im.indicator_id, 'indicator', ind.name, 'value_qualifier', im.value_qualifier, 'numeric_value', im.numeric_value, 'text_value', im.text_value, 'boolean_value', im.boolean_value, 'uncertainty_value', im.uncertainty_value, 'raw_display_value', im.raw_display_value) ORDER BY im.id) FROM indicator_measurements im JOIN indicator_definitions ind ON ind.id=im.indicator_id WHERE im.fish_sample_id=fs.id),'[]'::jsonb), 'parasitology_findings', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', pf.id, 'parasite_id', pf.parasite_id, 'parasite', p.name, 'localization_id', pf.localization_id, 'infected_count', pf.infected_count, 'extensity_percent', pf.extensity_percent, 'intensity_mean', pf.intensity_mean, 'amplitude_min', pf.amplitude_min, 'amplitude_max', pf.amplitude_max, 'abundance_index', pf.abundance_index, 'average_number', pf.average_number) ORDER BY pf.id) FROM parasitology_findings pf JOIN parasites p ON p.id=pf.parasite_id WHERE pf.fish_sample_id=fs.id),'[]'::jsonb)) ORDER BY fs.id) FROM fish_samples fs JOIN fish_species sp ON sp.id=fs.fish_species_id WHERE fs.research_card_id=c.id),'[]'::jsonb),
'methods', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', rcm.id, 'method_id', rcm.method_id, 'method', rm.name, 'method_code', rm.code, 'reference_document', rm.reference_document, 'note', rcm.note) ORDER BY rcm.id) FROM research_card_methods rcm JOIN research_methods rm ON rm.id=rcm.method_id WHERE rcm.research_card_id=c.id),'[]'::jsonb),
'attachments', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', a.id, 'file_name', a.file_name, 'content_type', a.content_type, 'file_size_bytes', a.file_size_bytes, 'created_at', a.created_at) ORDER BY a.id) FROM attachments a WHERE a.research_card_id=c.id),'[]'::jsonb))
FROM research_cards c JOIN card_statuses st ON st.id=c.status_id JOIN research_types rt ON rt.id=c.research_type_id JOIN water_bodies wb ON wb.id=c.water_body_id WHERE c.id=$1;

-- name: CreateCard :one
INSERT INTO research_cards (card_number,research_type_id,water_body_id,fishing_gear_id,status_id,created_by,title,catch_period_text,catch_date_start,catch_date_end,analysis_date_start,analysis_date_end,conclusion)
VALUES (sqlc.arg('card_number')::text,sqlc.arg('research_type_id')::int,sqlc.arg('water_body_id')::int,sqlc.narg('fishing_gear_id')::int,(SELECT id FROM card_statuses WHERE code='draft'),sqlc.arg('created_by')::int,sqlc.arg('title')::text,sqlc.arg('catch_period_text')::text,NULLIF(sqlc.arg('catch_date_start')::text,'')::date,NULLIF(sqlc.arg('catch_date_end')::text,'')::date,NULLIF(sqlc.arg('analysis_date_start')::text,'')::date,NULLIF(sqlc.arg('analysis_date_end')::text,'')::date,sqlc.arg('conclusion')::text) RETURNING id;

-- name: UpdateCard :execresult
UPDATE research_cards SET title=COALESCE(sqlc.narg('title')::text,title), catch_period_text=COALESCE(sqlc.narg('catch_period_text')::text,catch_period_text), catch_date_start=CASE WHEN sqlc.narg('catch_date_start')::text IS NULL THEN catch_date_start ELSE NULLIF(sqlc.narg('catch_date_start')::text,'')::date END, catch_date_end=CASE WHEN sqlc.narg('catch_date_end')::text IS NULL THEN catch_date_end ELSE NULLIF(sqlc.narg('catch_date_end')::text,'')::date END, analysis_date_start=CASE WHEN sqlc.narg('analysis_date_start')::text IS NULL THEN analysis_date_start ELSE NULLIF(sqlc.narg('analysis_date_start')::text,'')::date END, analysis_date_end=CASE WHEN sqlc.narg('analysis_date_end')::text IS NULL THEN analysis_date_end ELSE NULLIF(sqlc.narg('analysis_date_end')::text,'')::date END, conclusion=COALESCE(sqlc.narg('conclusion')::text,conclusion), updated_at=CURRENT_TIMESTAMP WHERE research_cards.id=sqlc.arg('id')::int AND status_id=(SELECT id FROM card_statuses WHERE code='draft');

-- name: CardVisible :one
SELECT EXISTS (SELECT 1 FROM research_cards c JOIN users owner ON owner.id=c.created_by WHERE c.id=sqlc.arg('id')::int AND (sqlc.arg('role')::text='admin' OR (sqlc.arg('role')::text='researcher' AND c.created_by=sqlc.arg('user_id')::int) OR (sqlc.arg('role')::text='lab_manager' AND owner.department_id=sqlc.arg('department_id')::int)));
-- name: CardEditable :one
SELECT EXISTS (SELECT 1 FROM research_cards c JOIN users owner ON owner.id=c.created_by JOIN card_statuses st ON st.id=c.status_id WHERE c.id=sqlc.arg('id')::int AND st.code='draft' AND (sqlc.arg('role')::text='admin' OR (sqlc.arg('role')::text='researcher' AND c.created_by=sqlc.arg('user_id')::int) OR (sqlc.arg('role')::text='lab_manager' AND owner.department_id=sqlc.arg('department_id')::int)));

-- name: TransitionCardOld :one
SELECT row_to_json(c) FROM research_cards c JOIN card_statuses st ON st.id=c.status_id JOIN users owner ON owner.id=c.created_by WHERE c.id=sqlc.arg('id')::int AND st.code=sqlc.arg('code')::text AND (sqlc.arg('role')::text='admin' OR (sqlc.arg('role')::text='researcher' AND c.created_by=sqlc.arg('user_id')::int) OR (sqlc.arg('role')::text='lab_manager' AND owner.department_id=sqlc.arg('department_id')::int)) FOR UPDATE OF c;
-- name: TransitionCard :exec
UPDATE research_cards SET status_id=(SELECT id FROM card_statuses WHERE code=$2), review_comment=$3, approved_at=CASE WHEN $2='approved' THEN CURRENT_TIMESTAMP ELSE NULL END, updated_at=CURRENT_TIMESTAMP WHERE research_cards.id=$1;

-- name: GetRevisionSource :one
SELECT row_to_json(c), c.card_number, COALESCE((SELECT max(revision_number)+1 FROM research_card_revisions WHERE research_card_id=c.id),1)::int FROM research_cards c JOIN card_statuses st ON st.id=c.status_id WHERE c.id=$1 AND st.code='approved' AND (c.created_by=$2 OR $3='admin') FOR UPDATE;
-- name: CreateRevisionCard :one
INSERT INTO research_cards (card_number,research_type_id,water_body_id,fishing_gear_id,status_id,created_by,title,catch_period_text,catch_date_start,catch_date_end,analysis_date_start,analysis_date_end,conclusion) SELECT $2,c.research_type_id,c.water_body_id,c.fishing_gear_id,(SELECT id FROM card_statuses WHERE code='draft'),$3,c.title,c.catch_period_text,c.catch_date_start,c.catch_date_end,c.analysis_date_start,c.analysis_date_end,c.conclusion FROM research_cards c WHERE c.id=$1 RETURNING id;
-- name: InsertRevision :exec
INSERT INTO research_card_revisions (research_card_id,revision_number,created_by,status_id,snapshot,change_comment) VALUES ($1,$2,$3,(SELECT id FROM card_statuses WHERE code='draft'),$4,'Создана новая ревизия');
-- name: CreateSample :one
INSERT INTO fish_samples (research_card_id,fish_species_id,sanitary_status_id,fish_age,examined_count,sample_weight_or_size,parasites_in_muscles_absent,note) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id;
-- name: InsertAudit :exec
INSERT INTO audit_logs (actor_user_id,action,entity_name,entity_id,before_json,after_json,request_correlation_id) VALUES ($1,$2,$3,$4,$5,$6,$7);

-- name: ExportCards :many
SELECT c.card_number,c.title,st.name AS status,rt.name AS research_type,wb.name AS water_body,c.updated_at
FROM research_cards c JOIN card_statuses st ON st.id=c.status_id JOIN research_types rt ON rt.id=c.research_type_id JOIN water_bodies wb ON wb.id=c.water_body_id JOIN users owner ON owner.id=c.created_by
WHERE (sqlc.arg('role')::text='admin' OR (sqlc.arg('role')::text='researcher' AND c.created_by=sqlc.arg('user_id')::int) OR (sqlc.arg('role')::text='lab_manager' AND owner.department_id=sqlc.arg('department_id')::int))
  AND (sqlc.arg('status')::text='' OR st.code=sqlc.arg('status')::text)
  AND (
    sqlc.arg('search')::text=''
    OR c.title ILIKE '%' || sqlc.arg('search')::text || '%'
    OR c.conclusion ILIKE '%' || sqlc.arg('search')::text || '%'
    OR c.card_number ILIKE '%' || sqlc.arg('search')::text || '%'
    OR EXISTS (
      SELECT 1 FROM water_bodies search_body
      JOIN water_basins search_basin ON search_basin.id=search_body.basin_id
      LEFT JOIN zones search_zone ON search_zone.id=search_body.zone_id
      WHERE search_body.id=c.water_body_id
        AND (search_body.name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_basin.name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_zone.name ILIKE '%' || sqlc.arg('search')::text || '%')
    )
    OR EXISTS (
      SELECT 1 FROM fish_samples search_sample
      JOIN fish_species search_species ON search_species.id=search_sample.fish_species_id
      WHERE search_sample.research_card_id=c.id
        AND (search_species.common_name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_species.latin_name ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_species.code ILIKE '%' || sqlc.arg('search')::text || '%'
          OR search_sample.note ILIKE '%' || sqlc.arg('search')::text || '%')
    )
  )
  AND (sqlc.arg('water_body_id')::int = 0 OR c.water_body_id = sqlc.arg('water_body_id')::int)
  AND (sqlc.arg('zone_id')::int = 0 OR EXISTS (SELECT 1 FROM water_bodies filter_body WHERE filter_body.id = c.water_body_id AND filter_body.zone_id = sqlc.arg('zone_id')::int))
  AND (sqlc.arg('fish_species_id')::int = 0 OR EXISTS (SELECT 1 FROM fish_samples filter_sample WHERE filter_sample.research_card_id = c.id AND filter_sample.fish_species_id = sqlc.arg('fish_species_id')::int))
  AND (sqlc.arg('filter_department_id')::int = 0 OR owner.department_id = sqlc.arg('filter_department_id')::int)
  AND (sqlc.arg('executor_id')::int = 0 OR c.created_by = sqlc.arg('executor_id')::int)
  AND (sqlc.arg('date_from')::text='' OR c.catch_date_start >= NULLIF(sqlc.arg('date_from')::text,'')::date)
  AND (sqlc.arg('date_to')::text='' OR c.catch_date_start <= NULLIF(sqlc.arg('date_to')::text,'')::date)
ORDER BY c.updated_at DESC LIMIT sqlc.arg('row_limit')::int;

-- name: ListResearchTypes :many
SELECT id, code, name FROM research_types WHERE is_active ORDER BY name;
-- name: ListWaterBodies :many
SELECT id, name, district FROM water_bodies WHERE is_active ORDER BY name;
-- name: ListFishSpecies :many
SELECT id, code, common_name AS name FROM fish_species WHERE is_active ORDER BY common_name;
-- name: ListIndicators :many
SELECT id, category, code, name, value_kind FROM indicator_definitions WHERE is_active ORDER BY category,name;
-- name: ListResearchMethods :many
SELECT id, code, name FROM research_methods WHERE is_active ORDER BY name;
-- name: ListParasites :many
SELECT id, code, name FROM parasites WHERE is_active ORDER BY name;
-- name: ListOrganLocalizations :many
SELECT id, code, name FROM organ_localizations WHERE is_active ORDER BY name;
-- name: ListSanitaryStatuses :many
SELECT id, code, name FROM sanitary_statuses WHERE is_active ORDER BY name;
