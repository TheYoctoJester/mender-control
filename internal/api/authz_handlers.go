package api

import (
	"context"
	"errors"
	"net/http"
	"sort"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
)

// roleToDTO maps a domain role (with capabilities populated) to its
// wire form.
func roleToDTO(role authz.Role) dto.RoleResponse {
	caps := make([]string, 0, len(role.Capabilities))
	for _, c := range role.Capabilities {
		caps = append(caps, c.Key)
	}
	sort.Strings(caps)
	return dto.RoleResponse{
		ID:             role.ID,
		OrganizationID: role.OrgID,
		Key:            role.Key,
		Name:           role.Name,
		Description:    role.Description,
		IsDefault:      role.IsDefault,
		IsAdminGrant:   role.IsAdminGrant,
		Capabilities:   caps,
	}
}

// GET /api/v1/capabilities (any authenticated)
//
// The catalog is a static, platform-owned list; every authenticated
// user may read it (the role editor needs it). It carries no
// org-scoped data, so it is not capability-gated.
func (s *Server) handleListCapabilities(w http.ResponseWriter, r *http.Request) {
	caps, err := s.authz.ListCapabilities(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	resp := dto.ListCapabilitiesResponse{Items: make([]dto.CapabilityItem, 0, len(caps))}
	for _, c := range caps {
		resp.Items = append(resp.Items, dto.CapabilityItem{
			Key: c.Key, Resource: c.Resource, Action: c.Action, Description: c.Description,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/organizations/{id}/roles (role:read)
//
// Returns the platform default roles plus the org's own custom roles.
func (s *Server) handleListOrganizationRoles(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), orgID); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	roles, err := s.authz.ListRoles(r.Context(), orgID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	resp := dto.ListRolesResponse{Items: make([]dto.RoleResponse, 0, len(roles))}
	for _, role := range roles {
		resp.Items = append(resp.Items, roleToDTO(role))
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/v1/organizations/{id}/roles (role:manage)
func (s *Server) handleCreateOrganizationRole(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), orgID); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	var req dto.CreateRoleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	role, err := s.authz.CreateCustomRole(r.Context(), orgID, req.Key, req.Name, req.Description, req.Capabilities)
	if err != nil {
		writeAuthzError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgRoleCreate, orgID, role.Name, map[string]any{"role_id": role.ID.String()})
	writeJSON(w, http.StatusCreated, roleToDTO(role))
}

// PATCH /api/v1/organizations/{id}/roles/{role_id} (role:manage)
func (s *Server) handleUpdateOrganizationRole(w http.ResponseWriter, r *http.Request) {
	orgID, roleID, ok := s.resolveOrgRole(w, r)
	if !ok {
		return
	}
	var req dto.UpdateRoleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	role, err := s.authz.UpdateCustomRole(r.Context(), roleID, req.Name, req.Description, req.Capabilities)
	if err != nil {
		writeAuthzError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgRoleUpdate, orgID, role.Name, map[string]any{"role_id": role.ID.String()})
	writeJSON(w, http.StatusOK, roleToDTO(role))
}

// DELETE /api/v1/organizations/{id}/roles/{role_id} (role:manage)
func (s *Server) handleDeleteOrganizationRole(w http.ResponseWriter, r *http.Request) {
	orgID, roleID, ok := s.resolveOrgRole(w, r)
	if !ok {
		return
	}
	if err := s.authz.DeleteCustomRole(r.Context(), roleID); err != nil {
		writeAuthzError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgRoleDelete, orgID, "", map[string]any{"role_id": roleID.String()})
	w.WriteHeader(http.StatusNoContent)
}

// resolveOrgRole parses {id} and {role_id}, verifies the role belongs
// to that org (a custom role of another org, or a default role, is
// reported as not-found so one org can't reach into another's roles).
func (s *Server) resolveOrgRole(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return uuid.Nil, uuid.Nil, false
	}
	roleID, ok := userIDFromURL(r, "role_id")
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "role not found")
		return uuid.Nil, uuid.Nil, false
	}
	role, err := s.authz.GetRole(r.Context(), roleID)
	if err != nil {
		writeAuthzError(w, r, err)
		return uuid.Nil, uuid.Nil, false
	}
	if role.OrgID == nil || *role.OrgID != orgID {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "role not found")
		return uuid.Nil, uuid.Nil, false
	}
	return orgID, roleID, true
}

