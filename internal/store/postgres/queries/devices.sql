-- name: GetDevice :one
SELECT id, name, status, device_type, installed_artifact, last_seen_at,
       last_inventory_sync, inventory_attrs, tags, search_text,
       organization_id, claim_key, created_at, updated_at, image_id
FROM devices
WHERE id = $1;

-- name: GetDeviceByClaimKey :one
-- Lookup for the by-key claim flow. The key is case-sensitive; the
-- column has a UNIQUE constraint so this either finds exactly one
-- row or returns pgx.ErrNoRows. Used by POST /api/v1/me/claims/by-key.
SELECT id, name, status, device_type, installed_artifact, last_seen_at,
       last_inventory_sync, inventory_attrs, tags, search_text,
       organization_id, claim_key, created_at, updated_at, image_id
FROM devices
WHERE claim_key = $1;

-- name: UpdateDeviceClaimKey :one
-- Admin-driven key regeneration. Returns the new key so the handler
-- can echo it back to the caller without a follow-up read.
UPDATE devices
SET claim_key = $2,
    updated_at = now()
WHERE id = $1
RETURNING claim_key;

-- name: UpsertDevice :exec
-- claim_key and organization_id are supplied on INSERT only;
-- the ON CONFLICT path deliberately leaves them alone so an
-- admin-regenerated key or an admin-placed organization
-- survives a worker re-sync. Worker syncs of new devices pass
-- organization_id = NULL ("uncategorized") and let an admin
-- place the device later via UpdateDeviceOrganization, or via
-- the claim-accept auto-place path.
INSERT INTO devices (
    id, name, status, device_type, installed_artifact,
    last_seen_at, last_inventory_sync, inventory_attrs, tags,
    claim_key, organization_id, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
)
ON CONFLICT (id) DO UPDATE SET
    name                = EXCLUDED.name,
    status              = EXCLUDED.status,
    device_type         = EXCLUDED.device_type,
    installed_artifact  = EXCLUDED.installed_artifact,
    last_seen_at        = EXCLUDED.last_seen_at,
    last_inventory_sync = EXCLUDED.last_inventory_sync,
    inventory_attrs     = EXCLUDED.inventory_attrs,
    tags                = EXCLUDED.tags,
    updated_at          = EXCLUDED.updated_at;

-- name: UpdateDeviceOrganization :exec
-- Admin-driven placement (or unplacement, with $2 = NULL).
-- Used by PATCH /devices/{id}/organization and by the claim-
-- accept auto-place transaction when the accepted claim targets
-- an uncategorized device.
UPDATE devices
SET organization_id = $2,
    updated_at = now()
WHERE id = $1;

-- name: DeleteDevice :exec
DELETE FROM devices WHERE id = $1;

-- name: ListDevices :many
-- The LEFT JOIN against the ownerships partial index (active rows only)
-- exposes the active owner without forcing a row reduction; combined
-- with the optional has_owner / owner_id filters this serves both the
-- admin listing and the end-user "my devices" view from a single query.
SELECT d.id, d.name, d.status, d.device_type, d.installed_artifact,
       d.last_seen_at, d.last_inventory_sync, d.inventory_attrs,
       d.tags, d.search_text, d.organization_id, d.claim_key,
       d.created_at, d.updated_at, d.image_id,
       o.owner_id AS active_owner_id
FROM devices AS d
LEFT JOIN ownerships AS o
    ON o.device_id = d.id AND o.unassigned_at IS NULL
WHERE
    (sqlc.narg(status)::TEXT IS NULL OR d.status = sqlc.narg(status)::TEXT)
    AND (sqlc.narg(device_type)::TEXT IS NULL OR d.device_type = sqlc.narg(device_type)::TEXT)
    AND (
        sqlc.narg(search)::TEXT IS NULL
        OR d.search_text ILIKE '%' || sqlc.narg(search)::TEXT || '%'
    )
    AND (
        sqlc.narg(has_owner)::BOOLEAN IS NULL
        OR (sqlc.narg(has_owner)::BOOLEAN IS TRUE  AND o.owner_id IS NOT NULL)
        OR (sqlc.narg(has_owner)::BOOLEAN IS FALSE AND o.owner_id IS NULL)
    )
    AND (
        sqlc.narg(owner_id)::UUID IS NULL
        OR o.owner_id = sqlc.narg(owner_id)::UUID
    )
    AND (
        sqlc.narg(organization_id)::UUID IS NULL
        OR d.organization_id = sqlc.narg(organization_id)::UUID
    )
    AND (
        sqlc.narg(organization_ids)::UUID[] IS NULL
        OR d.organization_id = ANY(sqlc.narg(organization_ids)::UUID[])
    )
    AND (
        sqlc.narg(group_ids)::UUID[] IS NULL
        OR EXISTS (
            SELECT 1 FROM device_group_members m
            WHERE m.device_id = d.id
              AND m.group_id = ANY(sqlc.narg(group_ids)::UUID[])
        )
    )
    AND (
        sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
        OR (d.created_at, d.id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY d.created_at DESC, d.id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: ListDeviceTypes :many
-- Distinct, sorted device_type strings observed on cached devices,
-- optionally scoped to a set of organizations (the slice-11 org-
-- admin scope). Empty / null device_types are filtered out — the
-- consumer is the listing-create UI's suggestion picker, where
-- those rows would just clutter the chip strip.
SELECT DISTINCT d.device_type
FROM devices AS d
WHERE d.device_type IS NOT NULL
  AND d.device_type <> ''
  AND (
      sqlc.narg(organization_ids)::UUID[] IS NULL
      OR d.organization_id = ANY(sqlc.narg(organization_ids)::UUID[])
  )
ORDER BY d.device_type ASC;

-- name: ListMyDevices :many
-- The /me/devices feed for any authenticated user. Strictly
-- owner-only as of the by-key claim rework: a member sees only
-- devices for which they hold an active ownership row, never
-- unassigned org peers. The org-membership-broadening predicate
-- that lived here through slice 11 / 12 has been removed — the
-- by-key flow under POST /me/claims/by-key replaces the "browse
-- the org's unassigned pool" entrypoint with a possession-based
-- one.
--
-- The status / device_type / search filters are optional and apply
-- on top of the ownership predicate.
SELECT d.id, d.name, d.status, d.device_type, d.installed_artifact,
       d.last_seen_at, d.last_inventory_sync, d.inventory_attrs,
       d.tags, d.search_text, d.organization_id, d.claim_key,
       d.created_at, d.updated_at, d.image_id,
       o.owner_id AS active_owner_id
FROM devices AS d
INNER JOIN ownerships AS o
    ON o.device_id = d.id AND o.unassigned_at IS NULL
WHERE
    o.owner_id = sqlc.arg(user_id)::UUID
    AND (sqlc.narg(status)::TEXT IS NULL OR d.status = sqlc.narg(status)::TEXT)
    AND (sqlc.narg(device_type)::TEXT IS NULL OR d.device_type = sqlc.narg(device_type)::TEXT)
    AND (
        sqlc.narg(search)::TEXT IS NULL
        OR d.search_text ILIKE '%' || sqlc.narg(search)::TEXT || '%'
    )
    AND (
        sqlc.narg(group_ids)::UUID[] IS NULL
        OR EXISTS (
            SELECT 1 FROM device_group_members m
            WHERE m.device_id = d.id
              AND m.group_id = ANY(sqlc.narg(group_ids)::UUID[])
        )
    )
    AND (
        sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
        OR (d.created_at, d.id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY d.created_at DESC, d.id DESC
LIMIT sqlc.arg(page_size)::INTEGER;
