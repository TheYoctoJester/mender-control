# 06 — Database Schema

**Companion to:** `04-domain-model.md`, `05-api-spec.md`.

This document specifies the PostgreSQL schema for Mender Control. It is the canonical, executable definition of persistent state. The domain types in `04-domain-model.md` map onto these tables; the API endpoints in `05-api-spec.md` are served by queries against these tables.

The implementer should treat the DDL in this document as the source of truth. Migration files (in `db/migrations/`) implement the same schema in versioned form — if the migration file and this document disagree, this document wins until the document is corrected.

---

## 1. Conventions

### 1.1 Table naming

- All table names are `lower_snake_case`, plural where the row represents an instance (`users`, `devices`, `ownerships`, `deployments`, `catalog_entries`).
- Singleton tables use singular (`system_config`).
- Cross-cutting / non-domain tables are prefixed: `audit_events`, `outbox_events`.
- River's own tables (`river_job`, `river_queue`, `river_leader`, `river_migration`) live in their own schema (`river`); we don't touch them.

### 1.2 Column conventions

- Primary keys are `UUID` columns named `id`, default `gen_random_uuid()`. Exception: composite-key tables and append-only tables, noted per table.
- Foreign keys follow the pattern `<entity>_id` (e.g., `device_id`, `owner_id`, `deployment_id`).
- Timestamps are `TIMESTAMPTZ NOT NULL`, defaulting to `now()` for `created_at` and `updated_at`. Nullable timestamps for optional fields (`finished_at`, `last_seen_at`).
- Strings have explicit length limits via `VARCHAR(N)` or `TEXT` with a `CHECK` constraint. We do **not** use unbounded `TEXT` without a length check.
- Boolean defaults are explicit (`DEFAULT TRUE` or `DEFAULT FALSE`).
- Enums are `VARCHAR` columns with `CHECK` constraints rather than Postgres `ENUM` types. Rationale: easier migration when adding values, easier to read in psql output.
- JSONB is used for unstructured or schemaless data (inventory attributes, audit metadata). Validated at the application layer.
- All foreign keys have `ON DELETE` and `ON UPDATE` clauses explicitly stated; no defaults relied on.

### 1.3 Naming of indexes and constraints

- Primary keys: `pk_<table>` (Postgres' default name is fine; we don't override).
- Foreign keys: `fk_<table>_<column>` (e.g. `fk_ownerships_device_id`).
- Unique constraints: `uq_<table>_<columns>` (e.g. `uq_users_email`).
- Check constraints: `ck_<table>_<purpose>` (e.g. `ck_users_email_format`).
- Indexes: `ix_<table>_<columns>` for B-tree, `gix_<table>_<column>` for GIN (full-text or JSONB).

### 1.4 ID strategy

UUID v4 throughout. Generated database-side via `gen_random_uuid()` (the `pgcrypto` extension is required and enabled in the first migration).

We do **not** use bigserial, ULID, KSUID, or any other format. Rationale: UUIDs are universal, integrate cleanly with Mender Server's UUID device IDs, and are conflict-free across replicas.

The implementer must enable the `pgcrypto` extension in the first migration:
```sql
CREATE EXTENSION IF NOT EXISTS "pgcrypto";
```

### 1.5 Timestamps and time zones

Every timestamp is `TIMESTAMPTZ` (not `TIMESTAMP`). Application code reads and writes in UTC. The database stores in UTC. The frontend converts to the user's local time zone for display.

### 1.6 Soft-delete and archival

The default is hard-delete. Exceptions are documented per table.

### 1.7 Encryption at rest of sensitive columns

Two columns are encrypted at the application layer:

- `mender_pat_secret.encrypted_token`
- `system_config.mender_webhook_secret`

Encryption uses AES-256-GCM. The encryption key is derived from a master secret loaded from the `MENDER_CONTROL_MASTER_KEY` environment variable at startup (which itself loads from a Kubernetes secret or Helm value). The database stores the ciphertext as `BYTEA`. The encryption format is:

```
[1-byte version][12-byte nonce][ciphertext + 16-byte tag]
```

Version 1 is AES-256-GCM. Future versions may use different ciphers; the format allows in-place migration.

The master key is **never** stored in the database. Loss of the master key means loss of the PAT and webhook secret; recovery requires re-running bootstrap.

## 2. Migration strategy

Migrations live in `db/migrations/` in the repository, with names matching `golang-migrate`'s convention: `<timestamp>_<description>.up.sql` and `<timestamp>_<description>.down.sql`.

```
db/migrations/
  20260101000001_initial_schema.up.sql
  20260101000001_initial_schema.down.sql
  20260101000002_add_pgcrypto.up.sql
  20260101000002_add_pgcrypto.down.sql
  ...
```

Migration timestamps are 14-digit numeric (`YYYYMMDDHHMMSS`). The implementer generates timestamps from the current UTC time at the moment of writing the migration; do not predict or coordinate them.

