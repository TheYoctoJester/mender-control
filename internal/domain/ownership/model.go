// Package ownership owns the relation between an end-user account and
// a device. See docs/planning/04-domain-model.md §4 and
// docs/planning/06-database-schema.md §4.5.
//
// A device has at most one ACTIVE ownership at a time; history is
// preserved by setting unassigned_at/unassigned_by on the previous
// row. Reassignment runs as one transaction (unassign + insert) so
// the partial unique index stays consistent.
package ownership

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Ownership maps 1:1 to a row in the ownerships table.
type Ownership struct {
	ID           uuid.UUID
	DeviceID     uuid.UUID
	OwnerID      uuid.UUID
	AssignedAt   time.Time
	AssignedBy   uuid.UUID
	UnassignedAt *time.Time
	UnassignedBy *uuid.UUID
	Notes        string
}

// Active reports whether this ownership is the currently-active one
// for its device.
func (o Ownership) Active() bool { return o.UnassignedAt == nil }

const MaxNotesLength = 1000

var (
	// ErrNotFound is returned when no Ownership matches the lookup.
	ErrNotFound = errors.New("ownership not found")

	// ErrDeviceAlreadyOwned is returned when the caller tries to
	// Assign a device that already has an active ownership and did
	// not opt into reassignment via Reassign.
	ErrDeviceAlreadyOwned = errors.New("device already has an active owner")

	// ErrOwnerNotEndUser is returned when the supplied owner_id does
	// not refer to a user with role end_user. The repository surfaces
	// this from the integrity check, not the API layer.
	ErrOwnerNotEndUser = errors.New("owner must be an end user")
)
