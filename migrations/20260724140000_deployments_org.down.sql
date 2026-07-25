DROP INDEX IF EXISTS idx_deployments_organization_id;
ALTER TABLE deployments DROP CONSTRAINT IF EXISTS fk_deployments_organization;
ALTER TABLE deployments DROP COLUMN IF EXISTS organization_id;
