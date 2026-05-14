-- name: OverviewDeviceCounts :one
-- Single-row aggregator: count devices by status. Used by the
-- admin overview page; the SQL is one scan over devices, well
-- under a millisecond on any v1-sized fleet.
SELECT
    COUNT(*)::INTEGER                                     AS total,
    COUNT(*) FILTER (WHERE status = 'accepted')::INTEGER  AS accepted,
    COUNT(*) FILTER (WHERE status = 'pending')::INTEGER   AS pending,
    COUNT(*) FILTER (WHERE status = 'rejected')::INTEGER  AS rejected,
    COUNT(*) FILTER (WHERE status = 'preauthorized')::INTEGER AS preauthorized,
    COUNT(*) FILTER (WHERE status = 'noauth')::INTEGER    AS noauth
FROM devices;

-- name: OverviewDeploymentCounts :one
SELECT
    COUNT(*)::INTEGER                                            AS total,
    COUNT(*) FILTER (WHERE status = 'pending')::INTEGER          AS pending,
    COUNT(*) FILTER (WHERE status = 'in_progress')::INTEGER      AS in_progress,
    COUNT(*) FILTER (WHERE status = 'finished')::INTEGER         AS finished,
    COUNT(*) FILTER (WHERE status = 'failed')::INTEGER           AS failed,
    COUNT(*) FILTER (WHERE status = 'partial_failure')::INTEGER  AS partial_failure,
    COUNT(*) FILTER (WHERE status = 'aborted')::INTEGER          AS aborted
FROM deployments;

-- name: OverviewChannelCounts :one
SELECT
    (SELECT COUNT(*) FROM channels)::INTEGER                                     AS total_channels,
    (SELECT COUNT(*) FROM channels WHERE visible = TRUE)::INTEGER                AS visible_channels,
    (SELECT COUNT(*) FROM listings)::INTEGER                                     AS total_listings,
    (SELECT COUNT(DISTINCT user_id) FROM channel_subscribers)::INTEGER           AS subscribed_users;

-- name: OverviewDeviceCountsForOrgs :one
-- Org-admin dashboard counts. Scoped to devices whose
-- organization_id is in the supplied set. Empty array yields zero
-- counts via the predicate's empty-list short-circuit (= ANY of
-- an empty array is always false).
SELECT
    COUNT(*)::INTEGER                                         AS total,
    COUNT(*) FILTER (WHERE status = 'accepted')::INTEGER      AS accepted,
    COUNT(*) FILTER (WHERE status = 'pending')::INTEGER       AS pending,
    COUNT(*) FILTER (WHERE status = 'rejected')::INTEGER      AS rejected,
    COUNT(*) FILTER (WHERE status = 'preauthorized')::INTEGER AS preauthorized,
    COUNT(*) FILTER (WHERE status = 'noauth')::INTEGER        AS noauth
FROM devices
WHERE organization_id = ANY(sqlc.arg(org_ids)::UUID[]);

-- name: OverviewDeviceTypesForOrgs :many
-- Org-admin dashboard "Device types" card. Top N most-populous
-- device types in the caller's admin orgs. Empty/null device
-- types are filtered out.
SELECT
    device_type,
    COUNT(*)::INTEGER AS count
FROM devices
WHERE organization_id = ANY(sqlc.arg(org_ids)::UUID[])
  AND device_type IS NOT NULL
  AND device_type <> ''
GROUP BY device_type
ORDER BY count DESC, device_type ASC
LIMIT sqlc.arg(top)::INTEGER;

-- name: OverviewDeviceCountsForOwner :one
-- Regular-user dashboard counts. Scoped to devices the user
-- actively owns via the ownerships partial index (unassigned_at
-- IS NULL).
SELECT
    COUNT(*)::INTEGER                                           AS total,
    COUNT(*) FILTER (WHERE d.status = 'accepted')::INTEGER      AS accepted,
    COUNT(*) FILTER (WHERE d.status = 'pending')::INTEGER       AS pending,
    COUNT(*) FILTER (WHERE d.status = 'rejected')::INTEGER      AS rejected,
    COUNT(*) FILTER (WHERE d.status = 'preauthorized')::INTEGER AS preauthorized,
    COUNT(*) FILTER (WHERE d.status = 'noauth')::INTEGER        AS noauth
FROM devices AS d
INNER JOIN ownerships AS o
    ON o.device_id = d.id AND o.unassigned_at IS NULL
WHERE o.owner_id = sqlc.arg(owner_id)::UUID;
