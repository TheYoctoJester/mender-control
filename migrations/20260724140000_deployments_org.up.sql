-- Give deployments an organization dimension so the deployment list
-- can be scoped by deployment:read and abort gated by
-- deployment:abort, without the expensive target_device_ids join.
--
-- Nullable: a deployment whose targets span more than one org (or none
-- resolvable) is left uncategorized and stays visible only to platform
-- admins in the org-scoped list. ON DELETE SET NULL mirrors the
-- devices.organization_id behaviour: deleting an org doesn't cascade
-- away historical deployment rows.
ALTER TABLE deployments
    ADD COLUMN organization_id UUID;

ALTER TABLE deployments
    ADD CONSTRAINT fk_deployments_organization
        FOREIGN KEY (organization_id) REFERENCES organizations(id)
        ON DELETE SET NULL ON UPDATE NO ACTION;

-- Supports the org-scoped list: filter by organization_id then the
-- existing (created_at DESC, id DESC) cursor pagination.
CREATE INDEX idx_deployments_organization_id
    ON deployments (organization_id, created_at DESC, id DESC);
