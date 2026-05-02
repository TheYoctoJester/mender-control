-- name: CreateUser :exec
INSERT INTO users (
    id, email, display_name, role, status, password_hash,
    last_login_at, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
);

-- name: GetUserByID :one
SELECT id, email, display_name, role, status, password_hash,
       last_login_at, created_at, updated_at
FROM users
WHERE id = $1;

-- name: GetUserByEmail :one
SELECT id, email, display_name, role, status, password_hash,
       last_login_at, created_at, updated_at
FROM users
WHERE email = $1;

-- name: UpdateUser :exec
-- Slice 12.5 added role to the update set so an admin can promote
-- or demote a user. Email change rides through the same query
-- (uniqueness still enforced by the unique index on lower(email)).
UPDATE users
SET email = $2,
    display_name = $3,
    role = $4,
    status = $5,
    last_login_at = $6,
    updated_at = $7
WHERE id = $1;

-- name: SetUserPassword :exec
UPDATE users
SET password_hash = $2,
    updated_at = $3
WHERE id = $1;

-- name: SetUserStatus :exec
UPDATE users
SET status = $2,
    updated_at = $3
WHERE id = $1;

-- name: TouchUserLastLogin :exec
UPDATE users
SET last_login_at = $2,
    updated_at = $2
WHERE id = $1;

-- name: ListUsers :many
SELECT id, email, display_name, role, status, password_hash,
       last_login_at, created_at, updated_at
FROM users
WHERE
    (sqlc.narg(role)::TEXT IS NULL OR role = sqlc.narg(role)::TEXT)
    AND (sqlc.narg(status)::TEXT IS NULL OR status = sqlc.narg(status)::TEXT)
    AND (
        sqlc.narg(search)::TEXT IS NULL
        OR email ILIKE '%' || sqlc.narg(search)::TEXT || '%'
        OR display_name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
    )
    AND (
        sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
        OR (created_at, id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: CountUsers :one
SELECT COUNT(*)::BIGINT
FROM users
WHERE
    (sqlc.narg(role)::TEXT IS NULL OR role = sqlc.narg(role)::TEXT)
    AND (sqlc.narg(status)::TEXT IS NULL OR status = sqlc.narg(status)::TEXT)
    AND (
        sqlc.narg(search)::TEXT IS NULL
        OR email ILIKE '%' || sqlc.narg(search)::TEXT || '%'
        OR display_name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
    );

-- name: CountActivePlatformAdmins :one
-- Backs the "≥1 platform admin" invariant on user-edit. The handler
-- consults this before letting an admin demote or disable themselves
-- (or anyone else who happens to be the last active platform_admin).
SELECT COUNT(*)::BIGINT
FROM users
WHERE role = 'platform_admin' AND status = 'active';
