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
	// GetByClaimKey is the by-key lookup that powers the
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
	// ListMine is the /me/devices feed: strictly devices the user
	// actively owns. Org-peer visibility (introduced by slice 11
	// and removed alongside the by-key claim rework) is gone —
	// discovering an unowned device is now a possession-of-key
	// act via POST /api/v1/me/claims/by-key.
	ListMine(ctx context.Context, userID uuid.UUID, filter ListFilter) (pagination.Page[Device], error)
	Upsert(ctx context.Context, d Device) error
	// SetOrganization places (or unplaces, with orgID == nil) a
	// device. Used by the admin PATCH /devices/{id}/organization
	// path and by the claim-accept auto-place transaction. Distinct
	// from Upsert because the worker re-sync path must not overwrite
	// admin placements; Upsert deliberately leaves organization_id
	// alone on ON CONFLICT, so a dedicated method is the only way
	// to set it.
	SetOrganization(ctx context.Context, id uuid.UUID, orgID *uuid.UUID) error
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
	// GroupIDs restricts results to devices that are members of at
	// least one of the supplied groups. Empty/nil means "no group
	// restriction". A non-empty value composes with the other
	// filter knobs (status, owner, etc.) by intersection.
	GroupIDs []uuid.UUID
	pagination.PageRequest
}

var (
	ErrNotFound      = errors.New("device not found")
	ErrAlreadyExists = errors.New("device already exists")
)
