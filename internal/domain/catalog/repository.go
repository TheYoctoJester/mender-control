package catalog

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// ReleaseListFilter narrows the admin Release list. The end-user
// list (ListReleasesForEndUser) uses a dedicated path because its
// predicate joins through subscriptions, memberships, and the
// device-type compatibility check on ownerships.
type ReleaseListFilter struct {
	Search string
	pagination.PageRequest
}

// CatalogListFilter narrows the admin Catalog list.
type CatalogListFilter struct {
	Search   string
	PageSize int
}

// Repository persists every entity in this package. The split
// between Releases (the wrapped Mender releases) and Catalogs (the
// admin-curated collections that hold them) is reflected in the
// method namespacing below; both live in one Postgres-backed type so
// transactional operations across the join tables are easy to
// express.
type Repository interface {
	// --- Releases ---------------------------------------------------------
	GetRelease(ctx context.Context, id uuid.UUID) (Release, error)
	GetReleaseByName(ctx context.Context, name string) (Release, error)
	CreateRelease(ctx context.Context, r Release) (Release, error)
	UpdateRelease(ctx context.Context, r Release) (Release, error)
	DeleteRelease(ctx context.Context, id uuid.UUID) error
	ListReleases(ctx context.Context, filter ReleaseListFilter) (pagination.Page[Release], error)

	// ListReleasesForEndUser returns releases that the user can see
	// through any of their subscribed catalogs (visible=true) AND
	// that are compatible with at least one of their actively-owned
	// devices' device_type.
	ListReleasesForEndUser(ctx context.Context, ownerID uuid.UUID, filter ReleaseListFilter) (pagination.Page[Release], error)

	// IsReleaseVisibleToUser is the deployment-create scope check:
	// returns true iff there's any (catalog, subscription) pair that
	// connects the user to this release through a visible catalog.
	IsReleaseVisibleToUser(ctx context.Context, releaseID, userID uuid.UUID) (bool, error)

	// --- Catalogs ---------------------------------------------------------
	GetCatalog(ctx context.Context, id uuid.UUID) (Catalog, error)
	CreateCatalog(ctx context.Context, c Catalog) (Catalog, error)
	UpdateCatalog(ctx context.Context, c Catalog) (Catalog, error)
	DeleteCatalog(ctx context.Context, id uuid.UUID) error
	ListCatalogs(ctx context.Context, filter CatalogListFilter) ([]Catalog, error)

	// --- Memberships ------------------------------------------------------
	AddMembership(ctx context.Context, catalogID, releaseID uuid.UUID, addedBy *uuid.UUID) error
	RemoveMembership(ctx context.Context, catalogID, releaseID uuid.UUID) error
	ListMembers(ctx context.Context, catalogID uuid.UUID) ([]Release, error)
	ListCatalogsForRelease(ctx context.Context, releaseID uuid.UUID) ([]Catalog, error)

	// --- Subscriptions ----------------------------------------------------
	AddSubscriber(ctx context.Context, catalogID, userID uuid.UUID, subscribedBy *uuid.UUID) error
	RemoveSubscriber(ctx context.Context, catalogID, userID uuid.UUID) error
	ListSubscribers(ctx context.Context, catalogID uuid.UUID) ([]Subscriber, error)
	ListCatalogsForUser(ctx context.Context, userID uuid.UUID) ([]Catalog, error)
}

// Subscriber is the lightweight user shape returned by the catalog
// detail "who's subscribed" view. We don't need the full user
// record (no password hashes, etc.) — email + display name is enough.
type Subscriber struct {
	UserID       uuid.UUID
	Email        string
	DisplayName  string
	Role         string
	SubscribedAt time.Time
}
