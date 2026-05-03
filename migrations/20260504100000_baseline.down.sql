-- Reverse of the squashed baseline. Drops every application table
-- and the two extensions the schema relies on. River's own tables
-- and golang-migrate's schema_migrations are NOT touched here;
-- they sit under separate ownership.
--
-- Tables drop in reverse FK order. CASCADE on a few of them is
-- defensive: indexes and partial-unique constraints get
-- automatically dropped with their parent table, but if anyone
-- ever attaches a view/MV/trigger the CASCADE saves a manual
-- cleanup pass.

DROP TABLE IF EXISTS device_claims CASCADE;
DROP TABLE IF EXISTS channel_subscribers CASCADE;
DROP TABLE IF EXISTS channel_listings CASCADE;
DROP TABLE IF EXISTS channels CASCADE;
DROP TABLE IF EXISTS listings CASCADE;
DROP TABLE IF EXISTS mender_deployments CASCADE;
DROP TABLE IF EXISTS deployments CASCADE;
DROP TABLE IF EXISTS mender_releases CASCADE;
DROP TABLE IF EXISTS ownerships CASCADE;
DROP TABLE IF EXISTS devices CASCADE;
DROP TABLE IF EXISTS organization_members CASCADE;
DROP TABLE IF EXISTS organizations CASCADE;
DROP TABLE IF EXISTS sessions CASCADE;
DROP TABLE IF EXISTS users CASCADE;
DROP TABLE IF EXISTS audit_events CASCADE;
DROP TABLE IF EXISTS mender_pat_secret CASCADE;
DROP TABLE IF EXISTS system_config CASCADE;

DROP EXTENSION IF EXISTS pg_trgm;
DROP EXTENSION IF EXISTS pgcrypto;
