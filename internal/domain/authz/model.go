// Package authz owns the capability-based authorization model that
// replaces the flat two-role membership from slice 11: a capability
// catalog, platform-default and org-custom roles, per-(user, org)
// role assignments, and the organization DAG (edges + reflexive-
// transitive closure) those assignments cascade over.
//
// Semantics: roles cascade DOWN the graph (a role assigned at org A
// grants its capabilities over A and every descendant) and resources
// roll UP (a parent sees the resources of every descendant). The
// model is purely additive -- a capability holds iff some assignment
// at an ancestor-or-self grants it; there is no deny.
//
// The global users.role (platform_admin) is orthogonal and handled by
// the Authorizer service, which short-circuits every check for a
// platform admin before consulting the repository.
package authz

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Sentinel errors. Repository implementations translate storage
// errors into these so callers can branch on errors.Is without
// importing pgx.
var (
	ErrRoleNotFound = errors.New("authz: role not found")
	// ErrRoleImmutable is returned when a mutation targets a platform
	// default role (org_id IS NULL).
	ErrRoleImmutable = errors.New("authz: default roles cannot be modified")
	// ErrRoleOutOfScope is returned by Assign when a custom role is
	// assigned outside its owning org's subgraph -- that would let its
	// capabilities cascade to orgs the owning org does not reach.
	ErrRoleOutOfScope = errors.New("authz: role cannot be assigned outside its owning organization's subgraph")
	// ErrRoleInUse is returned by DeleteCustomRole when assignments
	// still reference the role (fk ON DELETE RESTRICT).
	ErrRoleInUse = errors.New("authz: role still has active assignments")
	// ErrRoleExists is returned when a custom role key collides within
	// an org.
	ErrRoleExists = errors.New("authz: a role with that key already exists in this organization")
	// ErrUnknownCapability is returned when a requested capability key
	// is not in the catalog.
	ErrUnknownCapability = errors.New("authz: unknown capability")
	// ErrLastAdmin is returned when an operation would leave some
	// organization with zero effective admins (no active user holding
	// an admin-grant role at that org or any ancestor).
	ErrLastAdmin = errors.New("authz: operation would leave an organization with no effective admin")
	// ErrWouldCreateCycle is returned by AddEdge when the new edge
	// would introduce a cycle into the organization DAG.
	ErrWouldCreateCycle = errors.New("authz: edge would create a cycle in the organization graph")
)

// Default role IDs, seeded by the org_dag_rbac migration. Hard-coded
// like organization.DefaultOrganizationID so tooling and callers can
// reference them without a key lookup.
var (
	RoleOwnerID    = uuid.MustParse("00000000-0000-0000-0000-000000000010")
	RoleAdminID    = uuid.MustParse("00000000-0000-0000-0000-000000000011")
	RoleOperatorID = uuid.MustParse("00000000-0000-0000-0000-000000000012")
	RoleViewerID   = uuid.MustParse("00000000-0000-0000-0000-000000000013")
)

// Custom-role field bounds, matching the roles table CHECK
// constraints.
const (
	MaxRoleKeyLength         = 64
	MaxRoleNameLength        = 128
	MaxRoleDescriptionLength = 256
)

// Capability is one entry in the platform capability catalog. Key is
// the canonical "resource:action" string used everywhere else.
type Capability struct {
	ID          uuid.UUID
	Resource    string
	Action      string
	Key         string
	Description string
}

// Role is a named bundle of capabilities. A default role has OrgID nil
// and IsDefault true and is immutable; a custom role carries the
// owning org's ID and may be edited by that org. IsAdminGrant marks
// the roles that satisfy the effective-admin invariant.
type Role struct {
	ID           uuid.UUID
	OrgID        *uuid.UUID
	Key          string
	Name         string
	Description  string
	IsDefault    bool
	IsAdminGrant bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// Capabilities is populated by GetRole/ListRoles; empty otherwise.
	Capabilities []Capability
}

// Assignment is a single (user, org, role) grant.
type Assignment struct {
	UserID    uuid.UUID
	OrgID     uuid.UUID
	RoleID    uuid.UUID
	GrantedAt time.Time
	GrantedBy *uuid.UUID
}
