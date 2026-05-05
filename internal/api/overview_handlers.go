package api

import (
	"net/http"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
)

// GET /api/v1/admin/overview (admin)
//
// Aggregator endpoint backing the admin landing page. Returns
// device counts by status, deployment counts by status,
// channel/listing/subscriber totals, and Mender PAT health.
// Sub-millisecond SQL on any v1-sized fleet; cheap enough that
// we don't memoise.
func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	snap, err := s.overview.Snapshot(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}

	out := dto.AdminOverviewResponse{
		Devices: dto.OverviewDeviceCounts{
			Total:         snap.Devices.Total,
			Accepted:      snap.Devices.Accepted,
			Pending:       snap.Devices.Pending,
			Rejected:      snap.Devices.Rejected,
			Preauthorized: snap.Devices.Preauthorized,
			Noauth:        snap.Devices.Noauth,
		},
		Deployments: dto.OverviewDeploymentCounts{
			Total:          snap.Deployments.Total,
			Pending:        snap.Deployments.Pending,
			InProgress:     snap.Deployments.InProgress,
			Finished:       snap.Deployments.Finished,
			Failed:         snap.Deployments.Failed,
			PartialFailure: snap.Deployments.PartialFailure,
			Aborted:        snap.Deployments.Aborted,
			ActiveInFlight: snap.Deployments.Pending + snap.Deployments.InProgress,
		},
		Channels: dto.OverviewChannelCounts{
			Channels:        snap.Channels.Channels,
			VisibleChannels: snap.Channels.VisibleChannels,
			Listings:        snap.Channels.Listings,
			SubscribedUsers: snap.Channels.SubscribedUsers,
		},
		Mender: dto.OverviewMenderHealth{
			ServerURL:                 cfg.MenderServerURL,
			PATState:                  string(cfg.MenderPATState),
			PATExpiresAt:              cfg.MenderPATExpiresAt,
			PATLastVerifiedAt:         cfg.MenderPATLastVerifiedAt,
			DaysToExpiry:              daysUntil(cfg.MenderPATExpiresAt),
			DeviceSyncIntervalSeconds: cfg.DeviceSyncIntervalSeconds,
		},
		GeneratedAt: snap.GeneratedAt,
	}
	writeJSON(w, http.StatusOK, out)
}

func daysUntil(t *time.Time) *int {
	if t == nil {
		return nil
	}
	d := int(time.Until(*t).Hours() / 24)
	return &d
}
