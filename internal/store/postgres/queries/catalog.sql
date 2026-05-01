-- name: GetCatalogEntry :one
SELECT id, name, mender_release_name, description, changelog, channel,
       visible, device_types, published_at, published_by,
       created_at, updated_at
FROM catalog_entries
WHERE id = $1;

-- name: GetCatalogEntryByReleaseName :one
SELECT id, name, mender_release_name, description, changelog, channel,
       visible, device_types, published_at, published_by,
       created_at, updated_at
FROM catalog_entries
WHERE mender_release_name = $1;

-- name: CreateCatalogEntry :one
INSERT INTO catalog_entries (
    id, name, mender_release_name, description, changelog,
    channel, visible, device_types, published_at, published_by,
    created_at, updated_at
) VALUES (
    gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
)
RETURNING id, name, mender_release_name, description, changelog, channel,
    visible, device_types, published_at, published_by,
    created_at, updated_at;

-- name: UpdateCatalogEntry :one
UPDATE catalog_entries
SET name                = $2,
    description         = $3,
    changelog           = $4,
    channel             = $5,
    visible             = $6,
    device_types        = $7,
    published_at        = $8,
    published_by        = $9,
    updated_at          = $10
WHERE id = $1
RETURNING id, name, mender_release_name, description, changelog, channel,
    visible, device_types, published_at, published_by,
    created_at, updated_at;

-- name: DeleteCatalogEntry :execrows
DELETE FROM catalog_entries WHERE id = $1;

-- name: ListCatalogEntries :many
-- Admin list; respects channel and visible filters but never hides
-- drafts (published_at IS NULL) from the admin's view.
SELECT id, name, mender_release_name, description, changelog, channel,
       visible, device_types, published_at, published_by,
       created_at, updated_at
FROM catalog_entries
WHERE
    (sqlc.narg(channel)::TEXT IS NULL OR channel = sqlc.narg(channel)::TEXT)
    AND (sqlc.narg(visible)::BOOLEAN IS NULL OR visible = sqlc.narg(visible)::BOOLEAN)
    AND (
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
-- End-user list. Returns catalog entries that are visible AND
-- published AND have at least one device_type matching one of the
-- caller's actively-owned devices. The owned_device_types CTE is
-- materialised once; the JSONB ?| operator does a single GIN-backed
-- existence check.
WITH owned_device_types AS (
    SELECT array_agg(DISTINCT d.device_type)::TEXT[] AS types
    FROM ownerships o
    JOIN devices d ON o.device_id = d.id
    WHERE o.owner_id = sqlc.arg(owner_id)::UUID
      AND o.unassigned_at IS NULL
      AND d.device_type IS NOT NULL
      AND d.device_type <> ''
)
SELECT c.id, c.name, c.mender_release_name, c.description, c.changelog, c.channel,
       c.visible, c.device_types, c.published_at, c.published_by,
       c.created_at, c.updated_at
FROM catalog_entries AS c
WHERE c.visible = TRUE
  AND c.published_at IS NOT NULL
  AND c.channel <> 'internal'
  AND (
      SELECT types FROM owned_device_types
  ) IS NOT NULL
  AND c.device_types ?| (SELECT types FROM owned_device_types)
  AND (
      sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
      OR (c.created_at, c.id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
  )
ORDER BY c.created_at DESC, c.id DESC
LIMIT sqlc.arg(page_size)::INTEGER;
