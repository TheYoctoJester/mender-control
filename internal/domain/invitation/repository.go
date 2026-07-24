package invitation

import (
	"context"

	"github.com/google/uuid"
)

// Repository persists organization invitations. Token digests are
// supplied by the caller (the API hashes the raw token); the store
// never sees the raw value.
type Repository interface {
	// Create inserts a pending invitation with the given token digest.
	Create(ctx context.Context, inv Invitation, tokenHash string) (Invitation, error)
	// ListForOrg returns an org's invitations, newest first.
	ListForOrg(ctx context.Context, orgID uuid.UUID) ([]Invitation, error)
	// ListPendingForEmail returns pending invitations addressed to the
	// given (lowercased) email.
	ListPendingForEmail(ctx context.Context, email string) ([]Invitation, error)
	// GetByTokenHash resolves an invitation by its token digest, or
	// ErrNotFound.
	GetByTokenHash(ctx context.Context, tokenHash string) (Invitation, error)
	// Revoke marks a pending invitation revoked. Scoped to orgID so a
	// caller can only revoke invitations of the org they administer.
	// Returns ErrNotFound if absent, ErrNotPending if already resolved.
	Revoke(ctx context.Context, id, orgID uuid.UUID) error
	// MarkAccepted transitions a pending invitation to accepted.
	MarkAccepted(ctx context.Context, id uuid.UUID) error
}
