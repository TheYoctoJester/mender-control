-- Organization DAG + capability-based RBAC.
--
-- Replaces the flat two-role membership model (organization_members
-- with role IN ('admin','member')) with:
--
--   * a directed acyclic graph over organizations (org_edges),
--     materialised as a reflexive-transitive closure (org_closure)
--     so the per-request permission check and the visible-orgs query
--     are indexed joins, never recursive CTEs;
--   * a capability catalog (capabilities), platform-provided default
--     roles and org-authored custom roles (roles, role_capabilities),
--     and per-(user, org) assignments (role_assignments).
--
-- Semantics (see docs/planning/04-domain-model.md, revised): roles
-- cascade DOWN the graph (a role assigned at org A grants its
-- capabilities over A and every descendant) and resources roll UP (a
-- parent sees the resources of every descendant). The model is purely
-- additive: a capability holds iff some assignment at an ancestor-or-
-- self grants it. There is no deny.
--
-- platform_admin (users.role) is unchanged and stays the global
-- break-glass identity: it short-circuits every capability check and
-- is never modelled as an assignment here.
--
-- organization_members is intentionally left in place for one release
-- for rollback safety; the application stops reading it once this
-- migration lands. A later migration drops it.

-- =========================================================================
-- 1. DAG: edges + reflexive-transitive closure
-- =========================================================================
-- org_edges holds the raw parent -> child relationships. Cycles are
-- rejected at the service layer (a single EXISTS against org_closure)
-- under an advisory lock; the CHECK here only catches the trivial
-- self-loop. org_closure carries one row per reachable
-- (ancestor, descendant) pair, INCLUDING the reflexive (x, x) row for
-- every org, so ancestor/descendant queries never special-case self.
-- No depth column: in a DAG two nodes may be linked by paths of
-- different lengths, so a single depth is ill-defined; reachability
-- (presence of the pair) is all the authz engine needs.

CREATE TABLE org_edges (
    parent_org_id UUID        NOT NULL,
    child_org_id  UUID        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by    UUID,

    PRIMARY KEY (parent_org_id, child_org_id),
    CONSTRAINT fk_org_edges_parent
        FOREIGN KEY (parent_org_id) REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT fk_org_edges_child
        FOREIGN KEY (child_org_id)  REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT fk_org_edges_created_by
        FOREIGN KEY (created_by)    REFERENCES users(id)         ON DELETE SET NULL,
    CONSTRAINT ck_org_edges_no_self_loop CHECK (parent_org_id <> child_org_id)
);

CREATE INDEX ix_org_edges_child ON org_edges (child_org_id);

CREATE TABLE org_closure (
    ancestor_id   UUID NOT NULL,
    descendant_id UUID NOT NULL,

    PRIMARY KEY (ancestor_id, descendant_id),
    CONSTRAINT fk_org_closure_ancestor
        FOREIGN KEY (ancestor_id)   REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT fk_org_closure_descendant
        FOREIGN KEY (descendant_id) REFERENCES organizations(id) ON DELETE CASCADE
);

-- descendant-first serves the permission check (given descendant=orgID,
-- find granting ancestors). The PK (ancestor_id, descendant_id) serves
-- the visible-orgs query (given ancestor, expand descendants).
CREATE INDEX ix_org_closure_descendant ON org_closure (descendant_id, ancestor_id);

-- =========================================================================
-- 2. Capability catalog
-- =========================================================================
-- Platform-owned, seeded here, immutable at runtime. Only delegable
-- (org-scoped) capabilities live here: they are what a role can grant
-- and what cascades in the graph. Platform-only powers (user
-- management, system config, impersonation, channel/listing/release
-- curation, top-level org create/list) are NOT catalog rows -- they
-- stay behind the platform_admin middleware check.

CREATE TABLE capabilities (
    id          UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    resource    VARCHAR(64)  NOT NULL,
    action      VARCHAR(64)  NOT NULL,
    key         VARCHAR(129) GENERATED ALWAYS AS (resource || ':' || action) STORED,
    description VARCHAR(256) NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT uq_capabilities_key UNIQUE (key)
);

-- =========================================================================
-- 3. Roles: platform defaults (org_id NULL, immutable) + org custom
-- =========================================================================
-- is_default rows have org_id NULL and cannot be edited/deleted via the
-- API. Custom rows carry the owning org_id, are visible only within
-- that org, and may only be assigned within that org's subgraph
-- (enforced in the service, not here). is_admin_grant marks the roles
-- that count toward the "at least one effective admin" invariant.

CREATE TABLE roles (
    id             UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id         UUID,
    key            VARCHAR(64)  NOT NULL,
    name           VARCHAR(128) NOT NULL,
    description    VARCHAR(256) NOT NULL DEFAULT '',
    is_default     BOOLEAN      NOT NULL DEFAULT FALSE,
    is_admin_grant BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT fk_roles_org
        FOREIGN KEY (org_id) REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT ck_roles_default_has_no_org CHECK (is_default = (org_id IS NULL)),
    CONSTRAINT ck_roles_key_len  CHECK (char_length(key)  BETWEEN 1 AND 64),
    CONSTRAINT ck_roles_name_len CHECK (char_length(name) BETWEEN 1 AND 128)
);

