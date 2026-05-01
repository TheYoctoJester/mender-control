package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/catalog"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
)

// --- Releases ---------------------------------------------------------------
//
// /api/v1/catalog-releases is the slice-8 successor to slice 6's
// /api/v1/catalog. Release rows are the Mender-side units; catalog
// membership lives in a separate API (below).

// GET /api/v1/catalog-releases (admin)
func (s *Server) handleListCatalogReleases(w http.ResponseWriter, r *http.Request) {
	filter, ok := parseReleaseFilter(w, r)
	if !ok {
		return
	}
	page, err := s.catalog.ListReleases(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListCatalogReleasesResponse{
		Items:      releaseResponseList(page.Items),
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// GET /api/v1/me/catalog (any authenticated user)
//
// Returns releases the caller can deploy: reachable through any
// catalog they're subscribed to (and the catalog is visible) AND
// compatible with at least one of the caller's actively-owned
// device_types.
func (s *Server) handleListMyCatalog(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	filter, ok := parseReleaseFilter(w, r)
	if !ok {
		return
	}
	page, err := s.catalog.ListReleasesForEndUser(r.Context(), actor.ID, filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListCatalogReleasesResponse{
		Items:      releaseResponseList(page.Items),
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// GET /api/v1/catalog-releases/{id} (admin)
func (s *Server) handleGetCatalogRelease(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	rel, err := s.catalog.GetRelease(r.Context(), id)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, releaseResponse(rel))
}

// POST /api/v1/catalog-releases (admin)
func (s *Server) handleCreateCatalogRelease(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateCatalogReleaseRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	// Strict validation against the Mender releases cache
	// (slice 7.5). Refuse names the worker hasn't seen.
	if s.releases != nil {
		if _, err := s.releases.Get(r.Context(), req.MenderReleaseName); err != nil {
			if errors.Is(err, release.ErrNotFound) {
				WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
					"mender_release_name: not found in the synced Mender releases cache; "+
						"verify the spelling or run a sync from the Mender releases page")
				return
			}
			WriteError(w, r, err)
			return
		}
	}

	rel := catalog.Release{
		Name:              req.Name,
		MenderReleaseName: req.MenderReleaseName,
		Description:       req.Description,
		Changelog:         req.Changelog,
		DeviceTypes:       req.DeviceTypes,
	}
	created, err := s.catalog.CreateRelease(r.Context(), rel)
	if err != nil {
		if errors.Is(err, catalog.ErrAlreadyExists) {
			WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
				"a release entry already exists for this mender_release_name")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.release.create", created.ID, created.MenderReleaseName)
	writeJSON(w, http.StatusCreated, releaseResponse(created))
}

// PATCH /api/v1/catalog-releases/{id} (admin)
func (s *Server) handleUpdateCatalogRelease(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	var req dto.UpdateCatalogReleaseRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	current, err := s.catalog.GetRelease(r.Context(), id)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	if req.Name != nil {
		current.Name = *req.Name
	}
	if req.Description != nil {
		current.Description = *req.Description
	}
	if req.Changelog != nil {
		current.Changelog = *req.Changelog
	}
	if req.DeviceTypes != nil {
		current.DeviceTypes = *req.DeviceTypes
	}
	updated, err := s.catalog.UpdateRelease(r.Context(), current)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.release.update", updated.ID, updated.MenderReleaseName)
	writeJSON(w, http.StatusOK, releaseResponse(updated))
}

// DELETE /api/v1/catalog-releases/{id} (admin)
func (s *Server) handleDeleteCatalogRelease(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	prev, err := s.catalog.GetRelease(r.Context(), id)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	if err := s.catalog.DeleteRelease(r.Context(), id); err != nil {
		writeCatalogError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.release.delete", prev.ID, prev.MenderReleaseName)
	w.WriteHeader(http.StatusNoContent)
}

// --- Catalogs ---------------------------------------------------------------

// GET /api/v1/catalogs (admin)
func (s *Server) handleListCatalogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := catalog.CatalogListFilter{Search: q.Get("q")}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"page_size: must be an integer")
			return
		}
		filter.PageSize = n
	}
	rows, err := s.catalog.ListCatalogs(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	out := make([]dto.CatalogResponse, 0, len(rows))
	for _, c := range rows {
		out = append(out, catalogResponse(c))
	}
	writeJSON(w, http.StatusOK, dto.ListCatalogsResponse{Items: out})
}

// POST /api/v1/catalogs (admin)
func (s *Server) handleCreateCatalog(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateCatalogRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	created, err := s.catalog.CreateCatalog(r.Context(), catalog.Catalog{
		Name:        req.Name,
		Description: req.Description,
		Visible:     req.Visible,
	})
	if err != nil {
		if errors.Is(err, catalog.ErrAlreadyExists) {
			WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
				"a catalog already exists with that name")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.create", created.ID, created.Name)
	writeJSON(w, http.StatusCreated, catalogResponse(created))
}

// GET /api/v1/catalogs/{id} (admin)
//
// Returns the catalog with its members and subscribers — the
// detail-page hot path.
func (s *Server) handleGetCatalog(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	c, err := s.catalog.GetCatalog(r.Context(), id)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	members, err := s.catalog.ListMembers(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	subscribers, err := s.catalog.ListSubscribers(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	subs := make([]dto.CatalogSubscriberItem, 0, len(subscribers))
	for _, sub := range subscribers {
		subs = append(subs, dto.CatalogSubscriberItem{
			UserID:       sub.UserID,
			Email:        sub.Email,
			DisplayName:  sub.DisplayName,
			Role:         sub.Role,
			SubscribedAt: sub.SubscribedAt,
		})
	}
	writeJSON(w, http.StatusOK, dto.CatalogDetailResponse{
		Catalog:     catalogResponse(c),
		Members:     releaseResponseList(members),
		Subscribers: subs,
	})
}

// PATCH /api/v1/catalogs/{id} (admin)
func (s *Server) handleUpdateCatalog(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	var req dto.UpdateCatalogRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	current, err := s.catalog.GetCatalog(r.Context(), id)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	if req.Name != nil {
		current.Name = *req.Name
	}
	if req.Description != nil {
		current.Description = *req.Description
	}
	if req.Visible != nil {
		current.Visible = *req.Visible
	}
	updated, err := s.catalog.UpdateCatalog(r.Context(), current)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.update", updated.ID, updated.Name)
	writeJSON(w, http.StatusOK, catalogResponse(updated))
}

// DELETE /api/v1/catalogs/{id} (admin)
func (s *Server) handleDeleteCatalog(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	prev, err := s.catalog.GetCatalog(r.Context(), id)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	if err := s.catalog.DeleteCatalog(r.Context(), id); err != nil {
		writeCatalogError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.delete", prev.ID, prev.Name)
	w.WriteHeader(http.StatusNoContent)
}

// --- Memberships ------------------------------------------------------------

// POST /api/v1/catalogs/{id}/members/{release_id} (admin)
func (s *Server) handleAddCatalogMember(w http.ResponseWriter, r *http.Request) {
	catID, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	relID, err := uuid.Parse(chi.URLParam(r, "release_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "release_id: must be a UUID")
		return
	}
	// Verify both exist before linking — clearer 404s than the FK
	// violation we'd otherwise surface.
	if _, err := s.catalog.GetCatalog(r.Context(), catID); err != nil {
		writeCatalogError(w, r, err)
		return
	}
	if _, err := s.catalog.GetRelease(r.Context(), relID); err != nil {
		writeCatalogError(w, r, err)
		return
	}
	actor, _ := userFromContext(r.Context())
	addedBy := actor.ID
	if err := s.catalog.AddMembership(r.Context(), catID, relID, &addedBy); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.member.add", catID, relID.String())
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/catalogs/{id}/members/{release_id} (admin)
func (s *Server) handleRemoveCatalogMember(w http.ResponseWriter, r *http.Request) {
	catID, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	relID, err := uuid.Parse(chi.URLParam(r, "release_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "release_id: must be a UUID")
		return
	}
	if err := s.catalog.RemoveMembership(r.Context(), catID, relID); err != nil {
		if errors.Is(err, catalog.ErrNotMember) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
				"release is not a member of this catalog")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.member.remove", catID, relID.String())
	w.WriteHeader(http.StatusNoContent)
}

// --- Subscriptions ----------------------------------------------------------

// POST /api/v1/catalogs/{id}/subscribers/{user_id} (admin)
func (s *Server) handleAddCatalogSubscriber(w http.ResponseWriter, r *http.Request) {
	catID, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	userID, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "user_id: must be a UUID")
		return
	}
	if _, err := s.catalog.GetCatalog(r.Context(), catID); err != nil {
		writeCatalogError(w, r, err)
		return
	}
	if _, err := s.users.Get(r.Context(), userID); err != nil {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "user not found")
		return
	}
	actor, _ := userFromContext(r.Context())
	by := actor.ID
	if err := s.catalog.AddSubscriber(r.Context(), catID, userID, &by); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.subscriber.add", catID, userID.String())
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/catalogs/{id}/subscribers/{user_id} (admin)
func (s *Server) handleRemoveCatalogSubscriber(w http.ResponseWriter, r *http.Request) {
	catID, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	userID, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "user_id: must be a UUID")
		return
	}
	if err := s.catalog.RemoveSubscriber(r.Context(), catID, userID); err != nil {
		if errors.Is(err, catalog.ErrNotSubscribed) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
				"user is not a subscriber to this catalog")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.subscriber.remove", catID, userID.String())
	w.WriteHeader(http.StatusNoContent)
}

// --- helpers ----------------------------------------------------------------

func parseCatalogID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func parseReleaseFilter(w http.ResponseWriter, r *http.Request) (catalog.ReleaseListFilter, bool) {
	q := r.URL.Query()
	filter := catalog.ReleaseListFilter{
		Search: q.Get("q"),
		PageRequest: pagination.PageRequest{
			Cursor:  q.Get("cursor"),
			SortBy:  q.Get("sort_by"),
			SortDir: pagination.Direction(q.Get("sort_dir")),
		},
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"page_size: must be an integer")
			return catalog.ReleaseListFilter{}, false
		}
		filter.PageSize = n
	}
	return filter, true
}

func writeCatalogError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "catalog entity not found")
	case errors.Is(err, catalog.ErrAlreadyExists):
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict, "duplicate name or release")
	default:
		WriteError(w, r, err)
	}
}

