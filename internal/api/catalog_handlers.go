package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/catalog"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
)

// GET /api/v1/catalog (admin)
//
// Lists every catalog entry — drafts included. Filters: channel,
// visible (true|false), q (substring match on name or release name).
func (s *Server) handleListCatalog(w http.ResponseWriter, r *http.Request) {
	filter, ok := parseCatalogFilter(w, r)
	if !ok {
		return
	}
	page, err := s.catalog.List(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListCatalogResponse{
		Items:      catalogResponseList(page.Items),
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// GET /api/v1/me/catalog (any authenticated user)
//
// Returns visible+published+non-internal entries that overlap one
// of the caller's actively-owned device_types. End users see their
// "what could I deploy" list.
func (s *Server) handleListMyCatalog(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	filter, ok := parseCatalogFilter(w, r)
	if !ok {
		return
	}
	page, err := s.catalog.ListForEndUser(r.Context(), actor.ID, filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListCatalogResponse{
		Items:      catalogResponseList(page.Items),
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// GET /api/v1/catalog/{id} (admin)
func (s *Server) handleGetCatalogEntry(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	entry, err := s.catalog.Get(r.Context(), id)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, catalogResponse(entry))
}

// POST /api/v1/catalog (admin)
func (s *Server) handleCreateCatalogEntry(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateCatalogEntryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}

	// Strict validation: the release name MUST exist in the local
	// mender_releases cache. The cache is worker-owned (release_sync
	// job, slice 7.5); rejecting unknown names removes the
	// hand-typed-typo class of bug. Operators who just minted a new
	// release should hit "Sync now" on the Mender releases browse
	// page first.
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

	e := catalog.CatalogEntry{
		Name:              req.Name,
		MenderReleaseName: req.MenderReleaseName,
		Description:       req.Description,
		Changelog:         req.Changelog,
		Channel:           catalog.Channel(req.Channel),
		Visible:           req.Visible,
		DeviceTypes:       req.DeviceTypes,
	}
	if req.Publish {
		now := time.Now().UTC()
		by := actor.ID
		e.PublishedAt = &now
		e.PublishedBy = &by
	}

	created, err := s.catalog.Create(r.Context(), e)
	if err != nil {
		if errors.Is(err, catalog.ErrAlreadyExists) {
			WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
				"a catalog entry already exists for this mender_release_name")
			return
		}
		WriteError(w, r, err)
		return
	}

	s.recordCatalogEvent(r, "catalog.create", created)
	writeJSON(w, http.StatusCreated, catalogResponse(created))
}

// PATCH /api/v1/catalog/{id} (admin)
func (s *Server) handleUpdateCatalogEntry(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	var req dto.UpdateCatalogEntryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}

	current, err := s.catalog.Get(r.Context(), id)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	applyCatalogPatch(&current, req, actor.ID)

	updated, err := s.catalog.Update(r.Context(), current)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}

	s.recordCatalogEvent(r, "catalog.update", updated)
	writeJSON(w, http.StatusOK, catalogResponse(updated))
}

// DELETE /api/v1/catalog/{id} (admin)
func (s *Server) handleDeleteCatalogEntry(w http.ResponseWriter, r *http.Request) {
	id, ok := parseCatalogID(w, r)
	if !ok {
		return
	}
	// Capture before deletion so the audit metadata can name the
	// release that just disappeared.
	prev, err := s.catalog.Get(r.Context(), id)
	if err != nil {
		writeCatalogError(w, r, err)
		return
	}
	if err := s.catalog.Delete(r.Context(), id); err != nil {
		writeCatalogError(w, r, err)
		return
	}
	s.recordCatalogEvent(r, "catalog.delete", prev)
	w.WriteHeader(http.StatusNoContent)
}

// --- helpers ---------------------------------------------------------------

func parseCatalogID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func parseCatalogFilter(w http.ResponseWriter, r *http.Request) (catalog.ListFilter, bool) {
	q := r.URL.Query()
	filter := catalog.ListFilter{
		Search: q.Get("q"),
		PageRequest: pagination.PageRequest{
			Cursor:  q.Get("cursor"),
			SortBy:  q.Get("sort_by"),
			SortDir: pagination.Direction(q.Get("sort_dir")),
		},
	}
	if v := q.Get("channel"); v != "" {
		c := catalog.Channel(v)
		if !c.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"channel: must be stable, beta, or internal")
			return catalog.ListFilter{}, false
		}
		filter.Channel = &c
	}
	if v := q.Get("visible"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"visible: must be true or false")
			return catalog.ListFilter{}, false
		}
		filter.Visible = &b
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"page_size: must be an integer")
			return catalog.ListFilter{}, false
		}
		filter.PageSize = n
	}
	return filter, true
}

func applyCatalogPatch(e *catalog.CatalogEntry, req dto.UpdateCatalogEntryRequest, actorID uuid.UUID) {
	if req.Name != nil {
		e.Name = *req.Name
	}
	if req.Description != nil {
		e.Description = *req.Description
	}
	if req.Changelog != nil {
		e.Changelog = *req.Changelog
	}
	if req.Channel != nil {
		e.Channel = catalog.Channel(*req.Channel)
	}
	if req.Visible != nil {
		e.Visible = *req.Visible
	}
	if req.DeviceTypes != nil {
		e.DeviceTypes = *req.DeviceTypes
	}
	if req.Publish != nil {
		if *req.Publish {
			now := time.Now().UTC()
			by := actorID
			e.PublishedAt = &now
			e.PublishedBy = &by
		} else {
			e.PublishedAt = nil
			e.PublishedBy = nil
		}
	}
}

func writeCatalogError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "catalog entry not found")
	case errors.Is(err, catalog.ErrAlreadyExists):
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
			"a catalog entry already exists for this mender_release_name")
	default:
		WriteError(w, r, err)
	}
}

func catalogResponse(e catalog.CatalogEntry) dto.CatalogEntryResponse {
	dt := e.DeviceTypes
	if dt == nil {
		dt = []string{}
	}
	return dto.CatalogEntryResponse{
		ID:                e.ID,
		Name:              e.Name,
		MenderReleaseName: e.MenderReleaseName,
		Description:       e.Description,
		Changelog:         e.Changelog,
		Channel:           string(e.Channel),
		Visible:           e.Visible,
		DeviceTypes:       dt,
		PublishedAt:       e.PublishedAt,
		PublishedBy:       e.PublishedBy,
		CreatedAt:         e.CreatedAt,
		UpdatedAt:         e.UpdatedAt,
	}
}

func catalogResponseList(rows []catalog.CatalogEntry) []dto.CatalogEntryResponse {
	out := make([]dto.CatalogEntryResponse, 0, len(rows))
	for _, e := range rows {
		out = append(out, catalogResponse(e))
	}
	return out
}

func (s *Server) recordCatalogEvent(r *http.Request, action string, e catalog.CatalogEntry) {
	if s.auditSvc == nil {
		return
	}
	actor, _ := userFromContext(r.Context())
	id := actor.ID
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    &id,
		ActorEmail: actor.Email,
		Action:     action,
		Subject:    audit.Subject{Type: audit.SubjectCatalogEntry, ID: e.ID.String()},
		Severity:   audit.SeverityInfo,
		Metadata: map[string]any{
			"mender_release_name": e.MenderReleaseName,
			"channel":             string(e.Channel),
			"visible":             e.Visible,
		},
	})
}
