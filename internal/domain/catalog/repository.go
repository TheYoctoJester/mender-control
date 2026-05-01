package catalog

import (
	"context"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// ListFilter narrows the admin list. End-user filtering uses a
// dedicated repository call (ListForEndUser) because its predicate
// — "compatible with at least one owned device" — needs the join
// against ownerships and devices.
type ListFilter struct {
	Channel *Channel
	Visible *bool
	Search  string
	pagination.PageRequest
}

// Repository persists CatalogEntry. Storage layer enforces:
//   - uniqueness of mender_release_name (mapped to ErrAlreadyExists)
//   - the channel CHECK constraint
//   - the published_at/_by consistency CHECK
type Repository interface {
	Get(ctx context.Context, id uuid.UUID) (CatalogEntry, error)
	GetByReleaseName(ctx context.Context, name string) (CatalogEntry, error)
	Create(ctx context.Context, e CatalogEntry) (CatalogEntry, error)
	Update(ctx context.Context, e CatalogEntry) (CatalogEntry, error)
	Delete(ctx context.Context, id uuid.UUID) error

	List(ctx context.Context, filter ListFilter) (pagination.Page[CatalogEntry], error)

	// ListForEndUser returns entries that are visible AND
	// published AND match at least one of the caller's owned
	// devices' device_type. The "internal" channel is always
	// excluded.
	ListForEndUser(ctx context.Context, ownerID uuid.UUID, filter ListFilter) (pagination.Page[CatalogEntry], error)
}
