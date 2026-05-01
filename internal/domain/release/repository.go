package release

import (
	"context"
	"time"
)

// ListFilter scopes ListMenderReleases. Search does a case-insensitive
// substring match on Release.Name.
type ListFilter struct {
	Search   string
	PageSize int
}

// Repository is the cache surface. Get/List are read paths the API
// serves; Upsert + PruneStaleSince are the worker's write paths.
type Repository interface {
	Get(ctx context.Context, name string) (Release, error)
	List(ctx context.Context, filter ListFilter) ([]Release, error)
	Upsert(ctx context.Context, r Release) (Release, error)
	PruneStaleSince(ctx context.Context, syncStartedAt time.Time) (int64, error)
}
