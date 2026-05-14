package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/overview"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// deviceTypesTopN caps the per-org device-type breakdown returned
// to the dashboard. The card has limited vertical real estate and
// the long tail isn't useful for at-a-glance fleet shape; everything
// beyond the top is collapsed into "other" on the SPA side.
const deviceTypesTopN = 8

type OverviewRepository struct {
	pool *pgxpool.Pool
}

func NewOverviewRepository(pool *pgxpool.Pool) *OverviewRepository {
	return &OverviewRepository{pool: pool}
}

func (r *OverviewRepository) q() *gen.Queries { return gen.New(r.pool) }

// Snapshot pulls all four aggregators in parallel? No — three
// sub-millisecond SELECTs in series is well under any latency
// budget the admin landing page needs. Sequential keeps the code
// simple.
func (r *OverviewRepository) Snapshot(ctx context.Context) (overview.Snapshot, error) {
	devs, err := r.q().OverviewDeviceCounts(ctx)
	if err != nil {
		return overview.Snapshot{}, fmt.Errorf("overview device counts: %w", err)
	}
	deps, err := r.q().OverviewDeploymentCounts(ctx)
	if err != nil {
		return overview.Snapshot{}, fmt.Errorf("overview deployment counts: %w", err)
	}
	chs, err := r.q().OverviewChannelCounts(ctx)
	if err != nil {
		return overview.Snapshot{}, fmt.Errorf("overview channel counts: %w", err)
	}

	return overview.Snapshot{
		Devices: overview.DeviceCounts{
			Total:         int(devs.Total),
			Accepted:      int(devs.Accepted),
			Pending:       int(devs.Pending),
			Rejected:      int(devs.Rejected),
			Preauthorized: int(devs.Preauthorized),
			Noauth:        int(devs.Noauth),
		},
		Deployments: overview.DeploymentCounts{
			Total:          int(deps.Total),
			Pending:        int(deps.Pending),
			InProgress:     int(deps.InProgress),
			Finished:       int(deps.Finished),
			Failed:         int(deps.Failed),
			PartialFailure: int(deps.PartialFailure),
			Aborted:        int(deps.Aborted),
		},
		Channels: overview.ChannelCounts{
			Channels:        int(chs.TotalChannels),
			VisibleChannels: int(chs.VisibleChannels),
			Listings:        int(chs.TotalListings),
			SubscribedUsers: int(chs.SubscribedUsers),
		},
		GeneratedAt: time.Now().UTC(),
	}, nil
}

func (r *OverviewRepository) SnapshotForOrgs(ctx context.Context, orgIDs []uuid.UUID) (overview.OrgSnapshot, error) {
	// Empty admin-org set: short-circuit to all-zeros. Avoids issuing
	// a query that would round-trip to Postgres just to return zero
	// (and avoids passing an empty array param across the wire).
	if len(orgIDs) == 0 {
		return overview.OrgSnapshot{
			DeviceTypes: []overview.TypeCount{},
			GeneratedAt: time.Now().UTC(),
		}, nil
	}
	devs, err := r.q().OverviewDeviceCountsForOrgs(ctx, orgIDs)
	if err != nil {
		return overview.OrgSnapshot{}, fmt.Errorf("overview device counts for orgs: %w", err)
	}
	types, err := r.q().OverviewDeviceTypesForOrgs(ctx, gen.OverviewDeviceTypesForOrgsParams{
		OrgIds: orgIDs,
		Top:    deviceTypesTopN,
	})
	if err != nil {
		return overview.OrgSnapshot{}, fmt.Errorf("overview device types for orgs: %w", err)
	}
	out := overview.OrgSnapshot{
		Devices: overview.DeviceCounts{
			Total:         int(devs.Total),
			Accepted:      int(devs.Accepted),
			Pending:       int(devs.Pending),
			Rejected:      int(devs.Rejected),
			Preauthorized: int(devs.Preauthorized),
			Noauth:        int(devs.Noauth),
		},
		DeviceTypes: make([]overview.TypeCount, 0, len(types)),
		GeneratedAt: time.Now().UTC(),
	}
	for _, t := range types {
		out.DeviceTypes = append(out.DeviceTypes, overview.TypeCount{
			DeviceType: t.DeviceType,
			Count:      int(t.Count),
		})
	}
	return out, nil
}

func (r *OverviewRepository) SnapshotForOwner(ctx context.Context, userID uuid.UUID) (overview.OwnerSnapshot, error) {
	devs, err := r.q().OverviewDeviceCountsForOwner(ctx, userID)
	if err != nil {
		return overview.OwnerSnapshot{}, fmt.Errorf("overview device counts for owner: %w", err)
	}
	return overview.OwnerSnapshot{
		Devices: overview.DeviceCounts{
			Total:         int(devs.Total),
			Accepted:      int(devs.Accepted),
			Pending:       int(devs.Pending),
			Rejected:      int(devs.Rejected),
			Preauthorized: int(devs.Preauthorized),
			Noauth:        int(devs.Noauth),
		},
		GeneratedAt: time.Now().UTC(),
	}, nil
}
