package api

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// recentDeploymentsLimit is the number of "your recent deployments"
// rows surfaced on each role-scoped dashboard. Small enough to fit
// in a card without scroll; large enough that a single in-flight
// deployment doesn't crowd out the rest of the activity.
const recentDeploymentsLimit = 5

// GET /api/v1/org-overview (any authenticated user; data scoped to
// caller's admin orgs).
//
// Returns the aggregate device-by-status + device-by-type across
// the orgs the caller admins, plus a pending-claims badge for those
// same orgs and the caller's recently-initiated deployments. A
// regular user with no admin memberships gets an empty-but-200
// payload — same shape, zero counts — which the SPA reads as "no
// org admin scope, render the empty state".
//
// admin_org_count is surfaced so the SPA can distinguish "you have
// no admin scope" (count = 0) from "you have scope but no devices
// yet" (count > 0 and devices.total = 0).
func (s *Server) handleGetOrgOverview(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}

	orgIDs, err := s.adminOrgIDsForCaller(r, actor)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	snap, err := s.overview.SnapshotForOrgs(r.Context(), orgIDs)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	claimsCount, err := s.claims.CountPendingForOrgs(r.Context(), orgIDs)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	recent, err := s.recentDeploymentsForActor(r, actor.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	resp := dto.OrgOverviewResponse{
		Devices: dto.OverviewDeviceCounts{
			Total:         snap.Devices.Total,
			Accepted:      snap.Devices.Accepted,
			Pending:       snap.Devices.Pending,
			Rejected:      snap.Devices.Rejected,
			Preauthorized: snap.Devices.Preauthorized,
			Noauth:        snap.Devices.Noauth,
		},
		DeviceTypes:        make([]dto.OverviewDeviceTypeCount, 0, len(snap.DeviceTypes)),
		PendingClaimsCount: claimsCount,
		RecentDeployments:  recent,
		AdminOrgCount:      len(orgIDs),
		GeneratedAt:        snap.GeneratedAt,
	}
	for _, t := range snap.DeviceTypes {
		resp.DeviceTypes = append(resp.DeviceTypes, dto.OverviewDeviceTypeCount{
			DeviceType: t.DeviceType,
			Count:      t.Count,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/me/overview (any authenticated user; data scoped to
// caller's actively-owned devices and caller-submitted claims).
func (s *Server) handleGetMyOverview(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}

	snap, err := s.overview.SnapshotForOwner(r.Context(), actor.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	// Pending claims the caller themselves submitted (claimant scope).
	// ListForUser(_, _, includeResolved=false) returns just the pending
	// rows.
	myClaims, err := s.claims.ListForUser(r.Context(), actor.ID, false)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	recent, err := s.recentDeploymentsForActor(r, actor.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	resp := dto.MyOverviewResponse{
		Devices: dto.OverviewDeviceCounts{
			Total:         snap.Devices.Total,
			Accepted:      snap.Devices.Accepted,
			Pending:       snap.Devices.Pending,
			Rejected:      snap.Devices.Rejected,
			Preauthorized: snap.Devices.Preauthorized,
			Noauth:        snap.Devices.Noauth,
		},
		PendingClaimsCount: len(myClaims),
		RecentDeployments:  recent,
		GeneratedAt:        snap.GeneratedAt,
	}
	writeJSON(w, http.StatusOK, resp)
}

// recentDeploymentsForActor returns the actor's last-initiated
// deployments (up to recentDeploymentsLimit). Shared between the
// org-admin and regular-user dashboards. "Recent deployments to
// my org's devices" would be a different and considerably more
// expensive query (no GIN on target_device_ids today); the
// pragmatic v1 choice is "deployments I started", which is honest
// and well-understood by both audiences.
func (s *Server) recentDeploymentsForActor(r *http.Request, actorID uuid.UUID) ([]dto.DeploymentItem, error) {
	page, err := s.deployments.ListForUser(r.Context(), actorID, deployment.ListFilter{
		PageRequest: pagination.PageRequest{PageSize: recentDeploymentsLimit},
	})
	if err != nil {
		return nil, err
	}
	return deploymentsToItems(page.Items), nil
}
