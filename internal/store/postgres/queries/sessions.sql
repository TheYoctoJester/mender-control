-- name: CreateSession :exec
INSERT INTO sessions (
    id, user_id, created_at, expires_at, ip_addr, user_agent
) VALUES (
    $1, $2, $3, $4, $5, $6
);

-- name: GetSession :one
SELECT id, user_id, created_at, expires_at, ip_addr, user_agent,
       impersonated_user_id
FROM sessions
WHERE id = $1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id = $1;

-- name: DeleteSessionsForUser :exec
DELETE FROM sessions WHERE user_id = $1;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at < now();

-- name: SetSessionImpersonation :execrows
UPDATE sessions
SET impersonated_user_id = $2
WHERE id = $1;
