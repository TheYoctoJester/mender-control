package mender

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/domain/release"
)

// ReleaseSyncResult summarises a SyncReleases run. Pruned counts rows
// whose last_synced_at predated this run's start (releases deleted on
// the Mender side since the previous sync).
type ReleaseSyncResult struct {
	Pages    int
	Fetched  int
	Upserted int
	Pruned   int64
}

// SyncReleases pulls every page of /deployments/releases from Mender
// Server and upserts each into the local cache. After the last page,
// rows whose last_synced_at is older than the run's start timestamp
// are pruned — that's the only way to drop releases deleted upstream
// because the API doesn't surface a delete event.
//
// Mirrors the SyncDevices contract from sync.go.
func SyncReleases(ctx context.Context, c *Client, repo release.Repository, perPage int) (ReleaseSyncResult, error) {
	if perPage <= 0 {
		perPage = 100
	}
	logger := slog.Default().With("component", "mender", "op", "sync_releases")

	res := ReleaseSyncResult{}
	syncStart := time.Now().UTC()

	for page := 1; ; page++ {
		batch, err := c.ListReleases(ctx, page, perPage)
		if err != nil {
			return res, fmt.Errorf("page %d: %w", page, err)
		}
		res.Pages = page
		res.Fetched += len(batch)

		for _, raw := range batch {
			rel := release.Release{
				Name:          raw.Name,
				DeviceTypes:   raw.AggregatedDeviceTypes(),
				ArtifactCount: len(raw.Artifacts),
				LastSyncedAt:  syncStart,
			}
			if !raw.Modified.IsZero() {
				m := raw.Modified.UTC()
				rel.ModifiedAt = &m
			}
			if _, upErr := repo.Upsert(ctx, rel); upErr != nil {
				return res, fmt.Errorf("page %d release %q: %w", page, rel.Name, upErr)
			}
			res.Upserted++
		}

		logger.DebugContext(ctx, "releases page synced",
			"page", page,
			"count", len(batch),
			"total_so_far", res.Fetched,
		)

		if len(batch) < perPage {
			break
		}
		if err := ctx.Err(); err != nil {
			return res, fmt.Errorf("context cancelled: %w", err)
		}
	}

	pruned, err := repo.PruneStaleSince(ctx, syncStart)
	if err != nil {
		return res, fmt.Errorf("prune stale: %w", err)
	}
	res.Pruned = pruned
	return res, nil
}
