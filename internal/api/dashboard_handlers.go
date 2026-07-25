package api

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// capScopeOrgIDs returns the org ids the caller can exercise the given
// capability in. Platform admins get every org; everyone else gets the
// capability-filtered visible-org set. Used to scope dashboard
// aggregates per-capability.
func (s *Server) capScopeOrgIDs(r *http.Request, actor user.User, capKey string) ([]uuid.UUID, error) {
	if actor.Role == user.RolePlatformAdmin {
		all, err := s.organizations.ListOrganizations(r.Context(), organization.ListFilter{PageSize: 1000})
		if err != nil {
			return nil, err
		}
		out := make([]uuid.UUID, 0, len(all))
		for _, o := range all {
			out = append(out, o.ID)
		}
		return out, nil
	}
	return s.authz.VisibleOrgIDsForCapability(r.Context(), actor.ID, capKey)
}

// containsUUID reports whether id is present in ids. Small linear
// scan — the org-scope slices it runs over are member-count sized.
func containsUUID(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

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

	// Device counts scope to the orgs where the caller can read
	// devices (not just orgs they admin), so operators/viewers get a
	// fleet picture for their orgs. Pending claims scope to the orgs
	// they can actually review.
	deviceOrgs, err := s.capScopeOrgIDs(r, actor, authz.CapDeviceRead)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	claimOrgs, err := s.capScopeOrgIDs(r, actor, authz.CapClaimReview)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	// Optional single-org narrowing (the SPA's org switcher). Unlike the
	// devices list, the dashboard does NOT 403 when the selected org is
	// outside the caller's device:read scope: an auditor viewing an
	// audit-only org should still get a dashboard that loads (with an
	// empty fleet) rather than a hard error, while their capability
	// views (e.g. Audit) remain available. The snapshot and claims badge
	// narrow to the selected org only where the caller actually holds the
	// relevant capability there.
	if v := r.URL.Query().Get("organization_id"); v != "" {
		orgID, perr := uuid.Parse(v)
		if perr != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "organization_id: must be a UUID")
			return
		}
		if actor.Role == user.RolePlatformAdmin || containsUUID(deviceOrgs, orgID) {
			deviceOrgs = []uuid.UUID{orgID}
		} else {
			// No device:read in the selected org → empty fleet snapshot.
			deviceOrgs = nil
		}
		// The claims badge follows only if the caller can actually
		// review claims in the selected org; otherwise it contributes
		// nothing rather than silently widening scope.
		if containsUUID(claimOrgs, orgID) {
			claimOrgs = []uuid.UUID{orgID}
		} else {
			claimOrgs = nil
		}
	}

	snap, err := s.overview.SnapshotForOrgs(r.Context(), deviceOrgs)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	claimsCount, err := s.claims.CountPendingForOrgs(r.Context(), claimOrgs)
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
		AdminOrgCount:      len(deviceOrgs),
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
