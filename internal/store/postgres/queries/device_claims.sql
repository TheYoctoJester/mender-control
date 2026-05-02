-- name: GetClaim :one
SELECT id, device_id, organization_id, claimant_id, status, note,
       resolved_at, resolved_by, resolution_note, created_at, updated_at
FROM device_claims
WHERE id = $1;

-- name: CreateClaim :one
-- Pending uniqueness is enforced by the partial unique index
-- uq_device_claims_pending; the caller maps a 23505 to
-- ErrAlreadyPending.
INSERT INTO device_claims (
    id, device_id, organization_id, claimant_id, status, note,
    created_at, updated_at
) VALUES (
    coalesce(sqlc.narg(id)::UUID, gen_random_uuid()),
    $1, $2, $3, 'pending', $4,
    now(), now()
)
RETURNING id, device_id, organization_id, claimant_id, status, note,
          resolved_at, resolved_by, resolution_note, created_at, updated_at;

-- name: ResolveClaim :one
-- Flips a pending claim to a terminal state. The caller verifies
-- the row was pending; the WHERE clause double-guards so a stale
-- read can't accidentally re-resolve.
UPDATE device_claims
SET status          = $2,
    resolved_at     = now(),
    resolved_by     = sqlc.narg(resolved_by)::UUID,
    resolution_note = $3,
    updated_at      = now()
WHERE id = $1 AND status = 'pending'
RETURNING id, device_id, organization_id, claimant_id, status, note,
          resolved_at, resolved_by, resolution_note, created_at, updated_at;

-- name: CancelClaim :one
-- Claimant-scoped cancel. Returns no rows if the id is not the
-- caller's pending claim; the caller maps that to ErrNotFound.
UPDATE device_claims
SET status          = 'cancelled',
    resolved_at     = now(),
    resolved_by     = sqlc.arg(claimant_id)::UUID,
    updated_at      = now()
WHERE id = sqlc.arg(id)::UUID
  AND claimant_id = sqlc.arg(claimant_id)::UUID
  AND status = 'pending'
RETURNING id, device_id, organization_id, claimant_id, status, note,
          resolved_at, resolved_by, resolution_note, created_at, updated_at;

-- name: PendingClaimForUserAndDevice :one
SELECT id, device_id, organization_id, claimant_id, status, note,
       resolved_at, resolved_by, resolution_note, created_at, updated_at
FROM device_claims
WHERE claimant_id = $1 AND device_id = $2 AND status = 'pending';

-- name: ListPendingClaimsForDevice :many
-- Joins users + devices so the admin row renders without a
-- second round-trip.
SELECT dc.id, dc.device_id, dc.organization_id, dc.claimant_id, dc.status,
       dc.note, dc.resolved_at, dc.resolved_by, dc.resolution_note,
       dc.created_at, dc.updated_at,
       u.email AS claimant_email,
       u.display_name AS claimant_display_name,
       d.name AS device_name,
       d.device_type AS device_type
FROM device_claims dc
JOIN users u   ON u.id = dc.claimant_id
JOIN devices d ON d.id = dc.device_id
WHERE dc.device_id = $1 AND dc.status = 'pending'
ORDER BY dc.created_at ASC, dc.id ASC;

-- name: ListPendingClaimsForOrgs :many
SELECT dc.id, dc.device_id, dc.organization_id, dc.claimant_id, dc.status,
       dc.note, dc.resolved_at, dc.resolved_by, dc.resolution_note,
       dc.created_at, dc.updated_at,
       u.email AS claimant_email,
       u.display_name AS claimant_display_name,
       d.name AS device_name,
       d.device_type AS device_type
FROM device_claims dc
JOIN users u   ON u.id = dc.claimant_id
JOIN devices d ON d.id = dc.device_id
WHERE dc.status = 'pending'
  AND dc.organization_id = ANY(sqlc.arg(org_ids)::UUID[])
ORDER BY dc.created_at ASC, dc.id ASC;

-- name: CountPendingClaimsForOrgs :one
SELECT COUNT(*)::BIGINT AS n
FROM device_claims
WHERE status = 'pending'
  AND organization_id = ANY(sqlc.arg(org_ids)::UUID[]);

-- name: ListClaimsForUser :many
-- includeResolved=false → just status='pending'; true → all rows.
SELECT dc.id, dc.device_id, dc.organization_id, dc.claimant_id, dc.status,
       dc.note, dc.resolved_at, dc.resolved_by, dc.resolution_note,
       dc.created_at, dc.updated_at,
       u.email AS claimant_email,
       u.display_name AS claimant_display_name,
       d.name AS device_name,
       d.device_type AS device_type
FROM device_claims dc
JOIN users u   ON u.id = dc.claimant_id
JOIN devices d ON d.id = dc.device_id
WHERE dc.claimant_id = $1
  AND (sqlc.arg(include_resolved)::BOOLEAN OR dc.status = 'pending')
ORDER BY dc.created_at DESC, dc.id DESC
LIMIT 200;

-- name: AutoRejectClaimsForDevice :many
-- Cascade entry-point: every pending claim for the device flips
-- to auto_rejected. resolution_note carries the AutoRejectReason
-- so the audit log knows which cascade fired.
UPDATE device_claims
SET status          = 'auto_rejected',
    resolved_at     = now(),
    resolved_by     = sqlc.narg(resolved_by)::UUID,
    resolution_note = $2,
    updated_at      = now()
WHERE device_id = $1 AND status = 'pending'
RETURNING id, device_id, organization_id, claimant_id, status, note,
          resolved_at, resolved_by, resolution_note, created_at, updated_at;

-- name: AutoRejectClaimsForUserInOrg :many
-- Member-removed cascade: that user's pending claims for devices
-- in the org go away.
UPDATE device_claims
SET status          = 'auto_rejected',
    resolved_at     = now(),
    resolved_by     = sqlc.narg(resolved_by)::UUID,
    resolution_note = $3,
    updated_at      = now()
WHERE claimant_id = $1 AND organization_id = $2 AND status = 'pending'
RETURNING id, device_id, organization_id, claimant_id, status, note,
          resolved_at, resolved_by, resolution_note, created_at, updated_at;

-- name: AutoRejectClaimsForUser :many
-- Claimant-disabled cascade: every pending claim by the user is
-- invalidated (across all orgs they are a member of). Disabled
-- users cannot log in to use a device, so accepting these would
-- write ownership rows pointing at unreachable accounts.
UPDATE device_claims
SET status          = 'auto_rejected',
    resolved_at     = now(),
    resolved_by     = sqlc.narg(resolved_by)::UUID,
    resolution_note = $2,
    updated_at      = now()
WHERE claimant_id = $1 AND status = 'pending'
RETURNING id, device_id, organization_id, claimant_id, status, note,
          resolved_at, resolved_by, resolution_note, created_at, updated_at;
