-- Reverts the slice-8 catalog redesign. Best-effort: existing
-- catalogs/memberships/subscribers data is dropped; only the
-- per-release rows survive (rolled back into catalog_entries with
-- channel='stable' and visible=FALSE so the admin can re-publish
-- explicitly).

ALTER TABLE deployments RENAME COLUMN release_id TO catalog_entry_id;
ALTER TABLE deployments RENAME CONSTRAINT fk_deployments_release TO fk_deployments_catalog_entry_id;
ALTER INDEX ix_deployments_release RENAME TO ix_deployments_catalog_entry;

DROP TABLE catalog_subscribers;
DROP TABLE catalog_memberships;
DROP TABLE catalogs;

ALTER TABLE catalog_releases RENAME TO catalog_entries;
ALTER TABLE catalog_entries RENAME CONSTRAINT uq_catalog_releases_mender_release_name TO uq_catalog_entries_mender_release_name;
ALTER TABLE catalog_entries RENAME CONSTRAINT ck_catalog_releases_description_len TO ck_catalog_entries_description_len;
ALTER TABLE catalog_entries RENAME CONSTRAINT ck_catalog_releases_changelog_len TO ck_catalog_entries_changelog_len;
ALTER INDEX ix_catalog_releases_created_at_id RENAME TO ix_catalog_entries_created_at_id;
ALTER INDEX gix_catalog_releases_device_types RENAME TO gix_catalog_entries_device_types;

ALTER TABLE catalog_entries ADD COLUMN channel VARCHAR(32) NOT NULL DEFAULT 'stable';
ALTER TABLE catalog_entries ADD CONSTRAINT ck_catalog_entries_channel
    CHECK (channel IN ('stable', 'beta', 'internal'));
ALTER TABLE catalog_entries ADD COLUMN visible BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE catalog_entries ADD COLUMN published_at TIMESTAMPTZ;
ALTER TABLE catalog_entries ADD COLUMN published_by UUID;
ALTER TABLE catalog_entries ADD CONSTRAINT ck_catalog_entries_published_consistent
    CHECK ((published_at IS NULL) = (published_by IS NULL));
ALTER TABLE catalog_entries ADD CONSTRAINT fk_catalog_entries_published_by
    FOREIGN KEY (published_by) REFERENCES users (id)
    ON DELETE RESTRICT ON UPDATE NO ACTION;

CREATE INDEX ix_catalog_entries_visible_published
    ON catalog_entries (visible, published_at) WHERE visible = TRUE;
CREATE INDEX ix_catalog_entries_channel ON catalog_entries (channel);
