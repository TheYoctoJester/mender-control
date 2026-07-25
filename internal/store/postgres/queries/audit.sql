-- name: AppendAuditEvent :exec
INSERT INTO audit_events (
    id, occurred_at, actor_id, actor_email, action,
    subject_type, subject_id, severity, metadata, organization_id
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
);

-- name: DeleteAuditEventsOlderThan :execrows
-- Retention pruning. Drops every audit row whose occurred_at is
-- strictly older than the supplied cutoff. The append-only contract
-- in 02-architecture.md §8 is not violated here: this is the
-- explicit retention compaction the doc reserves for a maintenance
-- job, not a per-row UPDATE/DELETE.
DELETE FROM audit_events
WHERE occurred_at < sqlc.arg(cutoff)::TIMESTAMPTZ;

-- name: ListAuditEvents :many
SELECT id, occurred_at, actor_id, actor_email, action,
       subject_type, subject_id, severity, metadata, organization_id
FROM audit_events
WHERE
    (sqlc.narg(from_ts)::TIMESTAMPTZ IS NULL OR occurred_at >= sqlc.narg(from_ts)::TIMESTAMPTZ)
    AND (sqlc.narg(to_ts)::TIMESTAMPTZ IS NULL OR occurred_at <= sqlc.narg(to_ts)::TIMESTAMPTZ)
    AND (sqlc.narg(actor_id)::UUID IS NULL OR actor_id = sqlc.narg(actor_id)::UUID)
    AND (sqlc.narg(subject_type)::TEXT IS NULL OR subject_type = sqlc.narg(subject_type)::TEXT)
    AND (sqlc.narg(subject_id)::TEXT IS NULL OR subject_id = sqlc.narg(subject_id)::TEXT)
    AND (sqlc.narg(action)::TEXT IS NULL OR action = sqlc.narg(action)::TEXT)
    AND (sqlc.narg(severity)::TEXT IS NULL OR severity = sqlc.narg(severity)::TEXT)
    AND (sqlc.narg(org_ids)::UUID[] IS NULL OR organization_id = ANY(sqlc.narg(org_ids)::UUID[]))
    AND (
        sqlc.narg(cursor_occurred_at)::TIMESTAMPTZ IS NULL
        OR (occurred_at, id) < (sqlc.narg(cursor_occurred_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;

-- name: ListEndUserAudit :many
-- End-user audit feed: events where the caller is the actor, OR
-- the subject is a device they actively own. The
-- actively_owned_devices CTE is materialised once per call;
-- subject_id values are stored as TEXT so we compare to the
-- string form of the device UUID.
WITH actively_owned_devices AS (
    SELECT device_id::TEXT AS device_id_text
    FROM ownerships
    WHERE owner_id = sqlc.arg(user_id)::UUID
      AND unassigned_at IS NULL
)
SELECT id, occurred_at, actor_id, actor_email, action,
       subject_type, subject_id, severity, metadata, organization_id
FROM audit_events
WHERE (
        actor_id = sqlc.arg(user_id)::UUID
        OR (
            subject_type = 'device'
            AND subject_id IN (SELECT device_id_text FROM actively_owned_devices)
        )
    )
    AND (sqlc.narg(from_ts)::TIMESTAMPTZ IS NULL OR occurred_at >= sqlc.narg(from_ts)::TIMESTAMPTZ)
    AND (sqlc.narg(to_ts)::TIMESTAMPTZ IS NULL OR occurred_at <= sqlc.narg(to_ts)::TIMESTAMPTZ)
    AND (
        sqlc.narg(cursor_occurred_at)::TIMESTAMPTZ IS NULL
        OR (occurred_at, id) < (sqlc.narg(cursor_occurred_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;
