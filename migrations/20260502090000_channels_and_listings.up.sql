-- Slice 8.1: rename Catalog → Channel, CatalogRelease → Listing.
--
-- Pure rename pass: no data loss, no shape change. The slice-8 split
-- between the per-release wrapper and the named container survives;
-- only the vocabulary changes. App-store mental model:
--
--   Mender release   = the binary uploaded to Mender Server
--   Listing          = the curated wrapper (display name, notes,
--                      compatibility) — was catalog_release
--   Channel          = the named admin-curated container — was catalog
--   Subscriber       = a user who can see a channel's listings
--
-- See docs/planning/04-domain-model.md §5 (revised on 2026-05-02 in
-- tandem with this migration).

ALTER TABLE catalogs RENAME TO channels;
ALTER TABLE channels RENAME CONSTRAINT uq_catalogs_name             TO uq_channels_name;
ALTER TABLE channels RENAME CONSTRAINT ck_catalogs_name_len         TO ck_channels_name_len;
ALTER TABLE channels RENAME CONSTRAINT ck_catalogs_description_len  TO ck_channels_description_len;
ALTER INDEX ix_catalogs_created_at_id RENAME TO ix_channels_created_at_id;
ALTER INDEX ix_catalogs_visible       RENAME TO ix_channels_visible;

ALTER TABLE catalog_releases RENAME TO listings;
ALTER TABLE listings RENAME CONSTRAINT uq_catalog_releases_mender_release_name TO uq_listings_mender_release_name;
ALTER TABLE listings RENAME CONSTRAINT ck_catalog_releases_description_len     TO ck_listings_description_len;
ALTER TABLE listings RENAME CONSTRAINT ck_catalog_releases_changelog_len       TO ck_listings_changelog_len;
ALTER INDEX ix_catalog_releases_created_at_id  RENAME TO ix_listings_created_at_id;
ALTER INDEX gix_catalog_releases_device_types  RENAME TO gix_listings_device_types;

ALTER TABLE catalog_memberships RENAME TO channel_listings;
ALTER TABLE channel_listings RENAME COLUMN catalog_id TO channel_id;
ALTER TABLE channel_listings RENAME COLUMN release_id TO listing_id;
ALTER TABLE channel_listings RENAME CONSTRAINT fk_catalog_memberships_catalog  TO fk_channel_listings_channel;
ALTER TABLE channel_listings RENAME CONSTRAINT fk_catalog_memberships_release  TO fk_channel_listings_listing;
ALTER TABLE channel_listings RENAME CONSTRAINT fk_catalog_memberships_added_by TO fk_channel_listings_added_by;
ALTER INDEX ix_catalog_memberships_release RENAME TO ix_channel_listings_listing;

ALTER TABLE catalog_subscribers RENAME TO channel_subscribers;
ALTER TABLE channel_subscribers RENAME COLUMN catalog_id TO channel_id;
ALTER TABLE channel_subscribers RENAME CONSTRAINT fk_catalog_subscribers_catalog       TO fk_channel_subscribers_channel;
ALTER TABLE channel_subscribers RENAME CONSTRAINT fk_catalog_subscribers_user          TO fk_channel_subscribers_user;
ALTER TABLE channel_subscribers RENAME CONSTRAINT fk_catalog_subscribers_subscribed_by TO fk_channel_subscribers_subscribed_by;
ALTER INDEX ix_catalog_subscribers_user RENAME TO ix_channel_subscribers_user;
