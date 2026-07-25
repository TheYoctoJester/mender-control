package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
)

// actorIDPtr returns a pointer to the effective user's id, or nil.
func actorIDPtr(ctx context.Context) *uuid.UUID {
	if u, ok := userFromContext(ctx); ok {
		id := u.ID
		return &id
	}
	return nil
}

// writeAuthzError maps authz domain sentinels onto HTTP responses.
// Shared by the hierarchy-mutation and role-management handlers.
func writeAuthzError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, authz.ErrWouldCreateCycle):
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"that parent would create a cycle in the organization graph")
	case errors.Is(err, authz.ErrLastAdmin):
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"that change would leave an organization with no effective admin")
	case errors.Is(err, authz.ErrRoleOutOfScope):
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"role cannot be assigned outside its owning organization's subgraph")
	case errors.Is(err, authz.ErrRoleInUse):
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"role still has active assignments")
	case errors.Is(err, authz.ErrUnknownCapability):
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"one or more capabilities are not in the catalog")
	case errors.Is(err, authz.ErrRoleExists):
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
			"a role with that key already exists in this organization")
	case errors.Is(err, authz.ErrRoleImmutable):
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
			"default roles cannot be modified")
	case errors.Is(err, authz.ErrRoleNotFound):
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "role not found")
	default:
		WriteError(w, r, err)
	}
}

// orgRefs resolves org ids to lightweight {id, name} refs, skipping any
// that no longer resolve.
func (s *Server) orgRefs(ctx context.Context, ids []uuid.UUID) []dto.OrgRefItem {
	out := make([]dto.OrgRefItem, 0, len(ids))
	for _, id := range ids {
		o, err := s.organizations.GetOrganization(ctx, id)
		if err != nil {
			continue
		}
		out = append(out, dto.OrgRefItem{ID: o.ID, Name: o.Name})
	}
	return out
}

// listOrgRelatives is the shared body for the four hierarchy read
// endpoints; fetch resolves the related org ids for the URL's org.
func (s *Server) listOrgRelatives(
	w http.ResponseWriter, r *http.Request,
	fetch func(ctx context.Context, orgID uuid.UUID) ([]uuid.UUID, error),
) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), orgID); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	ids, err := fetch(r.Context(), orgID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.OrgRelativesResponse{Items: s.orgRefs(r.Context(), ids)})
}

// GET /api/v1/organizations/{id}/ancestors (org:view-hierarchy)
func (s *Server) handleListOrgAncestors(w http.ResponseWriter, r *http.Request) {
	s.listOrgRelatives(w, r, s.authz.Ancestors)
}

// GET /api/v1/organizations/{id}/descendants (org:view-hierarchy)
func (s *Server) handleListOrgDescendants(w http.ResponseWriter, r *http.Request) {
	s.listOrgRelatives(w, r, s.authz.Descendants)
}

// GET /api/v1/organizations/{id}/parents (org:view-hierarchy)
func (s *Server) handleListOrgParents(w http.ResponseWriter, r *http.Request) {
	s.listOrgRelatives(w, r, s.authz.ParentEdges)
}

// GET /api/v1/organizations/{id}/children (org:view-hierarchy)
func (s *Server) handleListOrgChildren(w http.ResponseWriter, r *http.Request) {
	s.listOrgRelatives(w, r, s.authz.ChildEdges)
}

// POST /api/v1/organizations/{id}/suborgs (org:create-suborg)
//
// Creates a new organization and attaches it as a child of {id}. A
// brand-new org has no other relationships, so the edge can never form
// a cycle. The sub-org inherits admins from its parent by cascade.
func (s *Server) handleCreateSubOrg(w http.ResponseWriter, r *http.Request) {
	parentID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), parentID); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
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
	actorID := actorIDPtr(r.Context())
	if err := s.authz.AddEdge(r.Context(), parentID, created.ID, actorID); err != nil {
		// CreateOrganization committed in its own transaction, so a
		// failed edge would strand the new org as a top-level root.
		// Compensate by deleting it (it's empty, so this succeeds);
		// log if even that fails so the stray is recoverable.
		if delErr := s.organizations.DeleteOrganization(r.Context(), created.ID); delErr != nil {
			s.logger.ErrorContext(r.Context(), "orphaned sub-org after failed AddEdge; manual cleanup needed",
				"org_id", created.ID, "parent_id", parentID, "add_edge_err", err, "delete_err", delErr)
		}
		writeAuthzError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgCreate, created.ID, created.Name, map[string]any{
		"parent_id": parentID.String(),
	})
	s.recordOrganizationEvent(r, audit.ActionOrgEdgeAdd, created.ID, "", map[string]any{
		"parent_id": parentID.String(),
	})
	writeJSON(w, http.StatusCreated, organizationResponse(created))
}

// POST /api/v1/organizations/{id}/parents (org:reparent)
//
// Adds an existing org as a parent of {id}. Rejected with 422 if it
// would create a cycle.
func (s *Server) handleAddOrgParent(w http.ResponseWriter, r *http.Request) {
	childID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), childID); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	var req dto.AddParentRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), req.ParentID); err != nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity, "parent_id: not a known organization")
		return
	}
	if err := s.authz.AddEdge(r.Context(), req.ParentID, childID, actorIDPtr(r.Context())); err != nil {
		writeAuthzError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgEdgeAdd, childID, "", map[string]any{
		"parent_id": req.ParentID.String(),
	})
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/organizations/{id}/parents/{parent_id} (org:reparent)
//
// Removes a parent edge. Rejected with 422 if it would strand any org
// in the subtree without an effective admin.
func (s *Server) handleRemoveOrgParent(w http.ResponseWriter, r *http.Request) {
	childID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	parentID, ok := userIDFromURL(r, "parent_id")
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "parent organization not found")
		return
	}
	if err := s.authz.RemoveEdge(r.Context(), parentID, childID); err != nil {
		writeAuthzError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgEdgeRemove, childID, "", map[string]any{
		"parent_id": parentID.String(),
	})
	w.WriteHeader(http.StatusNoContent)
}
