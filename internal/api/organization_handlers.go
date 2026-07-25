package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// --- Helpers ---------------------------------------------------------------

// orgIDFromURL extracts the {id} (or {org_id}) chi parameter as a
// uuid. Used by both handlers and the OrgAdminOnly middleware.
func orgIDFromURL(r *http.Request) (uuid.UUID, bool) {
	for _, key := range []string{"id", "org_id", "organization_id"} {
		raw := chi.URLParam(r, key)
		if raw == "" {
			continue
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			return uuid.Nil, false
		}
		return id, true
	}
	return uuid.Nil, false
}

func userIDFromURL(r *http.Request, key string) (uuid.UUID, bool) {
	raw := chi.URLParam(r, key)
	if raw == "" {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, false
	}
	return id, true
}

func organizationResponse(o organization.Organization) dto.OrganizationResponse {
	return dto.OrganizationResponse{
		ID:          o.ID,
		Name:        o.Name,
		Description: o.Description,
		CreatedAt:   o.CreatedAt,
		UpdatedAt:   o.UpdatedAt,
		ImageURL:    ImageURLFor(o.ImageID),
	}
}

// --- /api/v1/organizations -------------------------------------------------

// POST /api/v1/organizations (platform_admin)
func (s *Server) handleCreateOrganization(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateOrganizationRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	created, err := s.organizations.CreateOrganization(r.Context(), organization.Organization{
		Name:        strings.TrimSpace(req.Name),
		Description: req.Description,
	})
	if err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgCreate, created.ID, created.Name, nil)

	// Optionally seed an initial Owner so the org starts with an
	// effective admin. A platform-created org otherwise has none until
	// one is assigned from its detail page (platform admins manage it
	// in the meantime and can always recover it).
	if req.OwnerUserID != nil {
		owner, uErr := s.users.Get(r.Context(), *req.OwnerUserID)
		if uErr != nil {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"owner_user_id: user not found")
			return
		}
		if owner.Status != user.StatusActive {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"owner_user_id: user is disabled")
			return
		}
		if err := s.authz.SetMemberRole(r.Context(), owner.ID, created.ID, authz.RoleOwnerID, actorIDPtr(r.Context())); err != nil {
			WriteError(w, r, err)
			return
		}
		s.recordOrganizationEvent(r, audit.ActionOrgMemberAdd, created.ID, "", map[string]any{
			"user_id": owner.ID.String(),
			"role":    "Owner",
		})
	}
	writeJSON(w, http.StatusCreated, organizationResponse(created))
}

// GET /api/v1/organizations (platform_admin)
func (s *Server) handleListOrganizations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := organization.ListFilter{
		Search:   strings.TrimSpace(q.Get("q")),
		PageSize: 100,
	}
	out, err := s.organizations.ListOrganizations(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	resp := dto.ListOrganizationsResponse{Items: make([]dto.OrganizationResponse, 0, len(out))}
	for _, o := range out {
		resp.Items = append(resp.Items, organizationResponse(o))
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/organizations/{id} (platform_admin OR org member)
func (s *Server) handleGetOrganization(w http.ResponseWriter, r *http.Request) {
	id, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	o, err := s.organizations.GetOrganization(r.Context(), id)
	if err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, organizationResponse(o))
}

// PATCH /api/v1/organizations/{id} (platform_admin OR org admin)
func (s *Server) handleUpdateOrganization(w http.ResponseWriter, r *http.Request) {
	id, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	var req dto.UpdateOrganizationRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	current, err := s.organizations.GetOrganization(r.Context(), id)
	if err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	if req.Name != nil {
		current.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		current.Description = *req.Description
	}
	updated, err := s.organizations.UpdateOrganization(r.Context(), current)
	if err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgUpdate, updated.ID, updated.Name, nil)
	writeJSON(w, http.StatusOK, organizationResponse(updated))
}

// DELETE /api/v1/organizations/{id} (platform_admin)
func (s *Server) handleDeleteOrganization(w http.ResponseWriter, r *http.Request) {
	id, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	prev, err := s.organizations.GetOrganization(r.Context(), id)
	if err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	if err := s.organizations.DeleteOrganization(r.Context(), id); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgDelete, prev.ID, prev.Name, nil)
	w.WriteHeader(http.StatusNoContent)
}

// --- /api/v1/organizations/{id}/members ------------------------------------