Migrations run automatically at startup of the API server (and only the API server; workers do not run migrations to avoid races). Migration is idempotent — re-running has no effect once applied.

A failed migration aborts startup with a non-zero exit. The container should restart, and the failure should be logged with sufficient context to diagnose. We do not implement migration rollback automation; the operator runs the down migration manually if needed.

For v1, all schema changes are forward-only after a release. We do **not** support partial deployments where some replicas run the old schema and others run the new. The deployment process (Helm chart) updates schema first, then rolls replicas. This means migrations must be **backwards-compatible with the previous version's code** for the duration of the rolling update — typically a few minutes. The implementer is responsible for designing migrations to satisfy this constraint (e.g., adding a column before the code that writes to it, removing a column only in the release after the code that reads it is gone).

## 3. Pagination

Cursor-based throughout. The cursor is opaque to clients but defined as:

```
cursor := base64url( JSON({"k": <sort_key_value>, "i": <id>}) )
```

For example, paginating users sorted by `created_at`:

```
{"k": "2026-04-30T12:00:00Z", "i": "5d3a..."}
```

A query proceeds with `WHERE (created_at, id) < (cursor.k, cursor.i)` for descending order, or `>` for ascending. The compound key on `(sort_key, id)` ensures correct pagination even when many rows share the same sort key.

The implementer may use the `paginate` helper in `internal/store/postgres/pagination.go` (to be written) which encapsulates cursor encoding/decoding and the WHERE-clause generation.

## 4. Schema

Tables are defined below in dependency order. Foreign-key references appear after their target tables.

### 4.1 `users`

```sql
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
    CONSTRAINT ck_users_role      CHECK (role IN ('end_user', 'customer_admin')),
    CONSTRAINT ck_users_status    CHECK (status IN ('active', 'disabled')),
    CONSTRAINT ck_users_email_lc  CHECK (email = lower(email))
);

CREATE INDEX ix_users_role_status   ON users (role, status);
CREATE INDEX ix_users_created_at_id ON users (created_at DESC, id DESC);
```

Notes:
- Email is stored lowercase; the application normalizes before insert. The check constraint enforces it as a defense in depth.
- `password_hash` carries bcrypt output (60 chars) but is sized to 255 to allow future migration to argon2id without schema change.
- An end-user account that has never logged in has `last_login_at IS NULL`.
- We do **not** index `email` separately; the unique constraint creates an implicit index.

### 4.2 `sessions`

```sql
CREATE TABLE sessions (
    id           VARCHAR(64)  PRIMARY KEY,        -- 32-byte random base64url
    user_id      UUID         NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ  NOT NULL,
    ip_addr      INET,
    user_agent   VARCHAR(256),

    CONSTRAINT fk_sessions_user_id
        FOREIGN KEY (user_id) REFERENCES users(id)
        ON DELETE CASCADE ON UPDATE NO ACTION
);

CREATE INDEX ix_sessions_user_id    ON sessions (user_id);
CREATE INDEX ix_sessions_expires_at ON sessions (expires_at);
```

Notes:
- The session ID is generated by the application from `crypto/rand` (32 bytes, base64url-encoded → 43 chars).
- `ON DELETE CASCADE` so disabling a user (which we do via status, not delete) doesn't matter; but if a user is ever deleted (we don't do this in v1), all their sessions go.
- `expires_at` index supports the cleanup job: `DELETE FROM sessions WHERE expires_at < now()`.

### 4.3 `password_reset_tokens`

```sql
CREATE TABLE password_reset_tokens (
    id            UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID         NOT NULL,
    token_hash    VARCHAR(64)  NOT NULL,         -- SHA-256 of the plaintext token
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT now(),
    expires_at    TIMESTAMPTZ  NOT NULL,
    consumed_at   TIMESTAMPTZ,

    CONSTRAINT fk_prt_user_id
        FOREIGN KEY (user_id) REFERENCES users(id)
        ON DELETE CASCADE ON UPDATE NO ACTION,
    CONSTRAINT uq_prt_token_hash UNIQUE (token_hash)
);

CREATE INDEX ix_prt_user_id_expires ON password_reset_tokens (user_id, expires_at);
```

Notes:
- The plaintext token is sent to the user via email; only its SHA-256 hash is stored. The application looks up by hash.
- A token is single-use: `consumed_at` is set on successful redemption, and re-redemption is rejected.
- Default expiration: 1 hour, configurable.

### 4.4 `devices`

