-- Slice 6: catalog_entries — curated end-user-visible releases.
-- See docs/planning/04-domain-model.md §5 and 06-database-schema.md §4.6.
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
        FOREIGN KEY (published_by) REFERENCES users (id)
        ON DELETE RESTRICT ON UPDATE NO ACTION
);

-- The partial index covers the end-user "what can I deploy" hot path,
-- which always filters on visible=TRUE and orders by published_at.
CREATE INDEX ix_catalog_entries_visible_published
    ON catalog_entries (visible, published_at) WHERE visible = TRUE;

CREATE INDEX ix_catalog_entries_channel
    ON catalog_entries (channel);

-- GIN supports the device-type compatibility check via @> and ?;
-- see queries/catalog.sql ListEndUserCatalog.
CREATE INDEX gix_catalog_entries_device_types
    ON catalog_entries USING GIN (device_types);

CREATE INDEX ix_catalog_entries_created_at_id
    ON catalog_entries (created_at DESC, id DESC);
