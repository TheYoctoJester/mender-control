-- Image uploads. Adds a single uploaded_image table that holds the
-- re-encoded image bytes plus dimensions/sha256 metadata, and a
-- nullable image_id FK on each "avatar-bearing" entity. The bytes
-- live in Postgres on purpose: keeps bin/api self-contained, no
-- filesystem volume or object-store to manage, mirrors the existing
-- precedent for sensitive blobs (encrypted PAT, webhook secret) in
-- system_config.
--
-- All inputs are re-encoded to PNG by internal/imageio before they
-- reach this table, so mime is locked to 'image/png'. sha256 is
-- UNIQUE so identical re-uploads dedup to a single row.
--
-- Entity references use ON DELETE SET NULL — an image row outlives
-- its referrers. Orphan GC is a v2 concern.
--
-- The branding logo intentionally does NOT get a new column: the
-- upload endpoint writes "/api/v1/images/<id>" into the existing
-- system_config.branding_logo_url, so external-CDN URLs and uploads
-- share the same column.

CREATE TABLE uploaded_image (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    mime       VARCHAR(32) NOT NULL,
    bytes      BYTEA       NOT NULL,
    size_bytes INTEGER     NOT NULL,
    width      INTEGER     NOT NULL,
    height     INTEGER     NOT NULL,
    sha256     BYTEA       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID                  REFERENCES users(id) ON DELETE SET NULL,

    CONSTRAINT uq_uploaded_image_sha256 UNIQUE (sha256),
    CONSTRAINT ck_uploaded_image_mime   CHECK (mime = 'image/png'),
    CONSTRAINT ck_uploaded_image_size   CHECK (size_bytes > 0),
    CONSTRAINT ck_uploaded_image_w      CHECK (width  > 0),
    CONSTRAINT ck_uploaded_image_h      CHECK (height > 0),
    CONSTRAINT ck_uploaded_image_sha    CHECK (octet_length(sha256) = 32)
);

ALTER TABLE organizations
    ADD COLUMN image_id UUID REFERENCES uploaded_image(id) ON DELETE SET NULL;
ALTER TABLE devices
    ADD COLUMN image_id UUID REFERENCES uploaded_image(id) ON DELETE SET NULL;
ALTER TABLE channels
    ADD COLUMN image_id UUID REFERENCES uploaded_image(id) ON DELETE SET NULL;
ALTER TABLE listings
    ADD COLUMN image_id UUID REFERENCES uploaded_image(id) ON DELETE SET NULL;
