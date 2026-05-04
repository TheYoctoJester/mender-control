-- Squashed baseline schema, 2026-05-03.
--
-- Replaces the per-slice migrations 20260430195319_initial_schema
-- through 20260504080000_branding_secondary_color. The accumulated
-- effect of those iterations is captured here, freed of the data-
-- fixup / column-rename kludges they needed during development:
-- the customer_admin → platform_admin enum rename, the two-step
-- nullable-add-then-NOT-NULL pattern for devices.organization_id,
-- the catalog → channel + catalog_release → listing rename pass,
-- the rebrand backfill that flipped existing rows from #000000 to
-- #921267, and the slice-11 backfill of pre-org users into the
-- Default Org.
--
-- Ordered top-to-bottom by dependency: extensions → auth (users,
-- sessions) → orgs (organizations, organization_members) →
-- devices + ownership → release/channel cache → deployments →
-- audit → system + claims. Each table block opens with a
-- docs/planning/06-database-schema.md section reference so the
-- design rationale is one click away.
--
-- Bootstrap data (system_config singleton + Default Organization)
-- lives at the very bottom as ON CONFLICT DO NOTHING inserts so
-- the file is idempotent against an already-seeded DB.
--
-- River's own tables and golang-migrate's schema_migrations are
-- intentionally NOT in scope here — River creates its own on
-- worker startup (cmd/api wires this via postgres.MigrateRiver),
-- and golang-migrate manages its own bookkeeping.
--
-- Upgrading from a pre-baseline DB:
-- ---------------------------------
-- An operator with a DB that ran the old per-slice migrations has
-- a `schema_migrations` table pointing at a deleted version
-- (e.g. 20260504080000). To resume tracking against this baseline
-- without re-applying the schema:
--
--     UPDATE schema_migrations
--        SET version = 20260504100000, dirty = false;
--
-- For a fresh install just `make dev-up && make migrate-up`.

-- =========================================================================
-- 1. Extensions
-- =========================================================================

CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- =========================================================================
-- 2. Auth: users + sessions
-- =========================================================================
-- See docs/planning/06-database-schema.md §4.1 (users), §4.2 (sessions).
-- The id column is gen_random_uuid()-defaulted; sessions.id is the
-- opaque cookie value chosen client-side and is therefore VARCHAR.
-- Roles are platform-level: platform_admin (system-wide admin) and
-- regular (everyone else). Per-org roles live in organization_members
-- and are independent of this column.

CREATE TABLE users (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    email           VARCHAR(320) NOT NULL,
    display_name    VARCHAR(256) NOT NULL,
    role            VARCHAR(32)  NOT NULL,
    status          VARCHAR(32)  NOT NULL DEFAULT 'active',
    password_hash   VARCHAR(255) NOT NULL,
    last_login_at   TIMESTAMPTZ,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT uq_users_email     UNIQUE (email),
    CONSTRAINT ck_users_role      CHECK (role IN ('platform_admin', 'regular')),
    CONSTRAINT ck_users_status    CHECK (status IN ('active', 'disabled')),
    CONSTRAINT ck_users_email_lc  CHECK (email = lower(email))
);

CREATE INDEX ix_users_role_status   ON users (role, status);
CREATE INDEX ix_users_created_at_id ON users (created_at DESC, id DESC);

-- Session impersonation: when an admin acts as another user, the
-- session row's user_id stays the admin (so the admin's own
-- identity is recoverable on stop) and impersonated_user_id
-- carries the target. The auth layer treats requests as if from
-- the impersonated user.
CREATE TABLE sessions (
    id                    VARCHAR(64)  PRIMARY KEY,
    user_id               UUID         NOT NULL,
    impersonated_user_id  UUID,
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),
    expires_at            TIMESTAMPTZ  NOT NULL,
    ip_addr               INET,
    user_agent            VARCHAR(256),

    CONSTRAINT fk_sessions_user_id
        FOREIGN KEY (user_id) REFERENCES users(id)
        ON DELETE CASCADE ON UPDATE NO ACTION,
    CONSTRAINT fk_sessions_impersonated_user_id
        FOREIGN KEY (impersonated_user_id) REFERENCES users(id)
        ON DELETE CASCADE ON UPDATE NO ACTION
);

CREATE INDEX ix_sessions_user_id    ON sessions (user_id);
CREATE INDEX ix_sessions_expires_at ON sessions (expires_at);
CREATE INDEX ix_sessions_impersonated_user_id
    ON sessions (impersonated_user_id) WHERE impersonated_user_id IS NOT NULL;