```sql
CREATE TABLE devices (
    id                    UUID         PRIMARY KEY,                 -- == Mender Server device ID
    name                  VARCHAR(256) NOT NULL DEFAULT '',
    status                VARCHAR(32)  NOT NULL,
    device_type           VARCHAR(256) NOT NULL,
    installed_artifact    VARCHAR(256) NOT NULL DEFAULT '',
    last_seen_at          TIMESTAMPTZ,
    last_inventory_sync   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    inventory_attrs       JSONB        NOT NULL DEFAULT '{}'::jsonb,
    tags                  JSONB        NOT NULL DEFAULT '{}'::jsonb,
    search_text           TEXT         GENERATED ALWAYS AS (
                              coalesce(name, '') || ' ' ||
                              coalesce(device_type, '') || ' ' ||
                              coalesce(installed_artifact, '') || ' ' ||
                              coalesce(inventory_attrs::text, '')
                          ) STORED,
    created_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT ck_devices_status CHECK (status IN
        ('accepted', 'pending', 'rejected', 'preauthorized', 'noauth', 'decommissioned'))
);

CREATE INDEX ix_devices_status               ON devices (status);
CREATE INDEX ix_devices_device_type          ON devices (device_type);
CREATE INDEX ix_devices_last_seen_at         ON devices (last_seen_at DESC NULLS LAST);
CREATE INDEX ix_devices_created_at_id        ON devices (created_at DESC, id DESC);
CREATE INDEX gix_devices_inventory_attrs     ON devices USING GIN (inventory_attrs);
CREATE INDEX gix_devices_tags                ON devices USING GIN (tags);
CREATE INDEX gix_devices_search_text_trgm    ON devices USING GIN (search_text gin_trgm_ops);
```

Notes:
- The `pg_trgm` extension is required: `CREATE EXTENSION IF NOT EXISTS pg_trgm;` in the migration.
- `id` is **not** auto-generated; the device-sync worker inserts the Mender Server-supplied UUID. This is the only table with an externally-supplied primary key.
- `search_text` is a stored generated column for substring search across the device's name, type, artifact, and inventory.
- Three GIN indexes: two for JSONB containment queries (filter by inventory attribute or tag), one for trigram search.
- Inventory attributes are stored as `{"name": value, ...}`. The `value` is whatever Mender returns (string, number, array). The application code handles type variation.

### 4.5 `ownerships`

```sql
CREATE TABLE ownerships (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id       UUID         NOT NULL,
    owner_id        UUID         NOT NULL,
    assigned_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    assigned_by     UUID         NOT NULL,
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

-- Partial unique index: only one active ownership per device.
CREATE UNIQUE INDEX uq_ownerships_active_per_device
    ON ownerships (device_id) WHERE unassigned_at IS NULL;

CREATE INDEX ix_ownerships_owner_id_active
    ON ownerships (owner_id) WHERE unassigned_at IS NULL;

CREATE INDEX ix_ownerships_device_id_history
    ON ownerships (device_id, assigned_at DESC);
```

