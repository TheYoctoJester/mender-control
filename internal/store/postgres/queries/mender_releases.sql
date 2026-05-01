-- name: GetMenderRelease :one
SELECT name, device_types, artifact_count, modified_at,
       last_synced_at, created_at, updated_at
FROM mender_releases
WHERE name = $1;

-- name: UpsertMenderRelease :one
-- Used by the worker's release_sync job. last_synced_at is updated on
-- every pass so PruneStaleMenderReleases can drop rows that didn't
-- appear in the latest fetch.
INSERT INTO mender_releases (
    name, device_types, artifact_count, modified_at,
    last_synced_at, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, now(), now()
)
ON CONFLICT (name) DO UPDATE SET
    device_types     = EXCLUDED.device_types,
    artifact_count   = EXCLUDED.artifact_count,
    modified_at      = EXCLUDED.modified_at,
    last_synced_at   = EXCLUDED.last_synced_at,
    updated_at       = now()
RETURNING name, device_types, artifact_count, modified_at,
    last_synced_at, created_at, updated_at;

-- name: ListMenderReleases :many
-- Admin list / picker source. Filters by case-insensitive substring
-- match on name; sorted newest-first. No pagination cursor — release
-- counts in a normal Mender tenant are O(100s), well below the
-- page_size cap.
SELECT name, device_types, artifact_count, modified_at,
       last_synced_at, created_at, updated_at
FROM mender_releases
WHERE
    sqlc.narg(search)::TEXT IS NULL
    OR name ILIKE '%' || sqlc.narg(search)::TEXT || '%'
ORDER BY modified_at DESC NULLS LAST, name DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: PruneStaleMenderReleases :execrows
-- Drop rows whose last_synced_at is older than the timestamp captured
-- at the start of the latest sync pass. Combined with UpsertMenderRelease
-- this keeps the cache consistent with the upstream truth.
DELETE FROM mender_releases
WHERE last_synced_at < $1;
