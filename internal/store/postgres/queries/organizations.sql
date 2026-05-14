-- name: GetOrganization :one
SELECT id, name, description, created_at, updated_at, image_id
FROM organizations
WHERE id = $1;

-- name: GetOrganizationByName :one
-- Used by tooling that looks up the Default Organization without
-- knowing its UUID; case-insensitive match keeps the user-supplied
-- input forgiving.
SELECT id, name, description, created_at, updated_at, image_id
FROM organizations
WHERE lower(name) = lower($1);

-- name: ListOrganizations :many
SELECT id, name, description, created_at, updated_at, image_id
FROM organizations
WHERE
    sqlc.narg(search)::TEXT IS NULL
    OR name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
ORDER BY name ASC, id ASC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: CreateOrganization :one
INSERT INTO organizations (id, name, description, created_at, updated_at)
VALUES (
    coalesce(sqlc.narg(id)::UUID, gen_random_uuid()),
    $1, $2, now(), now()
)
RETURNING id, name, description, created_at, updated_at, image_id;

-- name: UpdateOrganization :one
UPDATE organizations
SET name        = $2,
    description = $3,
    updated_at  = now()
WHERE id = $1
RETURNING id, name, description, created_at, updated_at, image_id;

-- name: DeleteOrganization :execrows
DELETE FROM organizations WHERE id = $1;

-- name: CountDevicesInOrganization :one
SELECT COUNT(*)::BIGINT AS n FROM devices WHERE organization_id = $1;

-- --- Membership ------------------------------------------------------------

-- name: AddOrganizationMember :exec
-- Caller-side guards return ErrAlreadyExists when the row exists;
-- the unique PK lets us fail fast without an upsert.
INSERT INTO organization_members (user_id, organization_id, role, joined_at)
VALUES ($1, $2, $3, now());

-- name: RemoveOrganizationMember :execrows
DELETE FROM organization_members
WHERE user_id = $1 AND organization_id = $2;

-- name: UpdateOrganizationMemberRole :execrows
UPDATE organization_members
SET role = $3
WHERE user_id = $1 AND organization_id = $2;

-- name: GetOrganizationMember :one
SELECT user_id, organization_id, role, joined_at
FROM organization_members
WHERE user_id = $1 AND organization_id = $2;

-- name: ListOrganizationMembers :many
-- Detail listing for the org-detail UI: joins users so the response
-- carries email + display_name + global role without a second
-- round-trip.
SELECT om.user_id, om.organization_id, om.role, om.joined_at,
       u.email, u.display_name, u.role AS global_role
FROM organization_members om
JOIN users u ON u.id = om.user_id
WHERE om.organization_id = $1
ORDER BY u.email ASC;

-- name: ListMembershipsForUser :many
SELECT user_id, organization_id, role, joined_at
FROM organization_members
WHERE user_id = $1
ORDER BY joined_at DESC;

-- name: CountOrganizationAdmins :one
SELECT COUNT(*)::BIGINT AS n
FROM organization_members
WHERE organization_id = $1 AND role = 'admin';