Notes:
- The partial unique index enforces "at most one active ownership per device" cleanly. Reassignment is a transaction: UPDATE the active row to set `unassigned_at`, then INSERT the new active row. The unique constraint can briefly hold both during the statement, but the transaction commits atomically.
- `ON DELETE CASCADE` for device: if the device is hard-deleted (because Mender Server decommissioned it), all its ownership history goes too. This is intentional — historical ownership of a no-longer-extant device isn't a Mender Control concern.
- `ON DELETE RESTRICT` for users: we do not allow deleting a user who has historical ownership records. (We don't delete users in v1 anyway; this is a guard.)

### 4.6 `listings` and `channels` (revised on 2026-05-02)

> **Revised on 2026-05-01:** Slice 8 split this table into two:
> a per-Mender-release wrapper (`catalog_releases`) holding display
> metadata, and a top-level container (`catalogs`) holding M:N
> memberships and per-user subscriptions. The `channel`, `visible`,
> `published_at`, `published_by` columns moved out of the per-release
> table — channel membership replaces all of them.
>
> **Revised on 2026-05-02:** Slice 8.1 renamed the tables to match
> the user-facing vocabulary chosen for the SPA (app-store metaphor):
>
>   * `catalog_releases`     → `listings`
>   * `catalogs`             → `channels`
>   * `catalog_memberships`  → `channel_listings` (catalog_id→channel_id, release_id→listing_id)
>   * `catalog_subscribers`  → `channel_subscribers` (catalog_id→channel_id)
>
> `deployments.catalog_entry_id` was renamed to `deployments.release_id` in
> slice 8 (still pointing at the listings table after the rename;
> Postgres tracks FKs by OID so the constraint follows the rename).
> The CREATE TABLE block below remains the slice-6 shape for
> historical reference. Authoritative current-shape DDL lives in
> `migrations/20260504100000_baseline.up.sql` (the squashed
> baseline as of 2026-05-03 collapsed the per-slice migrations
> into one file).

### 4.6 `catalog_entries` (slice-6 shape, superseded — see revisions above)

```sql
CREATE TABLE catalog_entries (
    id                     UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name                   VARCHAR(256) NOT NULL,
    mender_release_name    VARCHAR(256) NOT NULL,
    description            TEXT         NOT NULL DEFAULT '',
    changelog              TEXT         NOT NULL DEFAULT '',
    channel                VARCHAR(32)  NOT NULL DEFAULT 'stable',
    visible                BOOLEAN      NOT NULL DEFAULT FALSE,
    device_types           JSONB        NOT NULL DEFAULT '[]'::jsonb,
    published_at           TIMESTAMPTZ,
    published_by           UUID,
    created_at             TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT uq_catalog_entries_mender_release_name
        UNIQUE (mender_release_name),
    CONSTRAINT ck_catalog_entries_channel
        CHECK (channel IN ('stable', 'beta', 'internal')),
    CONSTRAINT ck_catalog_entries_description_len
        CHECK (length(description) <= 8192),
    CONSTRAINT ck_catalog_entries_changelog_len
        CHECK (length(changelog) <= 8192),
    CONSTRAINT ck_catalog_entries_published_consistent
        CHECK ((published_at IS NULL) = (published_by IS NULL)),
    CONSTRAINT fk_catalog_entries_published_by
        FOREIGN KEY (published_by) REFERENCES users(id)
        ON DELETE RESTRICT ON UPDATE NO ACTION
);

CREATE INDEX ix_catalog_entries_visible_published
    ON catalog_entries (visible, published_at) WHERE visible = TRUE;
CREATE INDEX ix_catalog_entries_channel
    ON catalog_entries (channel);
CREATE INDEX gix_catalog_entries_device_types
    ON catalog_entries USING GIN (device_types);
CREATE INDEX ix_catalog_entries_created_at_id
    ON catalog_entries (created_at DESC, id DESC);
```

Notes:
- `device_types` is a JSONB array of strings, allowing GIN-based containment queries: "find catalog entries compatible with device type X" via `device_types @> '["raspberrypi4"]'`.
- The partial index on `(visible, published_at) WHERE visible = TRUE` is the hot path for the end-user catalog query.
- Description and changelog are markdown-rendered client-side; the database does not interpret them.

### 4.7 `deployments`

```sql
CREATE TABLE deployments (
    id                    UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name                  VARCHAR(256) NOT NULL,
    initiated_by_user_id  UUID         NOT NULL,
    catalog_entry_id      UUID         NOT NULL,
    target_device_ids     JSONB        NOT NULL,             -- array of UUID strings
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
    CONSTRAINT fk_deployments_catalog_entry_id
        FOREIGN KEY (catalog_entry_id) REFERENCES catalog_entries(id)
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
CREATE INDEX ix_deployments_status
    ON deployments (status);
CREATE INDEX ix_deployments_created_at_id
    ON deployments (created_at DESC, id DESC);
CREATE INDEX ix_deployments_catalog_entry
    ON deployments (catalog_entry_id);
```

Notes:
- `target_device_ids` is a JSONB array; we store all targeted device IDs at creation time (frozen, per `04-domain-model.md` §6.3). This duplicates information also present in `mender_deployments.device_ids`, but having it on the parent row simplifies queries that just need to know "what was the target."
- A million device IDs in a single JSONB column is sized at roughly 36 bytes per UUID + JSON overhead → ~40 MB worst case. PostgreSQL's TOAST handles this transparently. Reads of `target_device_ids` should be avoided in hot paths; a separate child table (`deployment_target_devices`) is a v1.5 normalization if reads become an issue.
- `statistics` is a JSONB blob with the aggregated counts (matching `AggregatedStatistics` in the domain model). Updated by the polling worker.

### 4.8 `mender_deployments`

```sql
CREATE TABLE mender_deployments (
    id                      UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    deployment_id           UUID         NOT NULL,
    chunk_index             INTEGER      NOT NULL,
    chunk_total             INTEGER      NOT NULL,
    mender_deployment_id    VARCHAR(64),                   -- nullable until creation succeeds
    device_ids              JSONB        NOT NULL,         -- subset assigned to this chunk
    status                  VARCHAR(32)  NOT NULL DEFAULT 'pending',
    creation_status         VARCHAR(32)  NOT NULL DEFAULT 'pending_create',
    creation_error          TEXT         NOT NULL DEFAULT '',
    creation_attempts       INTEGER      NOT NULL DEFAULT 0,
    last_polled_at          TIMESTAMPTZ,
    next_poll_at            TIMESTAMPTZ,
    consecutive_unchanged_polls INTEGER  NOT NULL DEFAULT 0,
    statistics              JSONB        NOT NULL DEFAULT '{}'::jsonb,
    created_at              TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ  NOT NULL DEFAULT now(),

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
```

Notes:
- The two partial indexes are critical to polling worker performance: `ix_mender_deployments_next_poll` lets the worker quickly find chunks due for polling; `ix_mender_deployments_creation_status` finds chunks pending creation.
- `mender_deployment_id` is the ID returned by Mender Server in the `Location` header. Nullable because a chunk row exists from the moment the parent Deployment is created, before the Mender Server call succeeds.
- `consecutive_unchanged_polls` drives the adaptive interval algorithm in `03-mender-server-integration.md` §6.2.

### 4.9 `device_deployments`

```sql
CREATE TABLE device_deployments (
    deployment_id           UUID         NOT NULL,
    mender_deployment_id    UUID         NOT NULL,
    device_id               UUID         NOT NULL,
    status                  VARCHAR(32)  NOT NULL,
    sub_state               VARCHAR(64)  NOT NULL DEFAULT '',
    started_at              TIMESTAMPTZ,
    finished_at             TIMESTAMPTZ,
    updated_at              TIMESTAMPTZ  NOT NULL DEFAULT now(),

    PRIMARY KEY (deployment_id, device_id),

    CONSTRAINT fk_dd_deployment_id
        FOREIGN KEY (deployment_id) REFERENCES deployments(id)
        ON DELETE CASCADE ON UPDATE NO ACTION,
    CONSTRAINT fk_dd_mender_deployment_id
        FOREIGN KEY (mender_deployment_id) REFERENCES mender_deployments(id)
        ON DELETE CASCADE ON UPDATE NO ACTION

    -- We deliberately do NOT add a foreign key on device_id.
    -- Devices may be hard-deleted upstream while their deployment history persists.
);

CREATE INDEX ix_dd_device_id        ON device_deployments (device_id);
CREATE INDEX ix_dd_mender_deployment ON device_deployments (mender_deployment_id);
CREATE INDEX ix_dd_status            ON device_deployments (deployment_id, status);
```

Notes:
- Composite primary key `(deployment_id, device_id)`. This matches the natural query pattern.
- No foreign key on `device_id` — see comment. The device row may be gone; the per-device deployment record outlives it.
- The polling worker UPSERTs into this table during status syncs.

### 4.10 `audit_events`

```sql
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
    -- No FK on actor_id; the audit log must survive user lifecycle.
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
```

Notes:
- Append-only at the application layer. There is no foreign key on `actor_id`; users can be disabled (or, in some hypothetical future, deleted) without invalidating the log.
- `actor_email` is denormalized so the log is human-readable even when joined to a missing user.
- A maintenance job periodically deletes events older than `system_config.audit_retention` (default: 1 year). This is the only DELETE that ever runs against this table, and it runs in a single statement: `DELETE FROM audit_events WHERE occurred_at < $1`.
- For very large retention windows or high-volume tenants, partitioning by `occurred_at` (monthly RANGE partitions) is a v1.5 optimization. v1 uses a single table.

### 4.11 `system_config`

```sql
CREATE TABLE system_config (
    id                          INTEGER      PRIMARY KEY DEFAULT 1,
    mender_server_url           VARCHAR(512) NOT NULL DEFAULT '',
    mender_pat_state            VARCHAR(32)  NOT NULL DEFAULT 'unconfigured',
    mender_pat_expires_at       TIMESTAMPTZ,
    mender_pat_last_verified_at TIMESTAMPTZ,
    mender_webhook_secret       BYTEA,                                       -- AES-GCM encrypted
    branding_primary_color      VARCHAR(7)   NOT NULL DEFAULT '#000000',     -- '#rrggbb'
    branding_logo_url           VARCHAR(512) NOT NULL DEFAULT '',
    branding_product_name       VARCHAR(128) NOT NULL DEFAULT 'Mender Control',
    poll_base_interval_seconds  INTEGER      NOT NULL DEFAULT 30,
    device_sync_interval_seconds INTEGER     NOT NULL DEFAULT 900,
    audit_retention_days        INTEGER      NOT NULL DEFAULT 365,
    session_duration_seconds    INTEGER      NOT NULL DEFAULT 86400,
    updated_at                  TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_by                  UUID,

    CONSTRAINT ck_system_config_singleton    CHECK (id = 1),
    CONSTRAINT ck_system_config_pat_state    CHECK (mender_pat_state IN
        ('unconfigured', 'valid', 'expiring_soon', 'expiring_imminent', 'invalid', 'unknown')),
    CONSTRAINT ck_system_config_color        CHECK (branding_primary_color ~ '^#[0-9a-fA-F]{6}$'),
    CONSTRAINT ck_system_config_intervals    CHECK (
        poll_base_interval_seconds >= 5 AND
        device_sync_interval_seconds >= 60 AND
        audit_retention_days >= 1 AND
        session_duration_seconds >= 300
    ),
    CONSTRAINT fk_system_config_updated_by
        FOREIGN KEY (updated_by) REFERENCES users(id)
        ON DELETE SET NULL ON UPDATE NO ACTION
);

-- Initial seed: insert the singleton row.
INSERT INTO system_config (id) VALUES (1) ON CONFLICT DO NOTHING;
```

Notes:
- The singleton check (`id = 1`) is enforced at the table level; we never INSERT new rows, only UPDATE.
- The seed insert at the bottom of the migration file ensures a row always exists.
- `mender_webhook_secret` is `BYTEA` containing the AES-GCM ciphertext, decrypted only in the integration layer.

### 4.12 `mender_pat_secret`

The PAT itself is stored separately so the encrypted blob never appears in queries that read `system_config`.

```sql
CREATE TABLE mender_pat_secret (
    id                INTEGER      PRIMARY KEY DEFAULT 1,
    encrypted_token   BYTEA        NOT NULL,        -- AES-GCM
    pat_id            VARCHAR(64)  NOT NULL,        -- Mender's PAT ID, for revoke calls
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),
    rotated_from      VARCHAR(64)  NOT NULL DEFAULT '',  -- previous pat_id, if rotation
    rotation_state    VARCHAR(32)  NOT NULL DEFAULT 'active',

    CONSTRAINT ck_mender_pat_secret_singleton CHECK (id = 1),
    CONSTRAINT ck_mender_pat_rotation_state CHECK (rotation_state IN ('active', 'pending'))
);
```

Notes:
- During rotation (per `03-mender-server-integration.md` §3.2), the table briefly holds two rows: id=1 (the active PAT) and a pending row with rotation_state='pending'. Wait — but the singleton constraint forbids id=2. **Correction:** the rotation flow is implemented within the single row by atomically replacing the encrypted_token, with the previous PAT held in a separate table.

Let me restate this more precisely:

```sql
CREATE TABLE mender_pat_secret (
    id                INTEGER      PRIMARY KEY DEFAULT 1,
    encrypted_token   BYTEA        NOT NULL,
    pat_id            VARCHAR(64)  NOT NULL,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT ck_mender_pat_secret_singleton CHECK (id = 1)
);

CREATE TABLE mender_pat_pending (
    id                INTEGER      PRIMARY KEY DEFAULT 1,
    encrypted_token   BYTEA        NOT NULL,
    pat_id            VARCHAR(64)  NOT NULL,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT ck_mender_pat_pending_singleton CHECK (id = 1)
);

CREATE TABLE mender_pat_revoking (
    id                INTEGER      PRIMARY KEY DEFAULT 1,
    pat_id            VARCHAR(64)  NOT NULL,
    revoke_attempts   INTEGER      NOT NULL DEFAULT 0,
    last_attempted_at TIMESTAMPTZ,

    CONSTRAINT ck_mender_pat_revoking_singleton CHECK (id = 1)
);
```

Three singleton tables, each holding zero or one rows. The rotation algorithm:

1. Mint new PAT via Mender. Store in `mender_pat_pending`.
2. Verify new PAT.
3. In a transaction: copy `mender_pat_secret.pat_id` to `mender_pat_revoking`, replace `mender_pat_secret` with the pending row, delete from `mender_pat_pending`.
4. Revoke the old PAT via Mender; on success, delete from `mender_pat_revoking`.

If step 4 fails repeatedly, the customer admin is alerted; manual cleanup is possible by deleting the row in `mender_pat_revoking` after revoking in Mender Server's UI.

### 4.13 `outbox_events`

The outbox pattern for transactionally-emitted domain events.

```sql
CREATE TABLE outbox_events (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    kind            VARCHAR(64)  NOT NULL,
    payload         JSONB        NOT NULL,
    processed_at    TIMESTAMPTZ,

    CONSTRAINT ck_outbox_kind_format CHECK (kind ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$')
);

CREATE INDEX ix_outbox_unprocessed
    ON outbox_events (occurred_at)
    WHERE processed_at IS NULL;
```

Notes:
- Every state-changing transaction that emits an event INSERTs into this table within the same transaction.
- A worker job (`outbox_dispatcher`) reads unprocessed rows, dispatches them (to audit log writer, integration triggers, etc.), and sets `processed_at`.
- Old processed rows are deleted by the maintenance job after 30 days.
- The `kind` format is `<subject>.<verb>` (e.g., `deployment.created`); enforced by check constraint.

### 4.14 River queue tables

River creates and migrates its own tables in the `river` schema. We don't define them here. The implementer ensures River's migrations run alongside ours in the appropriate order at startup.

## 5. Maintenance jobs and their queries

A reference for the maintenance worker:

| Job                 | Frequency      | Query                                                                          |
|---------------------|----------------|--------------------------------------------------------------------------------|
| Session cleanup     | Every 5 min    | `DELETE FROM sessions WHERE expires_at < now()`                                |
| Reset-token cleanup | Every 1 hour   | `DELETE FROM password_reset_tokens WHERE expires_at < now() - interval '7 days'` |
| Outbox cleanup      | Every 1 hour   | `DELETE FROM outbox_events WHERE processed_at < now() - interval '30 days'`    |
| Audit retention     | Daily          | `DELETE FROM audit_events WHERE occurred_at < now() - (system_config.audit_retention_days || ' days')::interval` |
| PAT health check    | Every 10 min   | (Application logic; see `03-mender-server-integration.md` §3)                  |
| Catalog validation  | Daily          | (Cross-reference with Mender Server release list to detect renamed/deleted releases) |
| Vacuum analyze      | Weekly         | `VACUUM ANALYZE;` (or rely on autovacuum with appropriate thresholds)          |

The autovacuum thresholds may need tuning for `device_deployments` and `audit_events` (high write volume). The implementer monitors and adjusts as part of operations.

## 6. Schema considerations explicitly out of scope for v1

- **Partitioning.** Tables are large enough to warrant partitioning at the absolute scale ceiling (`audit_events`, `device_deployments`), but partitioning adds operational complexity and isn't necessary at the common-case scale. v1.5+.
- **Read replicas.** v1 has a single primary. Read replicas for reporting workloads are v1.5+.
- **Logical replication / CDC.** Not needed in v1 (we don't synchronize to external systems via replication).
- **Materialized views.** Considered for fleet-rollup dashboards. Decided against — pagination over indexed tables is fast enough at our scale, and materialized views complicate consistency. Reconsider in v1.5 if dashboard latency becomes a problem.

  > **Revised on 2026-07-24 (org DAG + RBAC overhaul):** This "no materialized rollups" stance held for *dashboards* but was narrowly reversed for *authorization reachability*. The `org_closure` table is a maintained reflexive-transitive closure of the organization DAG (not a Postgres materialized view, but the same read-fast/write-amortised trade). It exists because the per-request capability check and the visible-orgs query would otherwise walk a recursive CTE on every authenticated request; a closure turns both into indexed joins and dedups diamond paths. Maintenance is transactional: edge insert does a set-based closure extension under an advisory lock; edge removal rebuilds the closure from `org_edges`. See §9 revision and `internal/store/postgres/queries/org_graph.sql`.
- **Row-level security.** We enforce authorization at the application layer (the API server's authorization middleware). Postgres RLS is not used.
- **Schema-per-tenant.** Mender Control is single-tenant per deployment; schema-per-tenant is irrelevant.

## 7. Migration file conventions

A migration file is one logical change. Multiple `CREATE TABLE` for unrelated tables go in separate migrations. Dependent tables (e.g., a parent and its children) can share one migration if they're truly atomic.

The down migration must be the inverse: dropping tables, removing columns, removing constraints. We do not write `down` migrations that lose data; if a migration would lose data on rollback, the down migration aborts with an error indicating manual intervention is required.

Example down migration that aborts:
```sql
DO $$ BEGIN
    RAISE EXCEPTION 'Rolling back this migration would lose data; revert manually.';
END $$;
```

A non-trivial number of operations cannot be cleanly rolled back. The implementer prefers forward-fix migrations to rollbacks.

## 8. Initial seed data

Beyond the singleton `system_config` row, the migrations seed:

- A first-time-admin record? **No.** Mender Control's first user is created by an out-of-band CLI command (`mender-control admin create-user`) after first deployment, similar to Mender Server's own pattern. This avoids putting credentials in migration files.

The CLI command is a small `cmd/admin` binary. It connects to the database directly using the same configuration as the API server, prompts for email + password, and inserts a `customer_admin` row.

## 9. Open schema questions (carried to `10`)

- **Whether to denormalize device counts** onto users or onto deployments for fast aggregate queries. v1: no. Compute on demand.
- **Whether to add a `tenants` table** as a no-op in v1 to make multi-tenancy easier later. v1: no. YAGNI.

  > **Revised on 2026-05-02:** Slice 11 added `organizations` and `organization_members` tables, plus a `devices.organization_id` column with a FK to `organizations(id) ON DELETE RESTRICT`. The migration backfills existing rows into a hard-coded "Default Organization" at UUID `00000000-0000-0000-0000-000000000001` and tightens the column NOT NULL after the backfill. The `users.role` enum was renamed in the same migration: `customer_admin → platform_admin`, `end_user → regular`. Per-org role lives on `organization_members.role` with CHECK `('admin', 'member')`. The "≥1 admin per org" invariant is enforced at the domain layer, not via SQL trigger — see `internal/domain/organization` and the slice-11 polish-log entry in `docs/PROGRESS.md`. Multi-tenancy across upstream Mender Server tenants is still not supported; this is logical multi-tenancy *inside* one MC instance.

  > **Revised on 2026-07-24 (org DAG + RBAC overhaul, migrations `20260724120000_org_dag_rbac` and `20260724130000_org_invitations`):** The flat org layer became a DAG with capability RBAC. New tables:
  >
  > - `org_edges (parent_org_id, child_org_id)` — the raw DAG edges. `CHECK (parent <> child)`; longer cycles rejected in the service under `pg_advisory_xact_lock`.
  > - `org_closure (ancestor_id, descendant_id)` — reflexive-transitive closure (one row per reachable pair incl. `(x, x)`); no `depth` (ill-defined in a DAG). Drives capability checks and the visible-orgs query.
  > - `capabilities (resource, action, key GENERATED)` — the seeded, immutable catalog of delegable `resource:action` keys.
  > - `roles (id, org_id, key, name, is_default, is_admin_grant)` — `org_id IS NULL` = platform default (owner/admin/operator/viewer, hard-coded UUIDs `…0010`–`…0013`); `org_id` set = org-authored custom role. Partial unique indexes give per-scope key uniqueness.
  > - `role_capabilities (role_id, capability_id)` and `role_assignments (user_id, org_id, role_id, granted_by)` — the role→capability and (user, org)→role edges. `fk_ra_role ON DELETE RESTRICT` blocks deleting a role still in use.
  > - `organization_invitations (…, email, role_id, token_hash, status, expires_at)` — single-use, SHA-256-hashed invite tokens (7-day TTL).
  > - `audit_events.organization_id` — nullable, no FK (append-only log survives org deletion), so org owners/admins can read audit scoped to their subgraph.
  >
  > The migration seeds the catalog + default roles + `role_capabilities`, backfills `organization_members` into `role_assignments` (earliest admin → Owner, other admins → Admin, members → Operator) and seeds reflexive closure rows for the existing (edgeless) orgs. `organization_members` is left in place for one release for rollback; membership is now authoritative in `role_assignments` (the org repo still projects into it transitionally — a cleanup target). The redefined invariant is "every org has ≥1 *effective* admin (an active user holding an `is_admin_grant` role at the org or any ancestor)", enforced in the service; `platform_admin` is the ultimate backstop.

  > **Revised on 2026-05-02 (slice 12):** Added a `device_claims` table for the self-service device-claim workflow. Status enum `(pending, accepted, rejected, cancelled, auto_rejected)` with a CHECK that ties `resolved_at` to non-pending. Pending uniqueness is a partial unique index on `(claimant_id, device_id) WHERE status = 'pending'`, so resolved rows allow re-claim. FKs cascade on user/org/device delete. See `04-domain-model.md` §15 (Claim) for the full lifecycle and the cascade semantics that drive the auto_rejected transitions.

  > **Revised on 2026-05-13 (slice 12.5):** Two `devices`-table changes; `device_claims` schema unchanged.
  >
  > - **`devices.organization_id`** is now nullable. Migration `20260513140000_devices_org_nullable.up.sql` drops the `NOT NULL` constraint and the column-level DEFAULT (which used to pin worker-synced devices to the seeded Default Organization). Existing rows keep their `organization_id`; the down migration relocates uncategorized devices into the Default Organization before re-applying `NOT NULL`. The FK `fk_devices_organization ON DELETE RESTRICT` still applies to non-null values.
  > - **`devices.claim_key`** (`VARCHAR(32) NOT NULL`) added by migration `20260513120000_claim_key.up.sql`, backfilled from the first 8 hex chars of the device UUID, with a unique index `uq_devices_claim_key`. Postgres rejects column references in column DEFAULTs, so the migration is the three-step "ADD COLUMN NULL → UPDATE → ALTER NOT NULL" idiom plus the unique index. The application's UPSERT now lists `claim_key` and `organization_id` explicitly on INSERT and deliberately leaves both alone on `ON CONFLICT DO UPDATE`, so admin-driven changes (regenerated key, placed org) survive worker re-syncs. A dedicated `UpdateDeviceOrganization` query handles the admin PATCH path — previously the same SQL was being asked to do both jobs, which silently dropped placement changes (a latent bug closed by slice 12.5).

  > **Revised on 2026-05-14 (image uploads):** Migration `20260514120000_image_uploads.up.sql` adds a single `uploaded_image (id, mime, bytes, size_bytes, width, height, sha256 UNIQUE, created_at, created_by → users.id ON DELETE SET NULL)` table — bytes live in the DB to keep `bin/api` self-contained, mirroring the precedent for encrypted secrets (`mender_pat_secret`, `system_config.mender_webhook_secret`). Mime is locked to `image/png` by CHECK because the API layer's `internal/imageio` pipeline re-encodes every upload to PNG before persistence; `sha256` is UNIQUE so identical re-uploads dedup to a single row. Four entity tables — `organizations`, `devices`, `channels`, `listings` — gain a nullable `image_id UUID` column with `REFERENCES uploaded_image(id) ON DELETE SET NULL` (image rows outlive their referrers; orphan GC is v2). The branding logo is intentionally **not** a new column: the upload endpoint writes `/api/v1/images/<id>` into the existing `system_config.branding_logo_url` so the external-CDN-URL path stays intact for installs that prefer it. Public `GET /api/v1/images/{id}` returns the bytes with `Cache-Control: public, max-age=31536000, immutable` and `ETag = id`; the LoginPage relies on the no-auth gate to render the brand logo before a session exists.
- **Whether `target_device_ids` on `deployments`** should be normalized into a child table from day one, or remain JSONB until proven slow. v1: JSONB.
- **Whether to use Postgres native enums** instead of VARCHAR + CHECK. v1: VARCHAR. Easier to migrate.
- **Whether to store inventory attributes flat** (one row per attribute, indexed) or as JSONB on the device row. v1: JSONB on device. Reconsider if attribute filtering becomes a bottleneck.
