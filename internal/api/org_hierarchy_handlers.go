package api

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
)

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
