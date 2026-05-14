// Package organization owns the Organization entity and the per-
// (user, organization) membership edge introduced in slice 11.
//
// An Organization is an MC-internal grouping of users and devices.
// The platform is still single-tenant against one Mender Server
// tenant; organizations are a logical layer below that.
//
// Membership.Role is the per-org role (admin or member). The
// global users.role distinguishes platform_admin from regular
// users, and is independent of org membership.
package organization

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Sentinel errors. Repository implementations translate
// driver/storage errors into these so callers can branch on
// errors.Is without importing pgx.
var (
	ErrNotFound      = errors.New("organization: not found")
	ErrAlreadyExists = errors.New("organization: already exists")
	// ErrAlreadyMember is returned by AddMember when (user, org)
	// already exists. Distinct from ErrAlreadyExists (which the
	// org-name uniqueness path uses) so handlers can surface a
	// truthful message — getting "organization with that name
	// already exists" on a member-add was confusing on the SPA.
	ErrAlreadyMember = errors.New("organization: user is already a member")
	// ErrLastAdmin is returned by RemoveMember and
	// UpdateMemberRole when the operation would leave an org with
	// zero admins. The invariant is enforced at the domain layer
	// (rather than via SQL trigger) because the in-memory fakes
	// need to honour it too.
	ErrLastAdmin = errors.New("organization: would leave the org with zero admins")
	// ErrNotEmpty is returned by Delete when the org still has
	// devices attached. Members are cascaded by FK; devices are
	// deliberately not, so an admin has to move the fleet first.
	ErrNotEmpty = errors.New("organization: still has devices attached")
)

const (
	MaxNameLength        = 256
	MaxDescriptionLength = 8192
)

// DefaultOrganizationID is the hard-coded UUID of the
// auto-created Default Organization (see the slice-11 migration).
// Tooling can refer to it without a name lookup; the production
// code never depends on it being there at runtime.
var DefaultOrganizationID = uuid.MustParse("00000000-0000-0000-0000-000000000001")

type Organization struct {
	ID          uuid.UUID
	Name        string
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ImageID     *uuid.UUID
}

// Role is the per-organization membership role. Distinct from the
// global users.Role; one human can be an admin in org A and a
// member in org B.
type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

func (r Role) Valid() bool {
	return r == RoleAdmin || r == RoleMember
}

type Member struct {
	UserID         uuid.UUID
	OrganizationID uuid.UUID
	Role           Role
	JoinedAt       time.Time
}

// MemberDetail enriches Member with the user-facing fields the
// detail UI needs (email, display name, status). The repository
// produces this by joining users; consumers don't have to do a
// second round-trip.
type MemberDetail struct {
	Member
	Email       string
	DisplayName string
	GlobalRole  string // users.role at join time of the listing query
}
