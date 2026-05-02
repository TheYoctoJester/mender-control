package user

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Repository abstracts the persistent store of users. The Postgres
// implementation lives in internal/store/postgres; tests use the in-memory
// Fake from this package.
type Repository interface {
	Create(ctx context.Context, u User) error
	Get(ctx context.Context, id uuid.UUID) (User, error)
	GetByEmail(ctx context.Context, email string) (User, error)
	Update(ctx context.Context, u User) error
	SetPassword(ctx context.Context, id uuid.UUID, hash string) error
	SetStatus(ctx context.Context, id uuid.UUID, status Status) error
	TouchLastLogin(ctx context.Context, id uuid.UUID, when time.Time) error
	List(ctx context.Context, filter ListFilter) (pagination.Page[User], error)

	// CountActivePlatformAdmins returns the number of users with role
	// 'platform_admin' AND status 'active'. Used by handleUpdateUser
	// to enforce the ≥1-active-platform-admin invariant before
	// letting an admin demote or disable themselves into a system
	// with zero remaining admins.
	CountActivePlatformAdmins(ctx context.Context) (int, error)
}

// ListFilter narrows the result set returned by Repository.List.
type ListFilter struct {
	Role   *Role
	Status *Status
	Search string
	pagination.PageRequest
}

// SessionRepository persists Session records keyed by the opaque cookie value.
type SessionRepository interface {
	Create(ctx context.Context, s Session) error
	Get(ctx context.Context, id string) (Session, error)
	Delete(ctx context.Context, id string) error
	DeleteForUser(ctx context.Context, userID uuid.UUID) error
	DeleteExpired(ctx context.Context) (int64, error)

	// SetImpersonation flips the impersonated_user_id on a single
	// session row. Pass nil to stop impersonating. Returns
	// ErrSessionNotFound if the row is missing.
	SetImpersonation(ctx context.Context, sessionID string, impersonated *uuid.UUID) error
}
