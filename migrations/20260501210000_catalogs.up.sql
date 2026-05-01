-- Slice 8: catalogs as named collections of releases.
--
-- Replaces the slice-6 "catalog_entries-as-flat-list" model with a
-- two-level structure (decision: per-user assignment + per-release
-- metadata + drop the channel field; see the slice-8 design call):
--
--   * catalog_releases : one row per Mender release wrapped with
--     display metadata. Renamed from catalog_entries; loses channel,
--     visible, published_at, published_by — those concerns move to
--     the catalog level or are dropped entirely.
--
--   * catalogs : admin-curated, named collections. End users see
--     releases of catalogs they're explicitly subscribed to. Per-
--     catalog "visible" gives the admin a kill switch without delete.
--
--   * catalog_memberships : M:N catalogs <-> catalog_releases.
--
--   * catalog_subscribers : M:N catalogs <-> users. Per-user assignment
--     (option a from the slice-8 design call).
--
-- Existing catalog_entries rows migrate 1:1 into catalog_releases
-- (ids preserved). A "Default" catalog is seeded and every existing
-- release joins it. No subscribers are seeded — the admin opts users
-- in explicitly. deployments.catalog_entry_id is renamed to release_id;
-- the FK target follows the table rename automatically.

CREATE TABLE catalogs (
    id              UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name            VARCHAR(256) NOT NULL,
    description     TEXT         NOT NULL DEFAULT '',
    visible         BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT uq_catalogs_name UNIQUE (name),
    CONSTRAINT ck_catalogs_name_len CHECK (length(name) BETWEEN 1 AND 256),
    CONSTRAINT ck_catalogs_description_len CHECK (length(description) <= 8192)
);

CREATE INDEX ix_catalogs_created_at_id
    ON catalogs (created_at DESC, id DESC);
CREATE INDEX ix_catalogs_visible
    ON catalogs (visible);

-- Rename the existing table and drop the columns whose semantics no
-- longer fit. Existing data survives; the slice-7 deployments FK
-- follows the table rename via PG's OID tracking.
ALTER TABLE catalog_entries RENAME TO catalog_releases;
ALTER TABLE catalog_releases DROP COLUMN channel;
ALTER TABLE catalog_releases DROP COLUMN visible;
ALTER TABLE catalog_releases DROP COLUMN published_at;
ALTER TABLE catalog_releases DROP COLUMN published_by;

-- Indexes & constraints that referenced the dropped columns are gone
-- by virtue of the column drops above. The remaining ones get renamed
-- so a future grep finds them by the new table name.
ALTER INDEX ix_catalog_entries_created_at_id RENAME TO ix_catalog_releases_created_at_id;
ALTER INDEX gix_catalog_entries_device_types RENAME TO gix_catalog_releases_device_types;
ALTER TABLE catalog_releases RENAME CONSTRAINT uq_catalog_entries_mender_release_name TO uq_catalog_releases_mender_release_name;
ALTER TABLE catalog_releases RENAME CONSTRAINT ck_catalog_entries_description_len TO ck_catalog_releases_description_len;
ALTER TABLE catalog_releases RENAME CONSTRAINT ck_catalog_entries_changelog_len TO ck_catalog_releases_changelog_len;

CREATE TABLE catalog_memberships (
    catalog_id   UUID         NOT NULL,
    release_id   UUID         NOT NULL,
    added_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    added_by     UUID,

    PRIMARY KEY (catalog_id, release_id),
    CONSTRAINT fk_catalog_memberships_catalog
        FOREIGN KEY (catalog_id) REFERENCES catalogs (id)
        ON DELETE CASCADE,
    CONSTRAINT fk_catalog_memberships_release
        FOREIGN KEY (release_id) REFERENCES catalog_releases (id)
        ON DELETE CASCADE,
    CONSTRAINT fk_catalog_memberships_added_by
        FOREIGN KEY (added_by) REFERENCES users (id)
        ON DELETE SET NULL
);
CREATE INDEX ix_catalog_memberships_release ON catalog_memberships (release_id);

CREATE TABLE catalog_subscribers (
    catalog_id     UUID         NOT NULL,
    user_id        UUID         NOT NULL,
    subscribed_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
    subscribed_by  UUID,

    PRIMARY KEY (catalog_id, user_id),
    CONSTRAINT fk_catalog_subscribers_catalog
        FOREIGN KEY (catalog_id) REFERENCES catalogs (id)
        ON DELETE CASCADE,
    CONSTRAINT fk_catalog_subscribers_user
        FOREIGN KEY (user_id) REFERENCES users (id)
        ON DELETE CASCADE,
    CONSTRAINT fk_catalog_subscribers_subscribed_by
        FOREIGN KEY (subscribed_by) REFERENCES users (id)
        ON DELETE SET NULL
);
CREATE INDEX ix_catalog_subscribers_user ON catalog_subscribers (user_id);

-- Seed a "Default" catalog and migrate every existing release into
-- it. No subscribers — admins opt users in via the API.
WITH default_cat AS (
    INSERT INTO catalogs (name, description, visible)
    VALUES (
        'Default',
        'Auto-created during the slice-8 migration. Every catalog entry from before slice 8 became a member of this catalog. Rename, split, or delete as appropriate; subscribe end users via POST /api/v1/catalogs/{id}/subscribers.',
        TRUE
    )
    RETURNING id
)
INSERT INTO catalog_memberships (catalog_id, release_id)
SELECT (SELECT id FROM default_cat), id
FROM catalog_releases;

-- Slice 7's deployments table referenced catalog_entries. The FK
-- continues to work after the rename above; only the column name
-- changes for clarity.
ALTER TABLE deployments RENAME COLUMN catalog_entry_id TO release_id;
ALTER TABLE deployments RENAME CONSTRAINT fk_deployments_catalog_entry_id TO fk_deployments_release;
ALTER INDEX ix_deployments_catalog_entry RENAME TO ix_deployments_release;
