// Package invitation owns the organization-invitation entity: the
// minimal, SMTP-free onboarding path for the DAG + RBAC model. An org
// admin invites an email to a role; the invitee accepts a single-use
// token, which creates their membership.
package invitation

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound   = errors.New("invitation: not found")
	ErrNotPending = errors.New("invitation: not pending")
	ErrExpired    = errors.New("invitation: expired")
)

const MaxEmailLength = 320

// Status is the invitation lifecycle state.
type Status string

const (
	StatusPending  Status = "pending"
	StatusAccepted Status = "accepted"
	StatusRevoked  Status = "revoked"
	StatusExpired  Status = "expired"
)

// Invitation is a pending (or resolved) offer to join an organization
// with a given role. The raw token is never held here; only its digest
// lives in storage.
type Invitation struct {
	ID             uuid.UUID
	OrganizationID uuid.UUID
	Email          string
	RoleID         uuid.UUID
	InvitedBy      *uuid.UUID
	Status         Status
	ExpiresAt      time.Time
	CreatedAt      time.Time
	AcceptedAt     *time.Time
}

// Expired reports whether the invitation is past its expiry as of now.
func (i Invitation) Expired(now time.Time) bool {
	return now.After(i.ExpiresAt)
}
