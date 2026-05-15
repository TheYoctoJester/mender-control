package api

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// GET /api/v1/me/inbox?summary=true|false
//
// Returns the caller's pending-actions queue. Today the only
// entry type is "device_claim" (slice 12); the response shape
// uses a typed envelope so future entry types (PAT expiring,
// deployment failed, etc.) can land beside it without redesign.
//
// Visibility rules:
//   - Platform admins see pending claims across every organization.
//   - Org admins (regular users with admin membership) see pending
//     claims for the orgs they admin only.
//   - Anyone else (regular member, no admin memberships) gets an
//     empty list. Surfacing 200-with-empty rather than 403 keeps
//     the SPA's polling logic uniform — the badge counter just
//     reads zero.
//
// summary=true returns just the counter without the items list,
// so the AppShell sidebar badge can poll cheaply.
func (s *Server) handleListMyInbox(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}

	adminOrgIDs, err := s.adminOrgIDsForCaller(r, actor)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	summaryOnly := r.URL.Query().Get("summary") == "true"

	count, err := s.claims.CountPendingForOrgs(r.Context(), adminOrgIDs)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	resp := dto.InboxResponse{
		PendingClaimsCount: count,
		Items:              []dto.InboxItem{},
	}
	if summaryOnly {
		writeJSON(w, http.StatusOK, resp)
		return
	}

	if count > 0 {
		details, err := s.claims.ListPendingForOrgs(r.Context(), adminOrgIDs)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		for _, d := range details {
			row := claimResponse(d.Claim, d)
			resp.Items = append(resp.Items, dto.InboxItem{
				Type:  "device_claim",
				Claim: &row,
			})
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

// adminOrgIDsForCaller returns the orgs the caller has admin
// rights in. Platform admins implicitly admin every org → return
// every org id. Regular users → only their RoleAdmin memberships.
// Empty result means "you have no admin scope; the inbox is
// empty for you".
func (s *Server) adminOrgIDsForCaller(r *http.Request, actor user.User) ([]uuid.UUID, error) {
	if actor.Role == user.RolePlatformAdmin {
		// Platform admins see all orgs. The cheapest way to get
		// the full org-id list is the existing ListOrganizations
		// query.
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
	memberships, err := s.organizations.ListMembershipsForUser(r.Context(), actor.ID)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(memberships))
	for _, m := range memberships {
		if m.Role == organization.RoleAdmin {
			out = append(out, m.OrganizationID)
		}
	}
	return out, nil
}