-- One row per default key; one per (org, key) for custom roles.
CREATE UNIQUE INDEX uq_roles_default_key ON roles (key)         WHERE org_id IS NULL;
CREATE UNIQUE INDEX uq_roles_org_key     ON roles (org_id, key) WHERE org_id IS NOT NULL;
CREATE INDEX        ix_roles_org_created ON roles (org_id, created_at DESC, id DESC);

CREATE TABLE role_capabilities (
    role_id       UUID NOT NULL,
    capability_id UUID NOT NULL,

    PRIMARY KEY (role_id, capability_id),
    CONSTRAINT fk_role_caps_role
        FOREIGN KEY (role_id)       REFERENCES roles(id)        ON DELETE CASCADE,
    CONSTRAINT fk_role_caps_cap
        FOREIGN KEY (capability_id) REFERENCES capabilities(id) ON DELETE RESTRICT
);

CREATE INDEX ix_role_caps_cap ON role_capabilities (capability_id);

-- =========================================================================
-- 4. Assignments: (user, org, role)
-- =========================================================================
-- ON DELETE RESTRICT on role_id means a role in use cannot be deleted
-- (the API surfaces ErrRoleInUse -> 422 rather than silently stripping
-- access). Service accounts are a future principal type: the schema is
-- shaped so a non-human principal can hold an assignment later, but no
-- such column/table is created in this branch.

CREATE TABLE role_assignments (
    user_id    UUID        NOT NULL,
    org_id     UUID        NOT NULL,
    role_id    UUID        NOT NULL,
    granted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    granted_by UUID,

    PRIMARY KEY (user_id, org_id, role_id),
    CONSTRAINT fk_ra_user
        FOREIGN KEY (user_id)    REFERENCES users(id)         ON DELETE CASCADE,
    CONSTRAINT fk_ra_org
        FOREIGN KEY (org_id)     REFERENCES organizations(id) ON DELETE CASCADE,
    CONSTRAINT fk_ra_role
        FOREIGN KEY (role_id)    REFERENCES roles(id)         ON DELETE RESTRICT,
    CONSTRAINT fk_ra_granted_by
        FOREIGN KEY (granted_by) REFERENCES users(id)         ON DELETE SET NULL
);

CREATE INDEX ix_ra_user     ON role_assignments (user_id);
CREATE INDEX ix_ra_org_role ON role_assignments (org_id, role_id);
CREATE INDEX ix_ra_role     ON role_assignments (role_id);

-- =========================================================================
-- 5. Audit gains an organization dimension
-- =========================================================================
-- Lets org owners/admins read audit scoped to their subgraph
-- (audit:read cascades). NULL means platform-level / no org context.
-- No FK, matching audit_events.actor_id: the append-only audit log
-- must survive entity lifecycle (org deletes included), so it never
-- constrains or cascades from the organizations table.

ALTER TABLE audit_events ADD COLUMN organization_id UUID;

CREATE INDEX ix_audit_org_occurred_at_id
    ON audit_events (organization_id, occurred_at DESC, id DESC);

-- =========================================================================
-- 6. Bootstrap: capability catalog + default roles + their capabilities
-- =========================================================================
-- Hard-coded UUIDs for the four default roles mirror the Default
-- Organization convention (see the baseline bootstrap): tooling and
-- the domain layer reference them without a name lookup.

INSERT INTO capabilities (resource, action, description) VALUES
    ('org',        'read',             'View an organization'),
    ('org',        'edit',             'Edit an organization''s name/description/image'),
    ('org',        'create-suborg',    'Create a sub-organization under this org'),
    ('org',        'reparent',         'Add/remove parent edges (restructure the graph)'),
    ('org',        'delete',           'Delete an organization'),
    ('org',        'view-hierarchy',   'View the org''s ancestors and descendants'),
    ('member',     'read',             'List an organization''s members'),
    ('member',     'add',              'Add or invite members to an organization'),
    ('member',     'remove',           'Remove members from an organization'),
    ('member',     'assign-role',      'Change a member''s role'),
    ('role',       'read',             'List roles available to an organization'),
    ('role',       'manage',           'Create/edit/delete this org''s custom roles'),
    ('device',     'read',             'View devices'),
    ('device',     'edit',             'Edit device metadata/image'),
    ('device',     'deploy',           'Create deployments to devices'),
    ('device',     'reassign-org',     'Move a device between organizations'),
    ('device',     'manage-claim-key', 'Regenerate a device claim key'),
    ('group',      'read',             'View device groups'),
    ('group',      'create',           'Create device groups'),
    ('group',      'edit',             'Edit device groups'),
    ('group',      'delete',           'Delete device groups'),
    ('group',      'assign-device',    'Add/remove devices in a group'),
    ('claim',      'review',           'Accept or reject device claims'),
    ('deployment', 'read',             'View deployments'),
    ('deployment', 'abort',            'Abort a deployment'),
    ('ownership',  'manage',           'Assign or revoke device ownerships'),
    ('audit',      'read',             'Read the audit log for this org''s subgraph')