// GET /api/v1/me/access (any authenticated)
func (s *Server) handleGetMyAccess(w http.ResponseWriter, r *http.Request) {
	u, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	resp, err := s.buildAccessResponse(r.Context(), u.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/users/{id}/access (platform_admin)
func (s *Server) handleGetUserAccess(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromURL(r, "id")
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "user not found")
		return
	}
	if _, err := s.users.Get(r.Context(), userID); err != nil {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "user not found")
		return
	}
	resp, err := s.buildAccessResponse(r.Context(), userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// buildAccessResponse computes a user's direct role assignments and the
// effective capability set at every org those assignments reach.
func (s *Server) buildAccessResponse(ctx context.Context, userID uuid.UUID) (dto.AccessResponse, error) {
	assignments, err := s.authz.ListAssignmentsForUser(ctx, userID)
	if err != nil {
		return dto.AccessResponse{}, err
	}
	resp := dto.AccessResponse{
		Assignments:           make([]dto.AccessAssignmentItem, 0, len(assignments)),
		EffectiveCapabilities: map[string][]string{},
	}
	roleCache := map[uuid.UUID]authz.Role{}
	for _, a := range assignments {
		role, ok := roleCache[a.RoleID]
		if !ok {
			role, err = s.authz.GetRole(ctx, a.RoleID)
			if err != nil {
				if errors.Is(err, authz.ErrRoleNotFound) {
					continue
				}
				return dto.AccessResponse{}, err
			}
			roleCache[a.RoleID] = role
		}
		orgName := ""
		if o, oErr := s.organizations.GetOrganization(ctx, a.OrgID); oErr == nil {
			orgName = o.Name
		}
		resp.Assignments = append(resp.Assignments, dto.AccessAssignmentItem{
			OrganizationID:   a.OrgID,
			OrganizationName: orgName,
			RoleID:           role.ID,
			RoleKey:          role.Key,
			RoleName:         role.Name,
			GrantedAt:        a.GrantedAt,
		})
	}
	caps, err := s.effectiveCapabilitiesFor(ctx, userID)
	if err != nil {
		return dto.AccessResponse{}, err
	}
	resp.EffectiveCapabilities = caps
	return resp, nil
}

// adminOrgIDsFromAuthz returns the organizations a user effectively
// administers: those where their assignments (cascaded down the DAG)
// grant the member-management capability. Replaces the flat
// "orgs where role == admin" lookups.
func (s *Server) adminOrgIDsFromAuthz(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	caps, err := s.effectiveCapabilitiesFor(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0)
	for orgStr, keys := range caps {
		for _, k := range keys {
			if k == authz.CapMemberAdd {
				if id, perr := uuid.Parse(orgStr); perr == nil {
					out = append(out, id)
				}
				break
			}
		}
	}
	return out, nil
}

// effectiveCapabilitiesFor computes, for every org a user's assignments
// reach (the assignment org plus its descendants, since roles cascade
// down the DAG), the union of capability keys that apply there. This is
// the compact map the SPA gates its UI on; it is embedded in the auth
// responses so the shell renders correctly on first paint.
func (s *Server) effectiveCapabilitiesFor(ctx context.Context, userID uuid.UUID) (map[string][]string, error) {
	assignments, err := s.authz.ListAssignmentsForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	roleCache := map[uuid.UUID]authz.Role{}
	capsByOrg := map[uuid.UUID]map[string]struct{}{}
	for _, a := range assignments {
		role, ok := roleCache[a.RoleID]
		if !ok {
			role, err = s.authz.GetRole(ctx, a.RoleID)
			if err != nil {
				if errors.Is(err, authz.ErrRoleNotFound) {
					continue
				}
				return nil, err
			}
			roleCache[a.RoleID] = role
		}
		reach, dErr := s.authz.Descendants(ctx, a.OrgID)
		if dErr != nil {
			return nil, dErr
		}
		reach = append(reach, a.OrgID)
		for _, orgID := range reach {
			set := capsByOrg[orgID]
			if set == nil {
				set = map[string]struct{}{}
				capsByOrg[orgID] = set
			}
			for _, c := range role.Capabilities {
				set[c.Key] = struct{}{}
			}
		}
	}
	out := make(map[string][]string, len(capsByOrg))
	for orgID, set := range capsByOrg {
		keys := make([]string, 0, len(set))
		for k := range set {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out[orgID.String()] = keys
	}
	return out, nil
}
