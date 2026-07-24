-- Reverse of the org DAG + RBAC migration. Drops in reverse FK
-- dependency order. organization_members was left intact by the up
-- migration, so rolling back simply removes the new structures; the
-- flat membership data is still present to fall back on.

DROP INDEX IF EXISTS ix_audit_org_occurred_at_id;
ALTER TABLE audit_events DROP COLUMN IF EXISTS organization_id;

DROP TABLE IF EXISTS role_assignments;
DROP TABLE IF EXISTS role_capabilities;
DROP TABLE IF EXISTS roles;
DROP TABLE IF EXISTS capabilities;

DROP TABLE IF EXISTS org_closure;
DROP TABLE IF EXISTS org_edges;
