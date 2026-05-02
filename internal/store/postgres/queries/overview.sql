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