func releaseResponse(r catalog.Release) dto.CatalogReleaseResponse {
	dt := r.DeviceTypes
	if dt == nil {
		dt = []string{}
	}
	return dto.CatalogReleaseResponse{
		ID:                r.ID,
		Name:              r.Name,
		MenderReleaseName: r.MenderReleaseName,
		Description:       r.Description,
		Changelog:         r.Changelog,
		DeviceTypes:       dt,
		CreatedAt:         r.CreatedAt,
		UpdatedAt:         r.UpdatedAt,
	}
}

func releaseResponseList(rows []catalog.Release) []dto.CatalogReleaseResponse {
	out := make([]dto.CatalogReleaseResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, releaseResponse(r))
	}
	return out
}

func catalogResponse(c catalog.Catalog) dto.CatalogResponse {
	return dto.CatalogResponse{
		ID:          c.ID,
		Name:        c.Name,
		Description: c.Description,
		Visible:     c.Visible,
		CreatedAt:   c.CreatedAt,
		UpdatedAt:   c.UpdatedAt,
	}
}

func (s *Server) recordCatalogEvent(r *http.Request, action string, subjectID uuid.UUID, label string) {
	if s.auditSvc == nil {
		return
	}
	actor, _ := userFromContext(r.Context())
	id := actor.ID
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    &id,
		ActorEmail: actor.Email,
		Action:     action,
		Subject:    audit.Subject{Type: audit.SubjectCatalogEntry, ID: subjectID.String()},
		Severity:   audit.SeverityInfo,
		Metadata: map[string]any{
			"label": label,
		},
	})
}
