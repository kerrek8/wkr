-- name: GetUserForLogin :one
SELECT u.id, u.department_id, u.full_name, u.login, u.password_hash, ro.code AS role
FROM users u
JOIN roles ro ON ro.id = u.role_id
WHERE lower(u.login) = lower($1) AND u.is_active;

-- name: CreateSession :exec
INSERT INTO sessions (user_id, token_hash, expires_at)
VALUES ($1, $2, $3);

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
