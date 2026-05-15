package mender

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
)

// SyncResult summarises what a Sync run did. Counts are cumulative across
// all pages.
type SyncResult struct {
	DevicesFetched  int
	DevicesUpserted int
	Pages           int
}

// SyncDevices pulls every page of /inventory/devices from Mender Server
// and upserts the cache. PageSize is bounded by Mender Server (typically
// 500); the function loops until a page returns fewer than perPage rows
// or an error occurs. Errors are wrapped with the page number so the
// operator can identify which page failed.
//
// This is the slice 4.2 entry point; slice 4.3 wraps it in a recurring
// River job.
func SyncDevices(ctx context.Context, c *Client, repo device.Repository, perPage int) (SyncResult, error) {
	if perPage <= 0 {
		perPage = 100
	}
	logger := slog.Default().With("component", "mender", "op", "sync_devices")

	res := SyncResult{}
	for page := 1; ; page++ {
		batch, err := c.ListInventoryDevices(ctx, page, perPage)
		if err != nil {
			return res, fmt.Errorf("page %d: %w", page, err)
		}
		res.Pages = page
		res.DevicesFetched += len(batch)

		for _, raw := range batch {
			d := raw.ToDomain()
			if upErr := repo.Upsert(ctx, d); upErr != nil {
				return res, fmt.Errorf("page %d device %s: %w", page, d.ID, upErr)
			}
			res.DevicesUpserted++
		}

		logger.DebugContext(ctx, "inventory page synced",
			"page", page,
			"count", len(batch),
			"total_so_far", res.DevicesFetched,
		)

		if len(batch) < perPage {
			break
		}
		if err := ctx.Err(); err != nil {
			return res, fmt.Errorf("context cancelled: %w", err)
		}
	}
	return res, nil
}

// IsAuthCategory reports whether err's category indicates a PAT problem.
// Higher layers use this to decide whether to mark the PAT as invalid in
// system_config and surface an alert.
func IsAuthCategory(err error) bool {
	var me *Error
	if !errors.As(err, &me) {
		return false
	}
	return me.Cat == CategoryAuthInvalid || me.Cat == CategoryAuthForbidden
}
