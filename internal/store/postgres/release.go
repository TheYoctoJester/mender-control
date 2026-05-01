package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/release"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

type ReleaseRepository struct {
	pool *pgxpool.Pool
}

func NewReleaseRepository(pool *pgxpool.Pool) *ReleaseRepository {
	return &ReleaseRepository{pool: pool}
}

func (r *ReleaseRepository) q() *gen.Queries { return gen.New(r.pool) }

func (r *ReleaseRepository) Get(ctx context.Context, name string) (release.Release, error) {
	row, err := r.q().GetMenderRelease(ctx, name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return release.Release{}, release.ErrNotFound
		}
		return release.Release{}, fmt.Errorf("get mender release: %w", err)
	}
	return releaseFromRow(row)
}

func (r *ReleaseRepository) List(ctx context.Context, filter release.ListFilter) ([]release.Release, error) {
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}
	params := gen.ListMenderReleasesParams{
		PageSize: int32(pageSize), //nolint:gosec
	}
	if filter.Search != "" {
		s := filter.Search
		params.Search = &s
	}
	rows, err := r.q().ListMenderReleases(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list mender releases: %w", err)
	}
	out := make([]release.Release, 0, len(rows))
	for _, row := range rows {
		rel, convErr := releaseFromRow(row)
		if convErr != nil {
			return nil, convErr
		}
		out = append(out, rel)
	}
	return out, nil
}

func (r *ReleaseRepository) Upsert(ctx context.Context, rel release.Release) (release.Release, error) {
	if l := len(rel.Name); l == 0 || l > release.MaxNameLength {
		return release.Release{}, fmt.Errorf("release name length must be 1..%d (got %d)", release.MaxNameLength, l)
	}
	dt, err := json.Marshal(stringSliceOrEmpty(rel.DeviceTypes))
	if err != nil {
		return release.Release{}, fmt.Errorf("marshalling device_types: %w", err)
	}
	if rel.LastSyncedAt.IsZero() {
		rel.LastSyncedAt = time.Now().UTC()
	}
	row, err := r.q().UpsertMenderRelease(ctx, gen.UpsertMenderReleaseParams{
		Name:          rel.Name,
		DeviceTypes:   dt,
		ArtifactCount: int32(rel.ArtifactCount), //nolint:gosec
		ModifiedAt:    toTimestamptzPtr(rel.ModifiedAt),
		LastSyncedAt:  toTimestamptz(rel.LastSyncedAt),
	})
	if err != nil {
		return release.Release{}, fmt.Errorf("upsert mender release: %w", err)
	}
	return releaseFromRow(row)
}

func (r *ReleaseRepository) PruneStaleSince(ctx context.Context, syncStartedAt time.Time) (int64, error) {
	rows, err := r.q().PruneStaleMenderReleases(ctx, toTimestamptz(syncStartedAt))
	if err != nil {
		return 0, fmt.Errorf("prune stale mender releases: %w", err)
	}
	return rows, nil
}

func releaseFromRow(g gen.MenderRelease) (release.Release, error) {
	out := release.Release{
		Name:          g.Name,
		ArtifactCount: int(g.ArtifactCount),
		ModifiedAt:    fromTimestamptzPtr(g.ModifiedAt),
		LastSyncedAt:  g.LastSyncedAt.Time,
		CreatedAt:     g.CreatedAt.Time,
		UpdatedAt:     g.UpdatedAt.Time,
	}
	if len(g.DeviceTypes) > 0 {
		var types []string
		if err := json.Unmarshal(g.DeviceTypes, &types); err != nil {
			return release.Release{}, fmt.Errorf("unmarshal device_types: %w", err)
		}
		out.DeviceTypes = types
	}
	return out, nil
}
