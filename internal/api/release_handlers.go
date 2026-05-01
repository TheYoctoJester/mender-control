package api

import (
	"net/http"
	"strconv"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
	"github.com/TheYoctoJester/mender-control/internal/worker"
)

// GET /api/v1/mender-releases (admin only)
//
// Read-only listing of the local Mender-releases cache, populated by
// the worker's release_sync job. The Catalog "Create entry" picker is
// the primary consumer; the dedicated browse page mirrors it for
// debugging.
func (s *Server) handleListMenderReleases(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := release.ListFilter{
		Search: q.Get("q"),
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"page_size: must be an integer")
			return
		}
		filter.PageSize = n
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 200
	}
	if filter.PageSize > 1000 {
		filter.PageSize = 1000
	}

	rows, err := s.releases.List(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	out := dto.ListMenderReleasesResponse{
		Items: make([]dto.MenderReleaseItem, 0, len(rows)),
	}
	for _, rel := range rows {
		out.Items = append(out.Items, dto.MenderReleaseItem{
			Name:          rel.Name,
			DeviceTypes:   rel.DeviceTypes,
			ArtifactCount: rel.ArtifactCount,
			ModifiedAt:    rel.ModifiedAt,
			LastSyncedAt:  rel.LastSyncedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /api/v1/mender-releases/sync (admin only)
//
// Enqueues a one-off release_sync worker job. Returns 202 with
// {"enqueued": true} immediately; the actual sync runs in the
// background. The dedicated browse page polls the list endpoint
// after submitting, picking up the freshly-synced rows on the next
// query.
func (s *Server) handleSyncMenderReleases(w http.ResponseWriter, r *http.Request) {
	if s.workerInserter == nil {
		// In tests without an inserter we still return 202 so the
		// flow looks the same. Production always wires it.
		writeJSON(w, http.StatusAccepted, dto.SyncMenderReleasesResponse{Enqueued: false})
		return
	}
	if err := s.workerInserter.EnqueueReleaseSync(r.Context(), worker.ReleaseSyncArgs{}); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, dto.SyncMenderReleasesResponse{Enqueued: true})
}
