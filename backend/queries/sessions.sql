-- name: GetUserForLogin :one
SELECT u.id, u.department_id, u.full_name, u.login, u.password_hash, ro.code AS role
FROM users u
JOIN roles ro ON ro.id = u.role_id
WHERE lower(u.login) = lower($1) AND u.is_active;

-- name: CreateSession :execrows
WITH active_user AS (
    SELECT id FROM users WHERE id = sqlc.arg(user_id)::integer AND is_active
      AND password_hash = sqlc.arg(password_hash)::varchar FOR UPDATE
)
INSERT INTO sessions (user_id, token_hash, expires_at)
SELECT id, sqlc.arg(token_hash)::varchar, sqlc.arg(expires_at)::timestamptz FROM active_user;

-- name: GetUserBySessionToken :one
SELECT u.id, u.department_id, u.full_name, u.login, ro.code AS role
FROM sessions se
JOIN users u ON u.id = se.user_id
JOIN roles ro ON ro.id = u.role_id
WHERE se.token_hash = $1 AND se.expires_at > CURRENT_TIMESTAMP AND u.is_active;

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = CURRENT_TIMESTAMP WHERE token_hash = $1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: GetPasswordForUpdate :one
SELECT password_hash FROM users WHERE id = $1 AND is_active FOR UPDATE;

-- name: UpdateUserPassword :exec
UPDATE users SET password_hash = $2, updated_at = CURRENT_TIMESTAMP WHERE id = $1;
