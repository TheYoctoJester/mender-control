-- name: GetDeployment :one
SELECT id, name, initiated_by_user_id, release_id, target_device_ids,
       status, chunk_size, statistics, started_at, finished_at,
       aborted_at, aborted_by, created_at, updated_at, organization_id
FROM deployments
WHERE id = $1;

-- name: CreateDeployment :one
INSERT INTO deployments (
    id, name, initiated_by_user_id, release_id, target_device_ids,
    status, chunk_size, statistics, created_at, updated_at, organization_id
) VALUES (
    gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
)
RETURNING id, name, initiated_by_user_id, release_id, target_device_ids,
    status, chunk_size, statistics, started_at, finished_at,
    aborted_at, aborted_by, created_at, updated_at, organization_id;

-- name: UpdateDeploymentStatus :exec
UPDATE deployments
SET status      = $2,
    statistics  = $3,
    started_at  = $4,
    finished_at = $5,
    updated_at  = $6
WHERE id = $1;

-- name: UpdateDeploymentAbort :exec
UPDATE deployments
SET status      = 'aborted',
    aborted_at  = $2,
    aborted_by  = $3,
    updated_at  = $2
WHERE id = $1;

-- name: ListDeployments :many
SELECT id, name, initiated_by_user_id, release_id, target_device_ids,
       status, chunk_size, statistics, started_at, finished_at,
       aborted_at, aborted_by, created_at, updated_at, organization_id
FROM deployments
WHERE
    (sqlc.narg(initiated_by)::UUID IS NULL OR initiated_by_user_id = sqlc.narg(initiated_by)::UUID)
    AND (sqlc.narg(status)::TEXT IS NULL OR status = sqlc.narg(status)::TEXT)
    AND (sqlc.narg(org_ids)::UUID[] IS NULL OR organization_id = ANY(sqlc.narg(org_ids)::UUID[]))
    AND (
        sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
        OR (created_at, id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: CreateMenderDeployment :one
INSERT INTO mender_deployments (
    id, deployment_id, chunk_index, chunk_total, device_ids,
    status, creation_status, created_at, updated_at
) VALUES (
    gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING id, deployment_id, chunk_index, chunk_total, mender_deployment_id,
    device_ids, status, creation_status, creation_error, creation_attempts,
    last_polled_at, next_poll_at, consecutive_unchanged_polls,
    statistics, created_at, updated_at;

-- name: GetMenderDeployment :one
SELECT id, deployment_id, chunk_index, chunk_total, mender_deployment_id,
       device_ids, status, creation_status, creation_error, creation_attempts,
       last_polled_at, next_poll_at, consecutive_unchanged_polls,
       statistics, created_at, updated_at
FROM mender_deployments
WHERE id = $1;

-- name: ListMenderDeploymentsByDeployment :many
SELECT id, deployment_id, chunk_index, chunk_total, mender_deployment_id,
       device_ids, status, creation_status, creation_error, creation_attempts,
       last_polled_at, next_poll_at, consecutive_unchanged_polls,
       statistics, created_at, updated_at
FROM mender_deployments
WHERE deployment_id = $1
ORDER BY chunk_index;

-- name: ListPendingMenderChunks :many
-- Chunks the worker still needs to create against Mender Server.
-- Ordered by created_at so older requests get attention first.
SELECT id, deployment_id, chunk_index, chunk_total, mender_deployment_id,
       device_ids, status, creation_status, creation_error, creation_attempts,
       last_polled_at, next_poll_at, consecutive_unchanged_polls,
       statistics, created_at, updated_at
FROM mender_deployments
WHERE creation_status = 'pending_create'
ORDER BY created_at ASC
LIMIT sqlc.arg(lim)::INTEGER;

-- name: ListPollableMenderChunks :many
-- Chunks ripe for status polling. Excludes terminal statuses and
-- chunks whose creation hasn't succeeded yet.
SELECT id, deployment_id, chunk_index, chunk_total, mender_deployment_id,
       device_ids, status, creation_status, creation_error, creation_attempts,
       last_polled_at, next_poll_at, consecutive_unchanged_polls,
       statistics, created_at, updated_at
FROM mender_deployments
WHERE creation_status = 'created'
  AND status NOT IN ('finished', 'aborted')
  AND (next_poll_at IS NULL OR next_poll_at <= sqlc.arg(now)::TIMESTAMPTZ)
ORDER BY next_poll_at NULLS FIRST
LIMIT sqlc.arg(lim)::INTEGER;

-- name: UpdateMenderChunkCreationSuccess :exec
UPDATE mender_deployments
SET creation_status      = 'created',
    mender_deployment_id = $2,
    creation_attempts    = creation_attempts + 1,
    next_poll_at         = $3,
    updated_at           = $4
WHERE id = $1;

-- name: UpdateMenderChunkCreationFailure :exec
UPDATE mender_deployments
SET creation_status   = 'create_failed',
    creation_error    = $2,
    creation_attempts = creation_attempts + 1,
    updated_at        = $3
WHERE id = $1;

-- name: UpdateMenderChunkPollResult :exec
UPDATE mender_deployments
SET status                       = $2,
    statistics                   = $3,
    last_polled_at               = $4,
    next_poll_at                 = $5,
    consecutive_unchanged_polls  = $6,
    updated_at                   = $4
WHERE id = $1;

-- name: ListUserDeployments :many
SELECT id, name, initiated_by_user_id, release_id, target_device_ids,
       status, chunk_size, statistics, started_at, finished_at,
       aborted_at, aborted_by, created_at, updated_at, organization_id
FROM deployments
WHERE initiated_by_user_id = sqlc.arg(initiated_by)::UUID
  AND (
      sqlc.narg(cursor_created_at)::TIMESTAMPTZ IS NULL
      OR (created_at, id) < (sqlc.narg(cursor_created_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
  )
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: ListDeploymentsTargetingDevice :many
-- Used by the per-device detail page to show "what deployments
-- has this device been part of". target_device_ids is a JSONB
-- array of stringified UUIDs; @> with a single-element array
-- benefits from the gin index on target_device_ids if one is
-- defined later.
SELECT id, name, initiated_by_user_id, release_id, target_device_ids,
       status, chunk_size, statistics, started_at, finished_at,
       aborted_at, aborted_by, created_at, updated_at, organization_id
FROM deployments
WHERE target_device_ids @> sqlc.arg(device_id_jsonb)::JSONB
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;
