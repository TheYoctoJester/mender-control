-- Reverse of the squashed baseline. Drops every application table
-- and the two extensions the schema relies on.
--
-- Order is reverse FK dependency. No CASCADE — if a future change
-- introduces an unexpected dependency the drop fails loudly here
-- so it gets noticed, instead of silently nuking dependents.

-- Tables that depend on others go first.
DROP TABLE IF EXISTS device_claims;
DROP TABLE IF EXISTS mender_deployments;
DROP TABLE IF EXISTS deployments;
DROP TABLE IF EXISTS channel_org_subscribers;
DROP TABLE IF EXISTS channel_subscribers;
DROP TABLE IF EXISTS channel_listings;
DROP TABLE IF EXISTS channels;
DROP TABLE IF EXISTS listings;
DROP TABLE IF EXISTS mender_releases;
DROP TABLE IF EXISTS ownerships;
DROP TABLE IF EXISTS devices;
DROP TABLE IF EXISTS organization_members;
DROP TABLE IF EXISTS organizations;
DROP TABLE IF EXISTS sessions;

-- system_config has FK to users, so it drops before users.
DROP TABLE IF EXISTS system_config;
DROP TABLE IF EXISTS mender_pat_secret;
DROP TABLE IF EXISTS audit_events;
DROP TABLE IF EXISTS users;

-- Extensions last. Trigram indexes (gix_devices_search_text_trgm)
-- live on devices, which has already been dropped.
DROP EXTENSION IF EXISTS pg_trgm;
DROP EXTENSION IF EXISTS pgcrypto;
