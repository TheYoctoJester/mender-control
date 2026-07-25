-- Capability catalog, roles, role-capabilities, and per-(user, org)
-- role assignments, plus the closure-aware authorization primitives.

-- =========================================================================
-- Capability catalog
-- =========================================================================

-- name: ListCapabilities :many
SELECT id, resource, action, key, description
FROM capabilities
ORDER BY resource, action;

-- name: CountCapabilitiesByKeys :one
-- Used to validate that every requested capability key exists before
-- wiring a custom role. Compare the result to len(keys).
SELECT count(*)::bigint AS n
FROM capabilities
WHERE key = ANY(sqlc.arg(keys)::text[]);

-- =========================================================================
-- Roles
-- =========================================================================

-- name: GetRole :one
SELECT id, org_id, key, name, description, is_default, is_admin_grant, created_at, updated_at
FROM roles
WHERE id = sqlc.arg(id)::uuid;

-- name: ListRolesForOrg :many
-- Default (platform) roles plus the given org's custom roles.
SELECT id, org_id, key, name, description, is_default, is_admin_grant, created_at, updated_at
FROM roles
WHERE org_id IS NULL OR org_id = sqlc.arg(org_id)::uuid
ORDER BY is_default DESC, name ASC, id ASC;

-- name: ListRoleCapabilities :many
-- Capabilities of a single role.
SELECT c.id, c.resource, c.action, c.key, c.description
FROM role_capabilities rc
JOIN capabilities c ON c.id = rc.capability_id
WHERE rc.role_id = sqlc.arg(role_id)::uuid
ORDER BY c.resource, c.action;

-- name: ListCapabilitiesForRoles :many
-- Capabilities for a set of roles, tagged with role_id, so a role
-- listing can be populated without an N+1 query.
SELECT rc.role_id, c.id, c.resource, c.action, c.key, c.description
FROM role_capabilities rc
JOIN capabilities c ON c.id = rc.capability_id
WHERE rc.role_id = ANY(sqlc.arg(role_ids)::uuid[])
ORDER BY rc.role_id, c.resource, c.action;

-- name: CreateCustomRole :one
INSERT INTO roles (org_id, key, name, description, is_default, is_admin_grant)
VALUES (
    sqlc.arg(org_id)::uuid,
    sqlc.arg(key)::text,
    sqlc.arg(name)::text,
    sqlc.arg(description)::text,
    FALSE,
    FALSE
)
RETURNING id, org_id, key, name, description, is_default, is_admin_grant, created_at, updated_at;

-- name: UpdateCustomRole :one
UPDATE roles
SET name = sqlc.arg(name)::text,
    description = sqlc.arg(description)::text,
    updated_at = now()
WHERE id = sqlc.arg(id)::uuid AND org_id IS NOT NULL
RETURNING id, org_id, key, name, description, is_default, is_admin_grant, created_at, updated_at;

-- name: DeleteCustomRole :execrows
-- Only custom (org-owned) roles are deletable. The fk_ra_role
-- ON DELETE RESTRICT constraint blocks deletion of a role that still
-- has assignments; the store maps that to ErrRoleInUse.
DELETE FROM roles
WHERE id = sqlc.arg(id)::uuid AND org_id IS NOT NULL;

-- name: DeleteRoleCapabilities :exec
DELETE FROM role_capabilities WHERE role_id = sqlc.arg(role_id)::uuid;

-- name: AddRoleCapabilitiesByKeys :exec
INSERT INTO role_capabilities (role_id, capability_id)
SELECT sqlc.arg(role_id)::uuid, c.id
FROM capabilities c
WHERE c.key = ANY(sqlc.arg(keys)::text[])
ON CONFLICT DO NOTHING;

-- =========================================================================
-- Assignments
-- =========================================================================

-- name: InsertAssignment :exec
INSERT INTO role_assignments (user_id, org_id, role_id, granted_by)
VALUES (
    sqlc.arg(user_id)::uuid,
    sqlc.arg(org_id)::uuid,
    sqlc.arg(role_id)::uuid,
    sqlc.narg(granted_by)::uuid
)
ON CONFLICT DO NOTHING;

-- name: DeleteAssignment :execrows
DELETE FROM role_assignments
WHERE user_id = sqlc.arg(user_id)::uuid
  AND org_id  = sqlc.arg(org_id)::uuid
  AND role_id = sqlc.arg(role_id)::uuid;

-- name: DeleteUserAssignmentsInOrg :execrows
DELETE FROM role_assignments
WHERE user_id = sqlc.arg(user_id)::uuid
  AND org_id  = sqlc.arg(org_id)::uuid;

