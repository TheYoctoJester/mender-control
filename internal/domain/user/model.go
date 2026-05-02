// Package user owns the User and Session entities, the IdentitySource
// abstraction, and the management-side Repository interface.
//
// The User struct represents both end users (device operators) and customer
// admins (manufacturer staff), distinguished by Role. Sessions are server-side
// records keyed by an opaque cookie value.
//
// See docs/planning/04-domain-model.md §2 for the full type and constraint
// specification.
package user

import (
	"net"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Role string

const (
	// RoleRegular is the default role for any user that is not a
	// platform administrator. Slice 11 introduces organizations
	// as the user/device scope; per-org role lives on the
	// organization_members edge, not here.
	RoleRegular Role = "regular"
	// RolePlatformAdmin is the system-wide administrator role.
	// Platform admins manage organizations, system config,
	// Mender bootstrap, and the Mender PAT. They are implicitly
	// admins of every organization for permission checks.
	RolePlatformAdmin Role = "platform_admin"
)

func (r Role) Valid() bool {
	return r == RoleRegular || r == RolePlatformAdmin
}

type Status string

const (
	StatusActive   Status = "active"
	StatusDisabled Status = "disabled"
)

func (s Status) Valid() bool {
	return s == StatusActive || s == StatusDisabled
}

type User struct {
	ID           uuid.UUID
	Email        string
	DisplayName  string
	Role         Role
	Status       Status
	PasswordHash string
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const (
	MaxEmailLength       = 320
	MaxDisplayNameLength = 256
	MaxPasswordHashSize  = 255
)

// NormalizeEmail lowercases and trims the input, matching the constraint on
// the users.email column.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

type Session struct {
	ID        string
	UserID    uuid.UUID
	CreatedAt time.Time
	ExpiresAt time.Time
	IPAddr    net.IP
	UserAgent string

	// ImpersonatedUserID, when non-nil, is the user the session is
	// currently acting as. UserID is the session owner (the admin
	// who originally logged in); ImpersonatedUserID is set by
	// POST /api/v1/admin/impersonate/{id} and cleared by
	// POST /api/v1/auth/stop-impersonation. The auth layer resolves
	// the request's effective identity from this column, so the
	// rest of the API treats the request as if the impersonated
	// user had logged in.
	ImpersonatedUserID *uuid.UUID
}

// IsImpersonating reports whether ImpersonatedUserID is set.
func (s Session) IsImpersonating() bool { return s.ImpersonatedUserID != nil }

// MaxUserAgentLength matches the column width on sessions.user_agent. Callers
// must truncate user agents before storage.
const MaxUserAgentLength = 256
