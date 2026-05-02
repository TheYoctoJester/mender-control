-- Slice 11: organizations as a user/device scope.
--
-- Introduces a middle layer between the global platform admin and
-- individual users:
--
--   organizations           -- named groupings (one per customer/team)
--   organization_members    -- (user, org, role) edge with role ∈ {admin, member}
--   devices.organization_id -- every device belongs to exactly one org
--
-- Multi-tenancy at the MC level was originally a v1 non-goal
-- (`docs/planning/01-overview.md` §5, `06-database-schema.md` §-).
-- This migration ships the revised decision: orgs are MC-internal
-- groupings; each MC instance still talks to exactly one Mender
-- Server tenant.
--
-- Role rename rides along in this migration: the global users.role
-- enum {customer_admin, end_user} → {platform_admin, regular}. The
-- per-org role lives in organization_members.role.

-- 1. New tables ---------------------------------------------------------------

CREATE TABLE organizations (
    id          UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name        VARCHAR(256) NOT NULL,
    description TEXT         NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT uq_organizations_name        UNIQUE (name),
    CONSTRAINT ck_organizations_name_len    CHECK (char_length(name) BETWEEN 1 AND 256),
    CONSTRAINT ck_organizations_description_len CHECK (char_length(description) <= 8192)
);

CREATE INDEX ix_organizations_created_at_id ON organizations (created_at DESC, id DESC);

CREATE TABLE organization_members (
    user_id         UUID        NOT NULL,
    organization_id UUID        NOT NULL,
    role            VARCHAR(16) NOT NULL,
    joined_at       TIMESTAMPTZ NOT NULL DEFAULT now(),

    PRIMARY KEY (user_id, organization_id),
    CONSTRAINT fk_org_members_user
        FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT fk_org_members_organization
        FOREIGN KEY (organization_id) REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT ck_org_members_role CHECK (role IN ('admin', 'member'))
);

CREATE INDEX ix_org_members_org_role ON organization_members (organization_id, role);
CREATE INDEX ix_org_members_user     ON organization_members (user_id);

-- 2. Devices gain organization_id ---------------------------------------------

-- Devices always belong to exactly one organization. The DEFAULT
-- pins new arrivals to the Default Organization so the device-sync
-- worker keeps working out of the box; admins move them to other
-- orgs via the management API after the fact.
ALTER TABLE devices ADD COLUMN organization_id UUID
    DEFAULT '00000000-0000-0000-0000-000000000001'::UUID
    REFERENCES organizations(id) ON DELETE RESTRICT;
CREATE INDEX ix_devices_organization ON devices (organization_id);

-- 3. Bootstrap the Default Organization ---------------------------------------
--
-- Hard-coded UUID so admin tooling can refer to it without an
-- extra lookup. Existing rows (users, devices) get folded in below.

INSERT INTO organizations (id, name, description)
VALUES (
    '00000000-0000-0000-0000-000000000001',
    'Default Organization',
    'Auto-created during the slice-11 migration to host pre-org users and devices.'
);

-- 4. Migrate existing users into the Default Org ------------------------------
--
-- customer_admin → admin in Default Org (so the existing platform
-- admin retains org-admin powers there). end_user → member.

INSERT INTO organization_members (user_id, organization_id, role)
SELECT
    id,
    '00000000-0000-0000-0000-000000000001'::UUID,
    CASE WHEN role = 'customer_admin' THEN 'admin' ELSE 'member' END
FROM users;

-- 5. Migrate existing devices to the Default Org ------------------------------

UPDATE devices
   SET organization_id = '00000000-0000-0000-0000-000000000001'
 WHERE organization_id IS NULL;

-- 6. Lock devices.organization_id NOT NULL ------------------------------------

ALTER TABLE devices ALTER COLUMN organization_id SET NOT NULL;

-- 7. Role rename --------------------------------------------------------------

ALTER TABLE users DROP CONSTRAINT ck_users_role;
UPDATE users SET role = 'platform_admin' WHERE role = 'customer_admin';
UPDATE users SET role = 'regular'        WHERE role = 'end_user';
ALTER TABLE users ADD CONSTRAINT ck_users_role
    CHECK (role IN ('platform_admin', 'regular'));