-- name: ListAssignmentsForUser :many
SELECT user_id, org_id, role_id, granted_at, granted_by
FROM role_assignments
WHERE user_id = sqlc.arg(user_id)::uuid
ORDER BY org_id, role_id;

-- name: ListAssignmentsForOrg :many
SELECT user_id, org_id, role_id, granted_at, granted_by
FROM role_assignments
WHERE org_id = sqlc.arg(org_id)::uuid
ORDER BY user_id, role_id;

-- =========================================================================
-- Closure-aware authorization primitives
-- =========================================================================

-- name: UserHasCapabilityAt :one
-- A capability holds at org_id iff the user has an assignment at some
-- ancestor-or-self of org_id whose role grants it.
SELECT EXISTS (
    SELECT 1
    FROM role_assignments ra
    JOIN org_closure c        ON c.ancestor_id = ra.org_id
                             AND c.descendant_id = sqlc.arg(org_id)::uuid
    JOIN role_capabilities rc ON rc.role_id = ra.role_id
    JOIN capabilities cap     ON cap.id = rc.capability_id
    WHERE ra.user_id = sqlc.arg(user_id)::uuid
      AND cap.key    = sqlc.arg(capability_key)::text
) AS allowed;

-- name: VisibleOrgIDsForUser :many
-- Every org the user can see: their assignment orgs plus all
-- descendants (resources roll up). Deduplicated by DISTINCT.
SELECT DISTINCT c.descendant_id AS org_id
FROM role_assignments ra
JOIN org_closure c ON c.ancestor_id = ra.org_id
WHERE ra.user_id = sqlc.arg(user_id)::uuid;

-- name: VisibleOrgIDsForUserWithCapability :many
-- Like VisibleOrgIDsForUser but restricted to orgs the user can see
-- *through a role that grants the given capability* — i.e. the roll-up
-- set for a specific capability rather than any membership.
SELECT DISTINCT c.descendant_id AS org_id
FROM role_assignments ra
JOIN org_closure c        ON c.ancestor_id = ra.org_id
JOIN role_capabilities rc ON rc.role_id = ra.role_id
JOIN capabilities cap     ON cap.id = rc.capability_id
WHERE ra.user_id = sqlc.arg(user_id)::uuid
  AND cap.key    = sqlc.arg(capability_key)::text;

-- name: CountEffectiveAdmins :one
-- Distinct active users holding an admin-grant role at org_id or any
-- of its ancestors.
SELECT count(DISTINCT ra.user_id)::bigint AS n
FROM role_assignments ra
JOIN org_closure c ON c.ancestor_id = ra.org_id
                  AND c.descendant_id = sqlc.arg(org_id)::uuid
JOIN roles r       ON r.id = ra.role_id AND r.is_admin_grant = TRUE
JOIN users u       ON u.id = ra.user_id AND u.status = 'active';

-- name: OrgsMissingEffectiveAdmin :many
-- Given a root org, returns any org in its descendant-or-self set that
-- currently has zero effective admins. Run AFTER a mutation inside the
-- same transaction: a non-empty result means the mutation left some
-- org unadministrable and must be rolled back (ErrLastAdmin).
SELECT d.descendant_id AS org_id
FROM org_closure d
WHERE d.ancestor_id = sqlc.arg(root_id)::uuid
  AND NOT EXISTS (
      SELECT 1
      FROM role_assignments ra
      JOIN org_closure c ON c.ancestor_id = ra.org_id
                        AND c.descendant_id = d.descendant_id
      JOIN roles r ON r.id = ra.role_id AND r.is_admin_grant = TRUE
      JOIN users u ON u.id = ra.user_id AND u.status = 'active'
  );

-- name: OrgsStrandedByDisablingUser :many
-- Orgs that would be left with zero effective admins if the given user
-- were deactivated: every org in the descendant-or-self set of an org
-- where the user holds an admin-grant role, for which no OTHER active
-- user holds an admin-grant at an ancestor-or-self. Checked BEFORE
-- disabling so the mutation can be refused (ErrLastAdmin) without a
-- rollback.
SELECT DISTINCT target.descendant_id AS org_id
FROM role_assignments ura
JOIN roles ur           ON ur.id = ura.role_id AND ur.is_admin_grant = TRUE
JOIN org_closure target ON target.ancestor_id = ura.org_id
WHERE ura.user_id = sqlc.arg(user_id)::uuid
  AND NOT EXISTS (
      SELECT 1
      FROM role_assignments ra
      JOIN org_closure c ON c.ancestor_id = ra.org_id
                        AND c.descendant_id = target.descendant_id
      JOIN roles r ON r.id = ra.role_id AND r.is_admin_grant = TRUE
      JOIN users u ON u.id = ra.user_id AND u.status = 'active'
      WHERE ra.user_id <> sqlc.arg(user_id)::uuid
  );
