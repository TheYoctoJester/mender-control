package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// GET /api/v1/devices (admin)
//
// Lists locally-cached devices populated by the device-sync worker
// (slice 4.2/4.3). Filters: status, device_type, q (search), has_owner
// (true/false), page_size, cursor, sort_*.
//
// The user-scoped variant lives at /api/v1/me/devices and pins
// owner_id to the caller; that handler is in ownership_handlers.go.
func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	filter, ok := parseDeviceFilter(w, r)
	if !ok {
		return
	}
	if v := r.URL.Query().Get("has_owner"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"has_owner: must be true or false")
			return
		}
		filter.HasOwner = &b
	}
	s.respondDeviceList(w, r, filter)
}

// GET /api/v1/devices/{id} (admin)
//
// Single-device lookup. Returns the cached row plus the
// active-ownership info if there is one. The ownership join lives
// here rather than in the device repo so the device package
// stays unaware of ownership.
func (s *Server) handleGetDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeviceID(w, r)
	if !ok {
		return
	}
	d, err := s.devices.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, device.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	out := dto.DeviceDetailResponse{
		Device: deviceItemFromDomain(d),
	}
	if own, err := s.ownerships.GetActive(r.Context(), id); err == nil {
		out.ActiveOwnership = &dto.DeviceOwnershipInfo{
			OwnerID:    own.OwnerID,
			AssignedAt: own.AssignedAt,
			AssignedBy: own.AssignedBy,
			Notes:      own.Notes,
		}
	} else if !errors.Is(err, ownership.ErrNotFound) {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/v1/devices/{id}/deployments (admin)
//
// Admin variant of /me/devices/{id}/deployments — same handler
// shape, no ownership scope check (admin can drill into any
// device).
func (s *Server) handleListDeviceDeployments(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeviceID(w, r)
	if !ok {
		return
	}
	if _, err := s.devices.Get(r.Context(), id); err != nil {
		if errors.Is(err, device.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	rows, err := s.deployments.ListForDevice(r.Context(), id, 200)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListDeploymentsResponse{
		Items: deploymentsToItems(rows),
	})
}

func parseDeviceID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

// parseDeviceFilter pulls the shared device-list query knobs (status,
// device_type, q, page_size, cursor, sort) into a filter. Returns
// (filter, true) on success; on validation failure it writes the 400
// itself and returns false.
func parseDeviceFilter(w http.ResponseWriter, r *http.Request) (device.ListFilter, bool) {
	q := r.URL.Query()
	filter := device.ListFilter{
		DeviceType: q.Get("device_type"),
		Search:     q.Get("q"),
		PageRequest: pagination.PageRequest{
			Cursor:  q.Get("cursor"),
			SortBy:  q.Get("sort_by"),
			SortDir: pagination.Direction(q.Get("sort_dir")),
		},
	}
	if v := q.Get("status"); v != "" {
		st := device.Status(v)
		if !st.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"status: must be one of accepted/pending/rejected/preauthorized/noauth/decommissioned")
			return device.ListFilter{}, false
		}
		filter.Status = &st
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"page_size: must be an integer")
			return device.ListFilter{}, false
		}
		filter.PageSize = n
	}
	return filter, true
}

func (s *Server) respondDeviceList(w http.ResponseWriter, r *http.Request, filter device.ListFilter) {
	page, err := s.devices.List(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items := make([]dto.DeviceItem, 0, len(page.Items))
	for _, d := range page.Items {
		items = append(items, deviceItemFromDomain(d))
	}
	writeJSON(w, http.StatusOK, dto.ListDevicesResponse{
		Items:      items,
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

func deviceItemFromDomain(d device.Device) dto.DeviceItem {
	attrs := d.InventoryAttrs
	if attrs == nil {
		attrs = map[string]any{}
	}
	tags := d.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	return dto.DeviceItem{
		ID:                d.ID,
		Name:              d.Name,
		Status:            string(d.Status),
		DeviceType:        d.DeviceType,
		InstalledArtifact: d.InstalledArtifact,
		LastSeenAt:        d.LastSeenAt,
		LastInventorySync: d.LastInventorySync,
		InventoryAttrs:    attrs,
		Tags:              tags,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
		ActiveOwnerID:     d.ActiveOwnerID,
	}
}