// GET /api/v1/organizations/{id}/members (platform_admin OR org member)
func (s *Server) handleListOrganizationMembers(w http.ResponseWriter, r *http.Request) {
	id, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), id); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	assignments, err := s.authz.ListAssignmentsForOrg(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	roleCache := map[uuid.UUID]authz.Role{}
	out := make([]dto.OrganizationMemberResponse, 0, len(assignments))
	for _, a := range assignments {
		role, ok := roleCache[a.RoleID]
		if !ok {
			role, err = s.authz.GetRole(r.Context(), a.RoleID)
			if err != nil {
				continue
			}
			roleCache[a.RoleID] = role
		}
		u, uErr := s.users.Get(r.Context(), a.UserID)
		if uErr != nil {
			continue
		}
		out = append(out, dto.OrganizationMemberResponse{
			UserID:         a.UserID,
			OrganizationID: a.OrgID,
			Email:          u.Email,
			DisplayName:    u.DisplayName,
			GlobalRole:     string(u.Role),
			RoleID:         role.ID,
			RoleKey:        role.Key,
			RoleName:       role.Name,
			Role:           role.Key,
			JoinedAt:       a.GrantedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /api/v1/organizations/{id}/members (platform_admin OR org admin)
func (s *Server) handleAddOrganizationMember(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	var req dto.AddOrganizationMemberRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	// Make sure the user exists; the FK would catch this anyway,
	// but the dedicated 404 keeps the SPA error UX clean.
	if _, err := s.users.Get(r.Context(), req.UserID); err != nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"user_id: not a known user")
		return
	}
	if err := s.authz.SetMemberRole(r.Context(), req.UserID, orgID, req.RoleID, actorIDPtr(r.Context())); err != nil {
		writeMemberRoleError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgMemberAdd, orgID, "", map[string]any{
		"user_id": req.UserID.String(),
		"role_id": req.RoleID.String(),
	})
	w.WriteHeader(http.StatusNoContent)
}

// writeMemberRoleError maps the errors from a member role assignment.
// An unknown role_id is a client validation problem (422), not a 404.
func writeMemberRoleError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, authz.ErrRoleNotFound) {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity, "role_id: unknown role")
		return
	}
	writeAuthzError(w, r, err)
}

// PATCH /api/v1/organizations/{id}/members/{user_id} (platform_admin OR org admin)
func (s *Server) handleUpdateOrganizationMember(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	userID, ok := userIDFromURL(r, "user_id")
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "membership not found")
		return
	}
	var req dto.UpdateOrganizationMemberRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	if err := s.authz.SetMemberRole(r.Context(), userID, orgID, req.RoleID, actorIDPtr(r.Context())); err != nil {
		writeMemberRoleError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgMemberRoleChange, orgID, "", map[string]any{
		"user_id": userID.String(),
		"role_id": req.RoleID.String(),
	})
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/organizations/{id}/members/{user_id} (platform_admin OR org admin)
func (s *Server) handleRemoveOrganizationMember(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	userID, ok := userIDFromURL(r, "user_id")
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "membership not found")
		return
	}
	if err := s.authz.RemoveOrgMember(r.Context(), userID, orgID); err != nil {
		writeAuthzError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgMemberRemove, orgID, "", map[string]any{
		"user_id": userID.String(),
	})
	// Slice 12: the removed user's pending claims for this org's
	// devices are no longer eligible for acceptance — they're not
	// in the org anymore.
	actor, _ := userFromContext(r.Context())
	actorID := actor.ID
	s.autoRejectClaimsForUserInOrg(r, userID, orgID, claim.ReasonMemberRemoved, &actorID)

	w.WriteHeader(http.StatusNoContent)
}

// --- /api/v1/me/organizations ---------------------------------------------

// GET /api/v1/me/organizations (any authenticated)
func (s *Server) handleListMyOrganizations(w http.ResponseWriter, r *http.Request) {
	u, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	assignments, err := s.authz.ListAssignmentsForUser(r.Context(), u.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	roleCache := map[uuid.UUID]authz.Role{}
	seen := map[uuid.UUID]bool{}
	resp := dto.MyOrganizationsResponse{Items: make([]dto.MyOrganizationItem, 0, len(assignments))}
	for _, a := range assignments {
		if seen[a.OrgID] {
			continue // one row per org even if the user holds several roles
		}
		o, oErr := s.organizations.GetOrganization(r.Context(), a.OrgID)
		if oErr != nil {
			continue
		}
		role, ok := roleCache[a.RoleID]
		if !ok {
			role, err = s.authz.GetRole(r.Context(), a.RoleID)
			if err != nil {
				continue
			}
			roleCache[a.RoleID] = role
		}
		seen[a.OrgID] = true
		resp.Items = append(resp.Items, dto.MyOrganizationItem{
			OrganizationID: o.ID,
			Name:           o.Name,
			Description:    o.Description,
			RoleID:         role.ID,
			RoleName:       role.Name,
			JoinedAt:       a.GrantedAt,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- error mapping ---------------------------------------------------------

func writeOrganizationError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, organization.ErrNotFound):
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
	case errors.Is(err, organization.ErrAlreadyExists):
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict, "organization with that name already exists")
	case errors.Is(err, organization.ErrAlreadyMember):
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict, "user is already a member of this organization")
	case errors.Is(err, organization.ErrLastAdmin):
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"would leave the organization with zero admins")
	case errors.Is(err, organization.ErrNotEmpty):
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"organization still has devices attached; reassign or delete them first")
	default:
		WriteError(w, r, err)
	}
}

// recordOrganizationEvent emits an organization.* audit event. The
// label slot carries the org name (for create/update/delete) or is
// empty (for member events, where metadata.user_id is the relevant
// identity).
func (s *Server) recordOrganizationEvent(r *http.Request, action string, orgID uuid.UUID, label string, extra map[string]any) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{}
	if label != "" {
		md["label"] = label
	}
	for k, v := range extra {
		md[k] = v
	}
	orgIDCopy := orgID
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:        actorID,
		ActorEmail:     actorEmail,
		Action:         string(action),
		Subject:        audit.Subject{Type: audit.SubjectOrganization, ID: orgID.String()},
		Severity:       audit.SeverityInfo,
		Metadata:       mergeImpersonationMD(md, impMD),
		OrganizationID: &orgIDCopy,
	})
}
