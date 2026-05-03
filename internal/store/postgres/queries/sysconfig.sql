-- name: GetSystemConfig :one
SELECT
    mender_server_url, mender_pat_state, mender_pat_expires_at,
    mender_pat_last_verified_at, mender_webhook_secret,
    branding_primary_color, branding_secondary_color,
    branding_logo_url, branding_product_name,
    poll_base_interval_seconds, device_sync_interval_seconds,
    audit_retention_days, session_duration_seconds,
    updated_at, updated_by
FROM system_config
WHERE id = 1;

-- name: UpdateSystemConfig :exec
UPDATE system_config
SET
    mender_server_url            = $1,
    mender_pat_state             = $2,
    mender_pat_expires_at        = $3,
    mender_pat_last_verified_at  = $4,
    mender_webhook_secret        = $5,
    branding_primary_color       = $6,
    branding_secondary_color     = $7,
    branding_logo_url            = $8,
    branding_product_name        = $9,
    poll_base_interval_seconds   = $10,
    device_sync_interval_seconds = $11,
    audit_retention_days         = $12,
    session_duration_seconds     = $13,
    updated_at                   = $14,
    updated_by                   = $15
WHERE id = 1;
