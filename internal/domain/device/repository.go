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
	List(ctx context.Context, filter ListFilter) (pagination.Page[Device], error)
	Upsert(ctx context.Context, d Device) error
	Delete(ctx context.Context, id uuid.UUID) error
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
