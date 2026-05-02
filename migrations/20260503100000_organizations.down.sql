-- Reverse of slice 11 organizations migration.
--
-- The ordering matters: drop FK-dependent rows/columns first, then
-- the role rename, then the new tables.

-- 1. Restore role enum --------------------------------------------------------

ALTER TABLE users DROP CONSTRAINT ck_users_role;
UPDATE users SET role = 'customer_admin' WHERE role = 'platform_admin';
UPDATE users SET role = 'end_user'       WHERE role = 'regular';
ALTER TABLE users ADD CONSTRAINT ck_users_role
    CHECK (role IN ('end_user', 'customer_admin'));

-- 2. Drop devices.organization_id ---------------------------------------------

DROP INDEX IF EXISTS ix_devices_organization;
ALTER TABLE devices DROP COLUMN organization_id;

-- 3. Drop new tables ----------------------------------------------------------

DROP INDEX IF EXISTS ix_org_members_user;
DROP INDEX IF EXISTS ix_org_members_org_role;
DROP TABLE IF EXISTS organization_members;

DROP INDEX IF EXISTS ix_organizations_created_at_id;
DROP TABLE IF EXISTS organizations;
