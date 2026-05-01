-- Slice 7.5: mender_releases — local cache of releases discovered on
-- Mender Server.
--
-- Owned by the worker's release_sync job (mirrors slice 4's devices
-- cache). The API serves it read-only — admins use it as the
-- canonical source for the catalog-entry "pick a release" picker, and
-- the catalog Create handler hard-validates incoming
-- mender_release_name against this table. See
-- docs/planning/03-mender-server-integration.md §7 (releases) and
-- 04-domain-model.md §5 (catalog).
--
-- The primary key is the release name itself: Mender Server enforces
-- uniqueness, and there's no other stable identifier we can rely on
-- across Mender API versions. Rows are pruned on each sync pass via
-- last_synced_at < pass-start, so deleted releases vanish on the next
-- run.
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

-- Hot path: ListMenderReleases sorts by modified_at DESC NULLS LAST so
-- the freshest releases bubble to the top of the picker.
CREATE INDEX ix_mender_releases_modified
    ON mender_releases (modified_at DESC NULLS LAST, name DESC);

-- GIN supports overlap checks (?| / @>) for device-type prefiltering
-- when slice 8+ wants to limit the picker to releases compatible with
-- a particular device.
CREATE INDEX gix_mender_releases_device_types
    ON mender_releases USING GIN (device_types);
