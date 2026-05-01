-- name: GetCatalogRelease :one
SELECT id, name, mender_release_name, description, changelog,
       device_types, created_at, updated_at
FROM catalog_releases
WHERE id = $1;

-- name: GetCatalogReleaseByName :one
SELECT id, name, mender_release_name, description, changelog,
       device_types, created_at, updated_at
FROM catalog_releases
WHERE mender_release_name = $1;

-- name: CreateCatalogRelease :one
INSERT INTO catalog_releases (
    id, name, mender_release_name, description, changelog,
    device_types, created_at, updated_at
) VALUES (
    gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7
)
RETURNING id, name, mender_release_name, description, changelog,
    device_types, created_at, updated_at;

-- name: UpdateCatalogRelease :one
UPDATE catalog_releases
SET name           = $2,
    description    = $3,
    changelog      = $4,
    device_types   = $5,
    updated_at     = $6
WHERE id = $1
RETURNING id, name, mender_release_name, description, changelog,
    device_types, created_at, updated_at;

-- name: DeleteCatalogRelease :execrows
DELETE FROM catalog_releases WHERE id = $1;

-- name: ListCatalogReleases :many
-- Admin list. Filters by case-insensitive substring on name or
-- mender_release_name. Keyset-paginated by created_at + id.
SELECT id, name, mender_release_name, description, changelog,
       device_types, created_at, updated_at
FROM catalog_releases
WHERE
    (
        sqlc.narg(search)::TEXT IS NULL
        OR name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
        OR mender_release_name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
    )
    AND (
        sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
        OR (created_at, id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: ListEndUserCatalog :many
-- End-user list. A release is visible to a user iff it appears in
-- at least one catalog they're subscribed to AND that catalog is
-- visible AND the release's device_types overlap one of the user's
-- actively-owned device types.
WITH owned_device_types AS (
    SELECT array_agg(DISTINCT d.device_type)::TEXT[] AS types
    FROM ownerships o
    JOIN devices d ON o.device_id = d.id
    WHERE o.owner_id = sqlc.arg(owner_id)::UUID
      AND o.unassigned_at IS NULL
      AND d.device_type IS NOT NULL
      AND d.device_type <> ''
)
SELECT DISTINCT r.id, r.name, r.mender_release_name, r.description,
       r.changelog, r.device_types, r.created_at, r.updated_at
FROM catalog_releases AS r
JOIN catalog_memberships m   ON m.release_id = r.id
JOIN catalogs c              ON c.id = m.catalog_id
JOIN catalog_subscribers s   ON s.catalog_id = c.id
WHERE c.visible = TRUE
  AND s.user_id = sqlc.arg(owner_id)::UUID
  AND (SELECT types FROM owned_device_types) IS NOT NULL
  AND r.device_types ?| (SELECT types FROM owned_device_types)
  AND (
      sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
      OR (r.created_at, r.id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
  )
ORDER BY r.created_at DESC, r.id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: IsReleaseVisibleToUser :one
-- Used by the deployment Create handler to scope end-user releases:
-- returns TRUE iff the release is reachable through any catalog the
-- user is subscribed to and that catalog is visible. The
-- device-type overlap is enforced by the deployment scope check on
-- the device list, not here.
SELECT EXISTS (
    SELECT 1
    FROM catalog_memberships m
    JOIN catalogs c            ON c.id = m.catalog_id
    JOIN catalog_subscribers s ON s.catalog_id = c.id
    WHERE m.release_id = sqlc.arg(release_id)::UUID
      AND s.user_id = sqlc.arg(user_id)::UUID
      AND c.visible = TRUE
) AS visible;

-- name: GetCatalog :one
SELECT id, name, description, visible, created_at, updated_at
FROM catalogs WHERE id = $1;

-- name: ListCatalogs :many
SELECT id, name, description, visible, created_at, updated_at
FROM catalogs
WHERE
    sqlc.narg(search)::TEXT IS NULL
    OR name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
ORDER BY name ASC, id ASC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: CreateCatalog :one
INSERT INTO catalogs (id, name, description, visible, created_at, updated_at)
VALUES (gen_random_uuid(), $1, $2, $3, now(), now())
RETURNING id, name, description, visible, created_at, updated_at;

-- name: UpdateCatalog :one
UPDATE catalogs
SET name        = $2,
    description = $3,
    visible     = $4,
    updated_at  = now()
WHERE id = $1
RETURNING id, name, description, visible, created_at, updated_at;

-- name: DeleteCatalog :execrows
DELETE FROM catalogs WHERE id = $1;

-- name: AddCatalogMembership :exec
-- ON CONFLICT keeps Add idempotent — adding an already-member release
-- is a no-op. The handler still returns 201 vs 200 based on whether
-- the row was new (xmax=0 trick); for simplicity we just return the
-- post-insert state.
INSERT INTO catalog_memberships (catalog_id, release_id, added_by)
VALUES ($1, $2, $3)
ON CONFLICT (catalog_id, release_id) DO NOTHING;

-- name: RemoveCatalogMembership :execrows
DELETE FROM catalog_memberships
WHERE catalog_id = $1 AND release_id = $2;

-- name: ListCatalogMembers :many
SELECT r.id, r.name, r.mender_release_name, r.description, r.changelog,
       r.device_types, r.created_at, r.updated_at,
       m.added_at, m.added_by
FROM catalog_memberships m
JOIN catalog_releases r ON r.id = m.release_id
WHERE m.catalog_id = $1
ORDER BY r.name ASC, r.id ASC;

-- name: ListCatalogsForRelease :many
SELECT c.id, c.name, c.description, c.visible, c.created_at, c.updated_at
FROM catalog_memberships m
JOIN catalogs c ON c.id = m.catalog_id
WHERE m.release_id = $1
ORDER BY c.name ASC, c.id ASC;

-- name: AddCatalogSubscriber :exec
INSERT INTO catalog_subscribers (catalog_id, user_id, subscribed_by)
VALUES ($1, $2, $3)
ON CONFLICT (catalog_id, user_id) DO NOTHING;

-- name: RemoveCatalogSubscriber :execrows
DELETE FROM catalog_subscribers
WHERE catalog_id = $1 AND user_id = $2;

-- name: ListCatalogSubscribers :many
SELECT u.id, u.email, u.display_name, u.role, s.subscribed_at, s.subscribed_by
FROM catalog_subscribers s
JOIN users u ON u.id = s.user_id
WHERE s.catalog_id = $1
ORDER BY u.email ASC, u.id ASC;

-- name: ListCatalogsForUser :many
-- Used by /me/catalogs (admin-style overview) and as the basis for
-- the deployment-scope check on end users.
SELECT c.id, c.name, c.description, c.visible, c.created_at, c.updated_at
FROM catalog_subscribers s
JOIN catalogs c ON c.id = s.catalog_id
WHERE s.user_id = $1
ORDER BY c.name ASC, c.id ASC;
