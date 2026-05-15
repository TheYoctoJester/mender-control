-- name: GetGroup :one
SELECT id, organization_id, name, description, image_id, created_by, created_at, updated_at
FROM device_groups
WHERE id = $1;

-- name: CreateGroup :one
INSERT INTO device_groups (id, organization_id, name, description, created_by, created_at, updated_at)
VALUES (
    coalesce(sqlc.narg(id)::UUID, gen_random_uuid()),
    sqlc.arg(organization_id)::UUID,
    sqlc.arg(name)::TEXT,
    sqlc.arg(description)::TEXT,
    sqlc.narg(created_by)::UUID,
    now(), now()
)
RETURNING id, organization_id, name, description, image_id, created_by, created_at, updated_at;

-- name: UpdateGroup :one
UPDATE device_groups
SET name        = $2,
    description = $3,
    updated_at  = now()
WHERE id = $1
RETURNING id, organization_id, name, description, image_id, created_by, created_at, updated_at;

-- name: DeleteGroup :execrows
DELETE FROM device_groups WHERE id = $1;

-- name: SetGroupImage :execrows
UPDATE device_groups
SET image_id   = $2,
    updated_at = now()
WHERE id = $1;

-- name: ClearGroupImage :execrows
UPDATE device_groups
SET image_id   = NULL,
    updated_at = now()
WHERE id = $1;

-- name: ListGroups :many
-- Each row carries the rolling device-count via a correlated
-- subquery; the trailing pagination is keyset on (name, id) so
-- cursoring is stable across renames in the same response.
SELECT
    g.id, g.organization_id, g.name, g.description, g.image_id, g.created_by, g.created_at, g.updated_at,
    (
        SELECT COUNT(*)::BIGINT
        FROM device_group_members m
        WHERE m.group_id = g.id
    ) AS device_count
FROM device_groups g
WHERE
    (sqlc.narg(filter_org_ids)::UUID[] IS NULL OR g.organization_id = ANY(sqlc.narg(filter_org_ids)::UUID[]))
    AND (sqlc.narg(search)::TEXT IS NULL OR g.name ILIKE '%' || sqlc.narg(search)::TEXT || '%')
ORDER BY g.name ASC, g.id ASC
LIMIT sqlc.arg(page_size)::INTEGER;

-- --- Membership ------------------------------------------------------------

-- name: AddGroupMember :one
INSERT INTO device_group_members (group_id, device_id, added_at, added_by)
VALUES ($1, $2, now(), sqlc.narg(added_by)::UUID)
RETURNING group_id, device_id, added_at, added_by;

-- name: RemoveGroupMember :execrows
DELETE FROM device_group_members
WHERE group_id = $1 AND device_id = $2;

-- name: ListGroupMembers :many
-- Used by the group-detail device list. Joined to devices to
-- carry the device-side fields the SPA needs (name, status,
-- device_type, image_id) so the panel renders in one round-trip.
-- Pagination is keyset on (added_at DESC, device_id DESC).
SELECT
    m.group_id, m.device_id, m.added_at, m.added_by,
    d.name AS device_name,
    d.status AS device_status,
    d.device_type AS device_type,
    d.image_id AS device_image_id,
    d.last_seen_at AS device_last_seen_at
FROM device_group_members m
JOIN devices d ON d.id = m.device_id
WHERE m.group_id = $1
    AND (
        sqlc.narg(cursor_added_at)::TIMESTAMPTZ IS NULL
        OR (m.added_at, m.device_id) < (sqlc.narg(cursor_added_at)::TIMESTAMPTZ, sqlc.narg(cursor_device_id)::UUID)
    )
ORDER BY m.added_at DESC, m.device_id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: ListGroupsForDevice :many
SELECT g.id, g.organization_id, g.name, g.description, g.image_id, g.created_by, g.created_at, g.updated_at
FROM device_groups g
JOIN device_group_members m ON m.group_id = g.id
WHERE m.device_id = $1
ORDER BY g.name ASC, g.id ASC;

-- name: ListGroupsForDevices :many
-- Batched variant; the caller bucket-sorts the rows by device id
-- to avoid N+1 round-trips on the device list endpoint.
SELECT m.device_id, g.id, g.organization_id, g.name, g.description, g.image_id, g.created_by, g.created_at, g.updated_at
FROM device_groups g
JOIN device_group_members m ON m.group_id = g.id
WHERE m.device_id = ANY(sqlc.arg(device_ids)::UUID[])
ORDER BY m.device_id ASC, g.name ASC, g.id ASC;

-- name: RemoveDeviceFromGroupsNotInOrg :many
-- Used inside the device-org-change tx to wipe stale memberships
-- after a device moves orgs (or becomes uncategorized). Returns
-- the affected group ids so the handler can audit per-row.
-- A NULL new_org_id means "uncategorize" — every membership is
-- removed.
DELETE FROM device_group_members
WHERE device_id = sqlc.arg(device_id)::UUID
    AND group_id IN (
        SELECT id FROM device_groups
        WHERE sqlc.narg(new_org_id)::UUID IS NULL
           OR organization_id <> sqlc.narg(new_org_id)::UUID
    )
RETURNING group_id;
