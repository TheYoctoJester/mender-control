package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/overview"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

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
