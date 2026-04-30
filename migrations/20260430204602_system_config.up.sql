-- system_config singleton per docs/planning/06-database-schema.md §4.11.
-- Always exactly one row (id = 1). UPDATE-only after the seed insert.

CREATE TABLE system_config (
    id                           INTEGER      PRIMARY KEY DEFAULT 1,
    mender_server_url            VARCHAR(512) NOT NULL DEFAULT '',
    mender_pat_state             VARCHAR(32)  NOT NULL DEFAULT 'unconfigured',
    mender_pat_expires_at        TIMESTAMPTZ,
    mender_pat_last_verified_at  TIMESTAMPTZ,
    mender_webhook_secret        BYTEA,
    branding_primary_color       VARCHAR(7)   NOT NULL DEFAULT '#000000',
    branding_logo_url            VARCHAR(512) NOT NULL DEFAULT '',
    branding_product_name        VARCHAR(128) NOT NULL DEFAULT 'Mender Control',
    poll_base_interval_seconds   INTEGER      NOT NULL DEFAULT 30,
    device_sync_interval_seconds INTEGER      NOT NULL DEFAULT 900,
    audit_retention_days         INTEGER      NOT NULL DEFAULT 365,
    session_duration_seconds     INTEGER      NOT NULL DEFAULT 86400,
    updated_at                   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_by                   UUID,

    CONSTRAINT ck_system_config_singleton CHECK (id = 1),
    CONSTRAINT ck_system_config_pat_state CHECK (mender_pat_state IN
        ('unconfigured', 'valid', 'expiring_soon', 'expiring_imminent', 'invalid', 'unknown')),
    CONSTRAINT ck_system_config_color     CHECK (branding_primary_color ~ '^#[0-9a-fA-F]{6}$'),
    CONSTRAINT ck_system_config_intervals CHECK (
        poll_base_interval_seconds >= 5 AND
        device_sync_interval_seconds >= 60 AND
        audit_retention_days >= 1 AND
        session_duration_seconds >= 300
    ),
    CONSTRAINT fk_system_config_updated_by
        FOREIGN KEY (updated_by) REFERENCES users(id)
        ON DELETE SET NULL ON UPDATE NO ACTION
);

INSERT INTO system_config (id) VALUES (1) ON CONFLICT DO NOTHING;
