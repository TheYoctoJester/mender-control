-- name: GetDevice :one
SELECT id, name, status, device_type, installed_artifact, last_seen_at,
       last_inventory_sync, inventory_attrs, tags, search_text,
       created_at, updated_at
FROM devices
WHERE id = $1;

-- name: UpsertDevice :exec
INSERT INTO devices (
    id, name, status, device_type, installed_artifact,
    last_seen_at, last_inventory_sync, inventory_attrs, tags,
    created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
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

-- name: DeleteDevice :exec
DELETE FROM devices WHERE id = $1;

-- name: ListDevices :many
SELECT id, name, status, device_type, installed_artifact, last_seen_at,
       last_inventory_sync, inventory_attrs, tags, search_text,
       created_at, updated_at
FROM devices
WHERE
    (sqlc.narg(status)::TEXT IS NULL OR status = sqlc.narg(status)::TEXT)
    AND (sqlc.narg(device_type)::TEXT IS NULL OR device_type = sqlc.narg(device_type)::TEXT)
    AND (
        sqlc.narg(search)::TEXT IS NULL
        OR search_text ILIKE '%' || sqlc.narg(search)::TEXT || '%'
    )
    AND (
        sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
        OR (created_at, id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;
