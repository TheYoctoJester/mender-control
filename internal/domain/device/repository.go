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
// nil means "either".
type ListFilter struct {
	Status     *Status
	DeviceType string
	Search     string
	HasOwner   *bool
	pagination.PageRequest
}

var (
	ErrNotFound      = errors.New("device not found")
	ErrAlreadyExists = errors.New("device already exists")
)
