package ownership

import (
	"context"

	"github.com/google/uuid"
)

// Repository is the persistence contract for ownerships. The domain
// invariants — at most one active ownership per device, FK integrity
// to devices and users — are enforced by the storage layer; the API
// layer asserts authorization and "owner must be end_user".
type Repository interface {
	// GetActive returns the active ownership for a device or
	// ErrNotFound. The Postgres impl uses the partial unique index
	// uq_ownerships_active_per_device.
	GetActive(ctx context.Context, deviceID uuid.UUID) (Ownership, error)

	// GetByID returns a single row by primary key, active or not.
	GetByID(ctx context.Context, id uuid.UUID) (Ownership, error)

	// Assign creates a new active ownership row using now() for
	// assigned_at. Returns ErrDeviceAlreadyOwned if the device is
	// already actively owned.
	Assign(ctx context.Context, deviceID, ownerID, assignedBy uuid.UUID, notes string) (Ownership, error)

	// Unassign sets unassigned_at/unassigned_by on the active row for
	// the given device. Returns ErrNotFound if there is no active
	// row.
	Unassign(ctx context.Context, deviceID, unassignedBy uuid.UUID) error

	// Reassign atomically unassigns the current active row (if any)
	// and inserts a new active one. No-op-but-success if newOwnerID
	// already owns the device.
	Reassign(ctx context.Context, deviceID, newOwnerID, by uuid.UUID, notes string) (Ownership, error)

	// HistoryByDevice returns all rows (active and inactive) ordered
	// by assigned_at DESC.
	HistoryByDevice(ctx context.Context, deviceID uuid.UUID) ([]Ownership, error)

	// ActiveDeviceIDsForOwner returns the device IDs currently owned
	// by the given user. Used by GET /me/devices to filter.
	ActiveDeviceIDsForOwner(ctx context.Context, ownerID uuid.UUID) ([]uuid.UUID, error)
}
