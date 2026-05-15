package group

import (
	"context"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// ListFilter narrows the group list. Search is a case-insensitive
// substring match on name. OrganizationIDs scopes results; an
// empty slice means "no restriction" — the platform-admin path —
// and a single-element slice is the common org-scoped case.
type ListFilter struct {
	OrganizationIDs []uuid.UUID
	Search          string
	PageSize        int
}

// MembersPage is a paginated slice of (device id, added metadata)
// pairs for a single group. The handler joins this with the
// `devices` cache to render the detail view.
type MembersPage struct {
	Items      []Membership
	NextCursor string
}

// Repository persists Groups and their many-to-many membership
// with Devices. The in-memory Fake mirrors the invariants the
// Postgres implementation enforces.
type Repository interface {
	// --- Groups ----------------------------------------------------------------

	GetGroup(ctx context.Context, id uuid.UUID) (Group, error)
	CreateGroup(ctx context.Context, g Group) (Group, error)
	UpdateGroup(ctx context.Context, g Group) (Group, error)
	// DeleteGroup removes the group; the join rows cascade away
	// via FK ON DELETE CASCADE. Returns ErrNotFound on a missing
	// id.
	DeleteGroup(ctx context.Context, id uuid.UUID) error
	// ListGroups returns Summary rows (group + device count)
	// scoped by the filter. Sorted by name ASC then id ASC.
	ListGroups(ctx context.Context, filter ListFilter) ([]Summary, error)

	// SetImage attaches an uploaded_image to the group; ClearImage
	// detaches it. Both bump updated_at.
	SetImage(ctx context.Context, id, imageID uuid.UUID) error
	ClearImage(ctx context.Context, id uuid.UUID) error

	// --- Membership ------------------------------------------------------------

	// AddMember inserts (group, device). Returns
	// ErrDeviceOrgMismatch when the device's organization_id does
	// not match the group's organization_id (or the device is
	// uncategorized). Returns ErrAlreadyMember on duplicate
	// inserts and ErrNotFound when either side's FK target is
	// missing.
	AddMember(ctx context.Context, groupID, deviceID uuid.UUID, addedBy *uuid.UUID) (Membership, error)

	// RemoveMember deletes the (group, device) row. Returns
	// ErrNotFound when the row is not present.
	RemoveMember(ctx context.Context, groupID, deviceID uuid.UUID) error

	// ListMembers paginates the devices in a group. The Membership
	// rows are decorated with added_at/added_by metadata; the
	// caller resolves device-side fields separately (matching the
	// listing pattern used by `channels`).
	ListMembers(ctx context.Context, groupID uuid.UUID, page pagination.PageRequest) (MembersPage, error)

	// ListGroupsForDevice returns every group the device is in,
	// across all organisations the device has ever been in.
	// Sorted by name ASC. Used by `/devices/{id}` and `/me/devices`
	// to surface group pills.
	ListGroupsForDevice(ctx context.Context, deviceID uuid.UUID) ([]Group, error)

	// ListGroupsForDevices is a batched variant of
	// ListGroupsForDevice; returns a map from device id → ordered
	// group list. Used by the device list endpoints so each row
	// can show its group pills without an N+1 round-trip.
	ListGroupsForDevices(ctx context.Context, deviceIDs []uuid.UUID) (map[uuid.UUID][]Group, error)

	// RemoveDeviceFromGroupsNotInOrg deletes the rows in
	// device_group_members where the device is now in a different
	// organisation than the group. newOrgID == nil means the
	// device is being uncategorized; every membership is wiped.
	// Returns the ids of the affected groups so the caller can
	// emit one audit event per row.
	RemoveDeviceFromGroupsNotInOrg(ctx context.Context, deviceID uuid.UUID, newOrgID *uuid.UUID) ([]uuid.UUID, error)
}