-- =========================================================================
-- 3. Organizations
-- =========================================================================
-- See docs/planning/06-database-schema.md §4.13 (organizations),
-- §4.14 (organization_members) and 04-domain-model.md §15. Orgs are
-- MC-internal groupings (each MC instance still talks to exactly
-- one Mender Server tenant). The per-org role lives on the
-- membership row and is admin/member; the global users.role is
-- orthogonal.

CREATE TABLE organizations (
    id          UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name        VARCHAR(256) NOT NULL,
    description TEXT         NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT uq_organizations_name            UNIQUE (name),
    CONSTRAINT ck_organizations_name_len        CHECK (char_length(name) BETWEEN 1 AND 256),
    CONSTRAINT ck_organizations_description_len CHECK (char_length(description) <= 8192)
);

CREATE INDEX ix_organizations_created_at_id ON organizations (created_at DESC, id DESC);

CREATE TABLE organization_members (
    user_id         UUID        NOT NULL,
    organization_id UUID        NOT NULL,
    role            VARCHAR(16) NOT NULL,
    joined_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

    PRIMARY KEY (user_id, organization_id),
    CONSTRAINT fk_org_members_user
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT fk_org_members_organization
        FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT ck_org_members_role CHECK (role IN ('admin', 'member'))
);

CREATE INDEX ix_org_members_org_role ON organization_members (organization_id, role);
CREATE INDEX ix_org_members_user     ON organization_members (user_id);

-- =========================================================================
-- 4. Devices + ownership
-- =========================================================================
-- See docs/planning/06-database-schema.md §4.4 (devices), §4.5
-- (ownerships). The device id is the Mender Server UUID copied
-- verbatim — devices are a synced cache, not locally generated.
-- organization_id is NOT NULL with a default of the Default Org;
-- worker-synced devices land there until an admin reassigns them.

CREATE TABLE devices (
    id                    UUID         PRIMARY KEY,
    name                  VARCHAR(256) NOT NULL DEFAULT '',
    status                VARCHAR(32)  NOT NULL,
    device_type           VARCHAR(256) NOT NULL,
    installed_artifact    VARCHAR(256) NOT NULL DEFAULT '',
    last_seen_at          TIMESTAMPTZ,
    last_inventory_sync   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    inventory_attrs       JSONB        NOT NULL DEFAULT '{}'::jsonb,
    tags                  JSONB        NOT NULL DEFAULT '{}'::jsonb,
    organization_id       UUID         NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    search_text           TEXT         GENERATED ALWAYS AS (
                              coalesce(name, '') || ' ' ||
                              coalesce(device_type, '') || ' ' ||
                              coalesce(installed_artifact, '') || ' ' ||
                              coalesce(inventory_attrs::text, '')
                          ) STORED,
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT ck_devices_status CHECK (status IN
        ('accepted', 'pending', 'rejected', 'preauthorized', 'noauth', 'decommissioned')),
    CONSTRAINT fk_devices_organization
        FOREIGN KEY (organization_id) REFERENCES organizations(id)
        ON DELETE RESTRICT ON UPDATE NO ACTION
);

CREATE INDEX ix_devices_status            ON devices (status);
CREATE INDEX ix_devices_device_type       ON devices (device_type);
CREATE INDEX ix_devices_last_seen_at      ON devices (last_seen_at DESC NULLS LAST);
CREATE INDEX ix_devices_created_at_id     ON devices (created_at DESC, id DESC);
CREATE INDEX ix_devices_organization      ON devices (organization_id);
CREATE INDEX gix_devices_inventory_attrs  ON devices USING GIN (inventory_attrs);
CREATE INDEX gix_devices_tags             ON devices USING GIN (tags);
CREATE INDEX gix_devices_search_text_trgm ON devices USING GIN (search_text gin_trgm_ops);