ON CONFLICT (key) DO NOTHING;

INSERT INTO roles (id, org_id, key, name, description, is_default, is_admin_grant) VALUES
    ('00000000-0000-0000-0000-000000000010', NULL, 'owner',    'Owner',    'Full control of the organization, including restructuring the graph and deleting it.', TRUE, TRUE),
    ('00000000-0000-0000-0000-000000000011', NULL, 'admin',    'Admin',    'Full operational and membership control; cannot restructure or delete the org.',        TRUE, TRUE),
    ('00000000-0000-0000-0000-000000000012', NULL, 'operator', 'Operator', 'Day-to-day device, group, claim and deployment work; no membership or structural changes.', TRUE, FALSE),
    ('00000000-0000-0000-0000-000000000013', NULL, 'viewer',   'Viewer',   'Read-only access to the organization.',                                                 TRUE, FALSE)
ON CONFLICT (id) DO NOTHING;

-- Owner: every catalog capability.
INSERT INTO role_capabilities (role_id, capability_id)
SELECT '00000000-0000-0000-0000-000000000010', c.id FROM capabilities c
ON CONFLICT DO NOTHING;

-- Admin: everything except restructuring/deleting the org.
INSERT INTO role_capabilities (role_id, capability_id)
SELECT '00000000-0000-0000-0000-000000000011', c.id FROM capabilities c
WHERE c.key NOT IN ('org:reparent', 'org:delete')
ON CONFLICT DO NOTHING;

-- Operator: day-to-day device operation. Scoped to match the legacy
-- per-org 'member' role exactly (read + deploy + abort), so migrating
-- members to Operator grants them nothing new. Group management, claim
-- review, claim-key regeneration and device edits remain Admin/Owner.
INSERT INTO role_capabilities (role_id, capability_id)
SELECT '00000000-0000-0000-0000-000000000012', c.id FROM capabilities c
WHERE c.key IN (
    'org:read', 'org:view-hierarchy', 'member:read', 'role:read',
    'device:read', 'device:deploy',
    'group:read', 'deployment:read', 'deployment:abort'
)
ON CONFLICT DO NOTHING;

-- Viewer: read-only.
INSERT INTO role_capabilities (role_id, capability_id)
SELECT '00000000-0000-0000-0000-000000000013', c.id FROM capabilities c
WHERE c.key IN (
    'org:read', 'org:view-hierarchy', 'member:read', 'role:read',
    'device:read', 'group:read', 'deployment:read'
)
ON CONFLICT DO NOTHING;

-- =========================================================================
-- 7. Backfill from the flat model
-- =========================================================================
-- Existing orgs are edgeless roots: seed only their reflexive closure
-- rows. org_edges starts empty, which is a valid (forest-of-singletons)
-- DAG.
INSERT INTO org_closure (ancestor_id, descendant_id)
SELECT id, id FROM organizations
ON CONFLICT DO NOTHING;

-- Map organization_members -> role_assignments, preserving behaviour:
--   * the earliest-joined admin of each org becomes Owner (guarantees
--     every previously-administered org keeps an effective admin, and
--     satisfies the root-org invariant);
--   * any other admins become Admin;
--   * members become Operator (today's 'member' can deploy and review
--     claims, so Operator -- not Viewer -- preserves their access).
INSERT INTO role_assignments (user_id, org_id, role_id)
SELECT DISTINCT ON (om.organization_id)
       om.user_id, om.organization_id, '00000000-0000-0000-0000-000000000010'
FROM organization_members om
WHERE om.role = 'admin'
ORDER BY om.organization_id, om.joined_at ASC, om.user_id ASC
ON CONFLICT DO NOTHING;

INSERT INTO role_assignments (user_id, org_id, role_id)
SELECT om.user_id, om.organization_id, '00000000-0000-0000-0000-000000000011'
FROM organization_members om
WHERE om.role = 'admin'
  AND NOT EXISTS (
      SELECT 1 FROM role_assignments ra
      WHERE ra.user_id = om.user_id
        AND ra.org_id  = om.organization_id
        AND ra.role_id = '00000000-0000-0000-0000-000000000010'
  )
ON CONFLICT DO NOTHING;

INSERT INTO role_assignments (user_id, org_id, role_id)
SELECT om.user_id, om.organization_id, '00000000-0000-0000-0000-000000000012'
FROM organization_members om
WHERE om.role = 'member'
ON CONFLICT DO NOTHING;
