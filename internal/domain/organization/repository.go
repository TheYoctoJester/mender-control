package organization

import (
	"context"

	"github.com/google/uuid"
)

// ListFilter narrows the organization list. Search is a
// case-insensitive substring match on name; the page size caps
// the row count.
type ListFilter struct {
	Search   string
	PageSize int
}

// Repository persists Organizations and their (user, org, role)
// memberships. The "≥1 admin per org" invariant is enforced here
// in the domain layer, not via a SQL trigger — see ErrLastAdmin.
//
// All membership writes are best-effort scoped to a single
// transaction by the Postgres implementation; the in-memory Fake
// achieves the same atomicity by holding a mutex.
type Repository interface {
	// --- Organizations ---------------------------------------------------------

	GetOrganization(ctx context.Context, id uuid.UUID) (Organization, error)
	CreateOrganization(ctx context.Context, o Organization) (Organization, error)
	UpdateOrganization(ctx context.Context, o Organization) (Organization, error)
	// DeleteOrganization removes the org. Members cascade away
	// (FK ON DELETE CASCADE). Returns ErrNotEmpty if any devices
	// still reference it.
	DeleteOrganization(ctx context.Context, id uuid.UUID) error
	ListOrganizations(ctx context.Context, filter ListFilter) ([]Organization, error)

	// --- Membership -----------------------------------------------------------

	// AddMember inserts (user, org, role). Returns ErrAlreadyMember
	// when the (user, org) pair is already there; ErrNotFound when
	// either side's FK target is missing.
	AddMember(ctx context.Context, userID, orgID uuid.UUID, role Role) error
	// RemoveMember deletes the (user, org) row. Returns
	// ErrLastAdmin if the user is the only admin of the org.
	RemoveMember(ctx context.Context, userID, orgID uuid.UUID) error
	// UpdateMemberRole flips the role on an existing membership.
	// Returns ErrLastAdmin if demoting the only admin.
	UpdateMemberRole(ctx context.Context, userID, orgID uuid.UUID, role Role) error

	// ListMembers returns the org's members enriched with user
	// fields (email, display name) for the detail UI.
	ListMembers(ctx context.Context, orgID uuid.UUID) ([]MemberDetail, error)
	// ListMembershipsForUser returns every (org, role) the user
	// belongs to. Used by /me/organizations and by middleware
	// auth checks that scope by membership.
	ListMembershipsForUser(ctx context.Context, userID uuid.UUID) ([]Member, error)

	// MembershipFor returns the role the user has in the named
	// org, or ErrNotFound if no membership exists. The middleware
	// uses this on every org-scoped request, so it is the
	// hot-path query.
	MembershipFor(ctx context.Context, userID, orgID uuid.UUID) (Member, error)

	// CountAdmins returns how many admin members the org has. Used
	// by handlers that need to surface the "last admin" state in
	// the UI before the user attempts the operation.
	CountAdmins(ctx context.Context, orgID uuid.UUID) (int, error)
}
