-- name: AppendAuditEvent :exec
INSERT INTO audit_events (
    id, occurred_at, actor_id, actor_email, action,
    subject_type, subject_id, severity, metadata
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
);

-- name: ListAuditEvents :many
SELECT id, occurred_at, actor_id, actor_email, action,
       subject_type, subject_id, severity, metadata
FROM audit_events
WHERE
    (sqlc.narg(from_ts)::TIMESTAMPTZ IS NULL OR occurred_at >= sqlc.narg(from_ts)::TIMESTAMPTZ)
    AND (sqlc.narg(to_ts)::TIMESTAMPTZ IS NULL OR occurred_at <= sqlc.narg(to_ts)::TIMESTAMPTZ)
    AND (sqlc.narg(actor_id)::UUID IS NULL OR actor_id = sqlc.narg(actor_id)::UUID)
    AND (sqlc.narg(subject_type)::TEXT IS NULL OR subject_type = sqlc.narg(subject_type)::TEXT)
    AND (sqlc.narg(subject_id)::TEXT IS NULL OR subject_id = sqlc.narg(subject_id)::TEXT)
    AND (sqlc.narg(action)::TEXT IS NULL OR action = sqlc.narg(action)::TEXT)
    AND (sqlc.narg(severity)::TEXT IS NULL OR severity = sqlc.narg(severity)::TEXT)
    AND (
        sqlc.narg(cursor_occurred_at)::TIMESTAMPTZ IS NULL
        OR (occurred_at, id) < (sqlc.narg(cursor_occurred_at)::TIMESTAMPTZ, sqlc.narg(cursor_id)::UUID)
    )
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(page_size)::INTEGER;
