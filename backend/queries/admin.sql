-- name: ListCardSummaries :many
SELECT st.code AS status, st.name AS status_name, count(*)::bigint AS card_count
FROM research_cards c
JOIN card_statuses st ON st.id = c.status_id
JOIN users owner ON owner.id = c.created_by
WHERE (sqlc.arg('role')::varchar = 'admin'
  OR (sqlc.arg('role')::varchar = 'researcher' AND c.created_by = sqlc.arg('user_id')::integer)
  OR (sqlc.arg('role')::varchar = 'lab_manager' AND owner.department_id = sqlc.arg('department_id')::integer))
  AND (sqlc.arg('status')::text = '' OR st.code = sqlc.arg('status')::text)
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
  AND (sqlc.arg('date_from')::text = '' OR c.catch_date_start >= NULLIF(sqlc.arg('date_from')::text, '')::date)
  AND (sqlc.arg('date_to')::text = '' OR c.catch_date_start <= NULLIF(sqlc.arg('date_to')::text, '')::date)
GROUP BY st.code, st.name, st.sort_order
ORDER BY st.sort_order;

-- name: ListUsers :many
SELECT u.id, u.login, u.full_name, COALESCE(u.position, '') AS position,
       u.is_active, u.department_id, d.name AS department,
       ro.code AS role, ro.name AS role_name
FROM users u
JOIN departments d ON d.id = u.department_id
JOIN roles ro ON ro.id = u.role_id
ORDER BY u.id;

-- name: CreateUser :one
INSERT INTO users (department_id, role_id, full_name, position, login, password_hash)
VALUES (sqlc.arg('department_id')::integer, (SELECT id FROM roles WHERE code = sqlc.arg('role_code')::varchar), sqlc.arg('full_name')::varchar, sqlc.arg('position')::varchar, sqlc.arg('login')::varchar, sqlc.arg('password_hash')::varchar)
RETURNING id;

-- name: LockUsersForAdministration :exec
LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE;

-- name: UserForDeactivation :one
SELECT u.is_active, r.code AS role
FROM users u JOIN roles r ON r.id = u.role_id
WHERE u.id = $1 FOR UPDATE OF u;

-- name: CountActiveAdministrators :one
SELECT count(*) FROM users u JOIN roles r ON r.id = u.role_id
WHERE u.is_active AND r.code = 'admin';

-- name: DeactivateUser :exec
UPDATE users SET is_active = false, updated_at = CURRENT_TIMESTAMP WHERE id = $1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = $1;
