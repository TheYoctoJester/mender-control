package device

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Repository abstracts the persistent device cache. The Postgres
// implementation lives in internal/store/postgres; the device-sync worker
// (slice 4.2) calls Upsert/UpsertBatch/Delete to keep the cache fresh.
type Repository interface {
	Get(ctx context.Context, id uuid.UUID) (Device, error)
	// GetByClaimKey is the by-key lookup that powers the slice-12.5
	// claim flow: an end user types a short key and the handler
	// resolves it to the (one) device that holds it. Returns
	// ErrNotFound on miss; callers map that to a 404 so existence
	// of valid keys is not disclosed.
	GetByClaimKey(ctx context.Context, key string) (Device, error)
	// RegenerateClaimKey replaces the device's claim_key with a new
	// value (caller-chosen so the handler can audit + return the
	// freshly generated string). Returns the persisted value.
	RegenerateClaimKey(ctx context.Context, deviceID uuid.UUID, newKey string) (string, error)
	List(ctx context.Context, filter ListFilter) (pagination.Page[Device], error)
	// ListMine is the /me/devices feed: devices the user actively
	// owns, OR unassigned devices in any organization the user is
	// a member of. memberOrgIDs may be empty for a user with no
	// memberships, in which case the result is the user's owned
	// devices alone (or empty if they own none).
	ListMine(ctx context.Context, userID uuid.UUID, memberOrgIDs []uuid.UUID, filter ListFilter) (pagination.Page[Device], error)
	Upsert(ctx context.Context, d Device) error
	Delete(ctx context.Context, id uuid.UUID) error
	// ListDeviceTypes returns the distinct, sorted device_type
	// strings observed on cached devices, optionally scoped to the
	// given organizations. Empty / null types are filtered out.
	// Powers the listing-create UI's "device types in your fleet"
	// suggestion chips.
	ListDeviceTypes(ctx context.Context, orgIDs []uuid.UUID) ([]string, error)
}

// ListFilter is the query shape for the admin and end-user device lists.
// HasOwner is set to true for "only owned" or false for "only unassigned";
// nil means "either". OwnerID restricts to devices owned by a specific
// user — used by GET /me/devices, where the handler sets it to the
// caller's user ID; the repository never assumes a particular value.
//
// OrganizationIDs is the slice-11 scoping knob: an org admin
// querying /devices gets it set to the orgs they admin so the
// response is naturally filtered. nil/empty means "no scope" (the
// platform-admin case).
type ListFilter struct {
	Status          *Status
	DeviceType      string
	Search          string
	HasOwner        *bool
	OwnerID         *uuid.UUID
	OrganizationIDs []uuid.UUID
	pagination.PageRequest
}

var (
	ErrNotFound      = errors.New("device not found")
	ErrAlreadyExists = errors.New("device already exists")
)
