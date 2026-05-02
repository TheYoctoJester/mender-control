-- Reverts the slice-8.1 catalog→channel / listing rename.

ALTER INDEX ix_channel_subscribers_user RENAME TO ix_catalog_subscribers_user;
ALTER TABLE channel_subscribers RENAME CONSTRAINT fk_channel_subscribers_subscribed_by TO fk_catalog_subscribers_subscribed_by;
ALTER TABLE channel_subscribers RENAME CONSTRAINT fk_channel_subscribers_user          TO fk_catalog_subscribers_user;
ALTER TABLE channel_subscribers RENAME CONSTRAINT fk_channel_subscribers_channel       TO fk_catalog_subscribers_catalog;
ALTER TABLE channel_subscribers RENAME COLUMN channel_id TO catalog_id;
ALTER TABLE channel_subscribers RENAME TO catalog_subscribers;

ALTER INDEX ix_channel_listings_listing RENAME TO ix_catalog_memberships_release;
ALTER TABLE channel_listings RENAME CONSTRAINT fk_channel_listings_added_by TO fk_catalog_memberships_added_by;
ALTER TABLE channel_listings RENAME CONSTRAINT fk_channel_listings_listing  TO fk_catalog_memberships_release;
ALTER TABLE channel_listings RENAME CONSTRAINT fk_channel_listings_channel  TO fk_catalog_memberships_catalog;
ALTER TABLE channel_listings RENAME COLUMN listing_id TO release_id;
ALTER TABLE channel_listings RENAME COLUMN channel_id TO catalog_id;
ALTER TABLE channel_listings RENAME TO catalog_memberships;

ALTER INDEX gix_listings_device_types  RENAME TO gix_catalog_releases_device_types;
ALTER INDEX ix_listings_created_at_id  RENAME TO ix_catalog_releases_created_at_id;
ALTER TABLE listings RENAME CONSTRAINT ck_listings_changelog_len       TO ck_catalog_releases_changelog_len;
ALTER TABLE listings RENAME CONSTRAINT ck_listings_description_len     TO ck_catalog_releases_description_len;
ALTER TABLE listings RENAME CONSTRAINT uq_listings_mender_release_name TO uq_catalog_releases_mender_release_name;
ALTER TABLE listings RENAME TO catalog_releases;

ALTER INDEX ix_channels_visible       RENAME TO ix_catalogs_visible;
ALTER INDEX ix_channels_created_at_id RENAME TO ix_catalogs_created_at_id;
ALTER TABLE channels RENAME CONSTRAINT ck_channels_description_len  TO ck_catalogs_description_len;
ALTER TABLE channels RENAME CONSTRAINT ck_channels_name_len         TO ck_catalogs_name_len;
ALTER TABLE channels RENAME CONSTRAINT uq_channels_name             TO uq_catalogs_name;
ALTER TABLE channels RENAME TO catalogs;
