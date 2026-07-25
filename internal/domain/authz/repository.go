package authz

import (
	"context"

	"github.com/google/uuid"
)

// Repository persists the capability catalog, roles, role
// assignments, and the organization DAG (edges + closure). It owns
// every table introduced by the org_dag_rbac migration; the flat
// organizations row itself stays with organization.Repository.
//
// Cross-table invariants that cannot be expressed as SQL constraints
// are enforced here in the domain/store layer (and mirrored by the
// in-memory Fake): cycle rejection on AddEdge, the custom-role
// subgraph scope guard on Assign, and the "at least one effective
// admin" invariant on Unassign/RemoveEdge.
type Repository interface {
	// --- Capability catalog ---------------------------------------------------

	ListCapabilities(ctx context.Context) ([]Capability, error)

	// --- Roles ----------------------------------------------------------------

	// GetRole returns the role with its capabilities populated, or
	// ErrRoleNotFound.
	GetRole(ctx context.Context, id uuid.UUID) (Role, error)
	// ListRoles returns the platform default roles plus the given
	// org's custom roles, each with capabilities populated.
	ListRoles(ctx context.Context, orgID uuid.UUID) ([]Role, error)
	// CreateCustomRole creates a custom role owned by orgID from the
	// given capability keys. Returns ErrRoleExists on key collision
	// within the org and ErrUnknownCapability if any key is not in the
	// catalog.
	CreateCustomRole(ctx context.Context, orgID uuid.UUID, key, name, description string, capabilityKeys []string) (Role, error)
	// UpdateCustomRole replaces a custom role's name, description and
	// capabilities. Returns ErrRoleImmutable for a default role,
	// ErrRoleNotFound if absent, ErrUnknownCapability on a bad key.
	UpdateCustomRole(ctx context.Context, roleID uuid.UUID, name, description string, capabilityKeys []string) (Role, error)
	// DeleteCustomRole removes a custom role. Returns ErrRoleImmutable
	// for a default role and ErrRoleInUse if assignments remain.
	DeleteCustomRole(ctx context.Context, roleID uuid.UUID) error

	// --- Assignments ----------------------------------------------------------

	// Assign grants (user, org, role). Enforces the custom-role
	// subgraph scope guard (ErrRoleOutOfScope). Idempotent.
	Assign(ctx context.Context, userID, orgID, roleID uuid.UUID, grantedBy *uuid.UUID) error
	// Unassign removes (user, org, role). If the role is an
	// admin-grant, the effective-admin invariant is checked over the
	// org's descendant-or-self set and ErrLastAdmin returned (with no
	// change committed) on violation.
	Unassign(ctx context.Context, userID, orgID, roleID uuid.UUID) error
	ListAssignmentsForUser(ctx context.Context, userID uuid.UUID) ([]Assignment, error)
	ListAssignmentsForOrg(ctx context.Context, orgID uuid.UUID) ([]Assignment, error)
	// SetMemberRole makes roleID the user's sole role in orgID,
	// removing any other assignments they hold there. Enforces the
	// custom-role subgraph scope (ErrRoleOutOfScope) and the
	// effective-admin invariant (ErrLastAdmin).
	SetMemberRole(ctx context.Context, userID, orgID, roleID uuid.UUID, grantedBy *uuid.UUID) error
	// RemoveOrgMember removes all of the user's assignments in orgID,
	// subject to the effective-admin invariant.
	RemoveOrgMember(ctx context.Context, userID, orgID uuid.UUID) error

	// --- Organization DAG -----------------------------------------------------

	// SeedOrgClosure inserts the reflexive (self, self) closure row for
	// a newly created org. Must be called when an org is created.
	SeedOrgClosure(ctx context.Context, orgID uuid.UUID) error
	// AddEdge adds a parent->child edge and maintains the closure.
	// Returns ErrWouldCreateCycle if child already reaches parent.
	AddEdge(ctx context.Context, parentID, childID uuid.UUID, createdBy *uuid.UUID) error
	// RemoveEdge removes a parent->child edge and rebuilds the closure.
	// Returns ErrLastAdmin if the removal would strand any org in the
	// child's subtree without an effective admin.
	RemoveEdge(ctx context.Context, parentID, childID uuid.UUID) error
	// Ancestors / Descendants exclude the org itself.
	Ancestors(ctx context.Context, orgID uuid.UUID) ([]uuid.UUID, error)
	Descendants(ctx context.Context, orgID uuid.UUID) ([]uuid.UUID, error)
	IsAncestor(ctx context.Context, ancestorID, descendantID uuid.UUID) (bool, error)
	// ChildEdges returns the direct children of an org (used by the
	// org-delete guard).
	ChildEdges(ctx context.Context, parentID uuid.UUID) ([]uuid.UUID, error)
	// ParentEdges returns the direct parents of an org.
	ParentEdges(ctx context.Context, childID uuid.UUID) ([]uuid.UUID, error)

	// --- Closure-aware authorization primitives -------------------------------

	// HasCapabilityAt reports whether the user holds capabilityKey at
	// orgID, considering assignments at orgID and every ancestor.
	HasCapabilityAt(ctx context.Context, userID, orgID uuid.UUID, capabilityKey string) (bool, error)
	// VisibleOrgIDs returns every org whose resources the user can see
	// (assignment orgs plus all descendants).
	VisibleOrgIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// VisibleOrgIDsForCapability is VisibleOrgIDs restricted to the
	// roll-up set reachable through a role granting capabilityKey.
	VisibleOrgIDsForCapability(ctx context.Context, userID uuid.UUID, capabilityKey string) ([]uuid.UUID, error)
	// CountEffectiveAdmins counts distinct active users holding an
	// admin-grant role at orgID or any ancestor.
	CountEffectiveAdmins(ctx context.Context, orgID uuid.UUID) (int, error)
	// OrgsStrandedByDisablingUser returns the orgs that would be left
	// with zero effective admins if the given user were deactivated.
	// Empty result means the user can be safely disabled. Checked
	// before the disable so it can be refused with ErrLastAdmin.
	OrgsStrandedByDisablingUser(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}