-- Ownerships: at most one active row per device (partial unique
-- index). Reassign is a transaction (UPDATE old SET unassigned_at,
-- INSERT new); the unique constraint applies at commit time so the
-- two-statement transition stays atomic.
CREATE TABLE ownerships (
    id              UUID          PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id       UUID          NOT NULL,
    owner_id        UUID          NOT NULL,
    assigned_at     TIMESTAMPTZ   NOT NULL DEFAULT now(),
    assigned_by     UUID          NOT NULL,
    unassigned_at   TIMESTAMPTZ,
    unassigned_by   UUID,
    notes           VARCHAR(1000) NOT NULL DEFAULT '',

    CONSTRAINT fk_ownerships_device_id
        FOREIGN KEY (device_id) REFERENCES devices(id)
        ON DELETE CASCADE ON UPDATE NO ACTION,
    CONSTRAINT fk_ownerships_owner_id
        FOREIGN KEY (owner_id) REFERENCES users(id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,
    CONSTRAINT fk_ownerships_assigned_by
        FOREIGN KEY (assigned_by) REFERENCES users(id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,
    CONSTRAINT fk_ownerships_unassigned_by
        FOREIGN KEY (unassigned_by) REFERENCES users(id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,

    CONSTRAINT ck_ownerships_unassign_consistent
        CHECK ((unassigned_at IS NULL) = (unassigned_by IS NULL))
);

CREATE UNIQUE INDEX uq_ownerships_active_per_device
    ON ownerships (device_id) WHERE unassigned_at IS NULL;
CREATE INDEX ix_ownerships_owner_id_active
    ON ownerships (owner_id) WHERE unassigned_at IS NULL;
CREATE INDEX ix_ownerships_device_id_history
    ON ownerships (device_id, assigned_at DESC);

-- =========================================================================
-- 5. Mender release cache + channel/listing curation
-- =========================================================================
-- See docs/planning/06-database-schema.md §4.6 (listings), §4.16
-- (channels), §4.17 (channel_listings), §4.18 (channel_subscribers),
-- §4.19 (mender_releases). Mental model:
--
--   Mender release   = the binary uploaded to Mender Server. Cached
--                      locally in `mender_releases`; pruned on each
--                      sync pass (last_synced_at < pass-start vanishes).
--   Listing          = curated wrapper around a release with display
--                      metadata (name, description, changelog,
--                      compatibility list).
--   Channel          = admin-curated, named container of listings.
--                      Per-channel `visible` is the kill switch.
--   Subscriber       = a user who can see a channel's listings.

-- mender_releases: read-only to the API; the worker's release_sync
-- job is the writer. The PK is the release name itself — Mender
-- Server enforces its uniqueness and there's no other stable id.
CREATE TABLE mender_releases (
    name              VARCHAR(256) PRIMARY KEY,
    device_types      JSONB        NOT NULL DEFAULT '[]'::jsonb,
    artifact_count    INTEGER      NOT NULL DEFAULT 0,
    modified_at       TIMESTAMPTZ,
    last_synced_at    TIMESTAMPTZ  NOT NULL,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT ck_mender_releases_name_len
        CHECK (length(name) BETWEEN 1 AND 256),
    CONSTRAINT ck_mender_releases_artifact_count_nonneg
        CHECK (artifact_count >= 0)
);

-- Hot path: ListMenderReleases sorts by modified_at DESC NULLS LAST
-- so the freshest releases bubble to the top of the picker.
CREATE INDEX ix_mender_releases_modified
    ON mender_releases (modified_at DESC NULLS LAST, name DESC);
CREATE INDEX gix_mender_releases_device_types
    ON mender_releases USING GIN (device_types);

CREATE TABLE listings (
    id                     UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name                   VARCHAR(256) NOT NULL,
    mender_release_name    VARCHAR(256) NOT NULL,
    description            TEXT         NOT NULL DEFAULT '',
    changelog              TEXT         NOT NULL DEFAULT '',
    device_types           JSONB        NOT NULL DEFAULT '[]'::jsonb,
    created_at             TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT uq_listings_mender_release_name UNIQUE (mender_release_name),
    CONSTRAINT ck_listings_description_len     CHECK (length(description) <= 8192),
    CONSTRAINT ck_listings_changelog_len       CHECK (length(changelog) <= 8192)
);

CREATE INDEX ix_listings_created_at_id  ON listings (created_at DESC, id DESC);
CREATE INDEX gix_listings_device_types  ON listings USING GIN (device_types);

CREATE TABLE channels (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name            VARCHAR(256) NOT NULL,
    description     TEXT         NOT NULL DEFAULT '',
    visible         BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT uq_channels_name             UNIQUE (name),
    CONSTRAINT ck_channels_name_len         CHECK (length(name) BETWEEN 1 AND 256),
    CONSTRAINT ck_channels_description_len  CHECK (length(description) <= 8192)
);

CREATE INDEX ix_channels_created_at_id ON channels (created_at DESC, id DESC);
CREATE INDEX ix_channels_visible       ON channels (visible);

-- M:N channels ↔ listings.
CREATE TABLE channel_listings (
    channel_id  UUID         NOT NULL,
    listing_id  UUID         NOT NULL,
    added_at    TIMESTAMPTZ  NOT NULL DEFAULT now(),
    added_by    UUID,

    PRIMARY KEY (channel_id, listing_id),
    CONSTRAINT fk_channel_listings_channel
        FOREIGN KEY (channel_id) REFERENCES channels(id) ON DELETE CASCADE,
    CONSTRAINT fk_channel_listings_listing
        FOREIGN KEY (listing_id) REFERENCES listings(id) ON DELETE CASCADE,
    CONSTRAINT fk_channel_listings_added_by
        FOREIGN KEY (added_by)   REFERENCES users(id)    ON DELETE SET NULL
);

CREATE INDEX ix_channel_listings_listing ON channel_listings (listing_id);

-- M:N channels ↔ users.
CREATE TABLE channel_subscribers (
    channel_id     UUID         NOT NULL,
    user_id        UUID         NOT NULL,
    subscribed_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
    subscribed_by  UUID,

    PRIMARY KEY (channel_id, user_id),
    CONSTRAINT fk_channel_subscribers_channel
        FOREIGN KEY (channel_id)    REFERENCES channels(id) ON DELETE CASCADE,
    CONSTRAINT fk_channel_subscribers_user
        FOREIGN KEY (user_id)       REFERENCES users(id)    ON DELETE CASCADE,
    CONSTRAINT fk_channel_subscribers_subscribed_by
        FOREIGN KEY (subscribed_by) REFERENCES users(id)    ON DELETE SET NULL
);

CREATE INDEX ix_channel_subscribers_user ON channel_subscribers (user_id);

-- M:N channels ↔ organizations. Every member of a subscribed
-- org gains visibility to the channel; end-user predicates UNION
-- this with channel_subscribers.
CREATE TABLE channel_org_subscribers (
    channel_id      UUID         NOT NULL,
    organization_id UUID         NOT NULL,
    subscribed_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    subscribed_by   UUID,

    PRIMARY KEY (channel_id, organization_id),
    CONSTRAINT fk_channel_org_subscribers_channel
        FOREIGN KEY (channel_id)      REFERENCES channels(id)      ON DELETE CASCADE,
    CONSTRAINT fk_channel_org_subscribers_org
        FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT fk_channel_org_subscribers_subscribed_by
        FOREIGN KEY (subscribed_by)   REFERENCES users(id)         ON DELETE SET NULL
);

CREATE INDEX ix_channel_org_subscribers_org ON channel_org_subscribers (organization_id);

-- =========================================================================
-- 6. Deployments
-- =========================================================================
-- See docs/planning/06-database-schema.md §4.7 (deployments),
-- §4.8 (mender_deployments) and 04-domain-model.md §6.
-- The parent `deployments` row is one per "the user clicked
-- Deploy". `mender_deployments` is one per chunk of devices
-- (chunk_size enforced at the API layer per
-- 03-mender-server-integration.md §5). The aggregated statistics
-- column on each chunk is sufficient for the v1 progress UI;
-- per-device detail is deferred.

CREATE TABLE deployments (
    id                    UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name                  VARCHAR(256) NOT NULL,
    initiated_by_user_id  UUID         NOT NULL,
    release_id            UUID         NOT NULL,
    target_device_ids     JSONB        NOT NULL,
    status                VARCHAR(32)  NOT NULL DEFAULT 'pending',
    chunk_size            INTEGER      NOT NULL,
    statistics            JSONB        NOT NULL DEFAULT '{}'::jsonb,
    started_at            TIMESTAMPTZ,
    finished_at           TIMESTAMPTZ,
    aborted_at            TIMESTAMPTZ,
    aborted_by            UUID,
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT fk_deployments_initiated_by
        FOREIGN KEY (initiated_by_user_id) REFERENCES users(id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,
    CONSTRAINT fk_deployments_release
        FOREIGN KEY (release_id) REFERENCES listings(id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,
    CONSTRAINT fk_deployments_aborted_by
        FOREIGN KEY (aborted_by) REFERENCES users(id)
        ON DELETE RESTRICT ON UPDATE NO ACTION,

    CONSTRAINT ck_deployments_status CHECK (status IN
        ('pending', 'in_progress', 'finished', 'aborted', 'failed', 'partial_failure')),
    CONSTRAINT ck_deployments_chunk_size_positive CHECK (chunk_size > 0),
    CONSTRAINT ck_deployments_aborted_consistent
        CHECK ((aborted_at IS NULL) = (aborted_by IS NULL))
);

CREATE INDEX ix_deployments_initiated_by_created
    ON deployments (initiated_by_user_id, created_at DESC);
CREATE INDEX ix_deployments_status        ON deployments (status);
CREATE INDEX ix_deployments_created_at_id ON deployments (created_at DESC, id DESC);
CREATE INDEX ix_deployments_release       ON deployments (release_id);

CREATE TABLE mender_deployments (
    id                          UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    deployment_id               UUID         NOT NULL,
    chunk_index                 INTEGER      NOT NULL,
    chunk_total                 INTEGER      NOT NULL,
    mender_deployment_id        VARCHAR(64),
    device_ids                  JSONB        NOT NULL,
    status                      VARCHAR(32)  NOT NULL DEFAULT 'pending',
    creation_status             VARCHAR(32)  NOT NULL DEFAULT 'pending_create',
    creation_error              TEXT         NOT NULL DEFAULT '',
    creation_attempts           INTEGER      NOT NULL DEFAULT 0,
    last_polled_at              TIMESTAMPTZ,
    next_poll_at                TIMESTAMPTZ,
    consecutive_unchanged_polls INTEGER      NOT NULL DEFAULT 0,
    statistics                  JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at                  TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at                  TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT fk_mender_deployments_deployment_id
        FOREIGN KEY (deployment_id) REFERENCES deployments(id)
        ON DELETE CASCADE ON UPDATE NO ACTION,
    CONSTRAINT uq_mender_deployments_chunk
        UNIQUE (deployment_id, chunk_index),
    CONSTRAINT ck_mender_deployments_creation_status CHECK (creation_status IN
        ('pending_create', 'created', 'create_failed')),
    CONSTRAINT ck_mender_deployments_chunk_indices
        CHECK (chunk_index >= 0 AND chunk_index < chunk_total)
);

CREATE INDEX ix_mender_deployments_deployment_id
    ON mender_deployments (deployment_id);
CREATE INDEX ix_mender_deployments_next_poll
    ON mender_deployments (next_poll_at)
    WHERE creation_status = 'created' AND status NOT IN ('finished', 'aborted');
CREATE INDEX ix_mender_deployments_creation_status
    ON mender_deployments (creation_status, created_at)
    WHERE creation_status = 'pending_create';

-- =========================================================================
-- 7. Audit log
-- =========================================================================
-- See docs/planning/06-database-schema.md §4.10. Append-only at
-- the application layer; only the maintenance compaction job
-- ever issues DELETE. No FK on actor_id — the audit log must
-- survive user lifecycle (deletes, disables, renames).

CREATE TABLE audit_events (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    actor_id        UUID,
    actor_email     VARCHAR(320) NOT NULL DEFAULT '',
    action          VARCHAR(128) NOT NULL,
    subject_type    VARCHAR(32)  NOT NULL,
    subject_id      VARCHAR(128) NOT NULL,
    severity        VARCHAR(32)  NOT NULL DEFAULT 'info',
    metadata        JSONB        NOT NULL DEFAULT '{}'::jsonb,

    CONSTRAINT ck_audit_severity CHECK (severity IN ('info', 'warning', 'error'))
);

CREATE INDEX ix_audit_occurred_at_id
    ON audit_events (occurred_at DESC, id DESC);
CREATE INDEX ix_audit_actor_occurred
    ON audit_events (actor_id, occurred_at DESC) WHERE actor_id IS NOT NULL;
CREATE INDEX ix_audit_subject
    ON audit_events (subject_type, subject_id);
CREATE INDEX ix_audit_action_occurred
    ON audit_events (action, occurred_at DESC);
CREATE INDEX gix_audit_metadata
    ON audit_events USING GIN (metadata);

-- =========================================================================
-- 8. System config + Mender PAT secret
-- =========================================================================
-- See docs/planning/06-database-schema.md §4.11 (system_config),
-- §4.12 (mender_pat_secret). Both are singletons, id = 1.
--
-- system_config defaults reflect the mender.io rebrand (magenta
-- primary + teal secondary, "Mender Control" product name).
-- mender_webhook_secret and mender_pat_secret.encrypted_token are
-- AES-GCM encrypted with the master key from the env; the API
-- never round-trips plaintext past these tables.

CREATE TABLE system_config (
    id                           INTEGER      PRIMARY KEY DEFAULT 1,
    mender_server_url            VARCHAR(512) NOT NULL DEFAULT '',
    mender_pat_state             VARCHAR(32)  NOT NULL DEFAULT 'unconfigured',
    mender_pat_expires_at        TIMESTAMPTZ,
    mender_pat_last_verified_at  TIMESTAMPTZ,
    mender_webhook_secret        BYTEA,
    branding_primary_color       VARCHAR(7)   NOT NULL DEFAULT '#921267',
    branding_secondary_color     VARCHAR(7)   NOT NULL DEFAULT '#01869E',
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
    CONSTRAINT ck_system_config_color
        CHECK (branding_primary_color ~ '^#[0-9a-fA-F]{6}$'),
    CONSTRAINT ck_system_config_secondary_color
        CHECK (branding_secondary_color ~ '^#[0-9a-fA-F]{6}$'),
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

CREATE TABLE mender_pat_secret (
    id              INTEGER      PRIMARY KEY DEFAULT 1,
    encrypted_token BYTEA        NOT NULL,
    pat_id          VARCHAR(64)  NOT NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT ck_mender_pat_secret_singleton CHECK (id = 1)
);

-- =========================================================================
-- 9. Device claim workflow
-- =========================================================================
-- See docs/planning/04-domain-model.md §16 (Claim) for the full
-- lifecycle and cascade rules.
--
-- A regular org member expresses interest in an unassigned device
-- with a "claim". An org admin (NOT the claimant) accepts or
-- rejects. Accept atomically writes the ownership row and auto-
-- rejects sibling pending claims for the same device. Resolved
-- rows stay around for audit; the partial unique index lets a
-- user re-claim after a reject/cancel.

CREATE TABLE device_claims (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id       UUID         NOT NULL,
    organization_id UUID         NOT NULL,
    claimant_id     UUID         NOT NULL,
    status          VARCHAR(16)  NOT NULL,
    note            TEXT         NOT NULL DEFAULT '',
    resolved_at     TIMESTAMPTZ,
    resolved_by     UUID,
    resolution_note TEXT         NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT fk_device_claims_device
        FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE,
    CONSTRAINT fk_device_claims_organization
        FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT fk_device_claims_claimant
        FOREIGN KEY (claimant_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT fk_device_claims_resolved_by
        FOREIGN KEY (resolved_by) REFERENCES users(id) ON DELETE SET NULL,

    CONSTRAINT ck_device_claims_status CHECK (status IN
        ('pending', 'accepted', 'rejected', 'cancelled', 'auto_rejected')),
    CONSTRAINT ck_device_claims_resolved
        CHECK ((status = 'pending') = (resolved_at IS NULL))
);

CREATE UNIQUE INDEX uq_device_claims_pending
    ON device_claims (claimant_id, device_id) WHERE status = 'pending';
CREATE INDEX ix_device_claims_pending_org
    ON device_claims (organization_id) WHERE status = 'pending';
CREATE INDEX ix_device_claims_pending_device
    ON device_claims (device_id) WHERE status = 'pending';
CREATE INDEX ix_device_claims_claimant
    ON device_claims (claimant_id, created_at DESC);

-- =========================================================================
-- 10. Bootstrap data
-- =========================================================================

-- system_config singleton. UPDATE-only after this seed; the API
-- code asserts exactly one row exists at id = 1.
INSERT INTO system_config (id) VALUES (1) ON CONFLICT DO NOTHING;

-- Default Organization. Hard-coded UUID so the devices.organization_id
-- DEFAULT and the user-create handlers can reference it without an
-- extra lookup. Newly-created users land here automatically (the
-- POST /api/v1/users handler and bin/admin user create-admin both
-- insert an organization_members row); admins reassign as needed.
-- Renaming or deleting this org is supported once another org
-- exists.
INSERT INTO organizations (id, name, description)
VALUES (
    '00000000-0000-0000-0000-000000000001',
    'Default Organization',
    'Default org for users and devices when no other org has been chosen.'
)
ON CONFLICT (id) DO NOTHING;
