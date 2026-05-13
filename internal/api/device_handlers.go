package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// GET /api/v1/devices (platform_admin OR any org admin)
//
// Lists locally-cached devices populated by the device-sync worker
// (slice 4.2/4.3). Filters: status, device_type, q (search), has_owner
// (true/false), page_size, cursor, sort_*.
//
// Slice 11: an org admin only sees devices in the orgs they admin;
// regular users get 403. Platform admins are unscoped.
//
// The user-scoped variant lives at /api/v1/me/devices and pins
// owner_id to the caller; that handler is in ownership_handlers.go.
func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	scope, err := s.resolveOrgScope(r.Context(), actor)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if scope.Forbidden {
		s.write403(w, r)
		return
	}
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
	if !scope.PlatformAdmin {
		filter.OrganizationIDs = scope.OrganizationIDs
	}
	s.respondDeviceList(w, r, filter)
}

// GET /api/v1/devices/{id} (platform_admin OR org admin of the device's org)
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
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	scope, err := s.resolveOrgScope(r.Context(), actor)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if scope.Forbidden {
		s.write403(w, r)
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
	if !scope.containsOrg(d.OrganizationID) {
		// Treat as 404 to avoid disclosing which orgs the device
		// might be in. PlatformAdminOnly used to 403 here, but the
		// scoped flow benefits from a homogeneous "you can't see
		// devices outside your orgs" surface.
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
		return
	}
	out := dto.DeviceDetailResponse{
		Device: deviceItemForAdmin(d),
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

// GET /api/v1/devices/device-types (platform_admin OR any org admin)
//
// Returns the distinct device_type strings observed on cached
// devices, scoped the same way GET /api/v1/devices is: platform
// admin sees the whole fleet, org admin sees only their orgs'
// devices, regular user 403s. Powers the listing-create UI's
// suggestion chips so admins don't have to retype Mender device
// strings from memory.
func (s *Server) handleListDeviceTypes(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	scope, err := s.resolveOrgScope(r.Context(), actor)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if scope.Forbidden {
		s.write403(w, r)
		return
	}
	var orgIDs []uuid.UUID
	if !scope.PlatformAdmin {
		orgIDs = scope.OrganizationIDs
	}
	types, err := s.devices.ListDeviceTypes(r.Context(), orgIDs)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListDeviceTypesResponse{Items: types})
}

// GET /api/v1/devices/{id}/deployments (platform_admin OR org admin of the device's org)
//
// Admin variant of /me/devices/{id}/deployments — same handler
// shape, scoped by org membership rather than by device ownership.
func (s *Server) handleListDeviceDeployments(w http.ResponseWriter, r *http.Request) {
	id, ok := parseDeviceID(w, r)
	if !ok {
		return
	}
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	scope, err := s.resolveOrgScope(r.Context(), actor)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if scope.Forbidden {
		s.write403(w, r)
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
	if !scope.containsOrg(d.OrganizationID) {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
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

// PATCH /api/v1/devices/{id}/organization (platform_admin)
//
// Reassigns a device to a different organization. Platform admin
// only; org admins can manage devices within their own org but not
// move them between orgs (that's a platform decision).
//
// Side-effect: any active ownership pointing to a user who is not
// a member of the target org is unassigned, since the cross-org
// guard would have refused the same assignment going forward.
func (s *Server) handleMoveDeviceToOrganization(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	if actor.Role != user.RolePlatformAdmin {
		s.write403(w, r)
		return
	}
	id, ok := parseDeviceID(w, r)
	if !ok {
		return
	}
	var req dto.MoveDeviceRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), req.OrganizationID); err != nil {
		if errors.Is(err, organization.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"organization_id: not a known organization")
			return
		}
		WriteError(w, r, err)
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
	if d.OrganizationID == req.OrganizationID {
		writeJSON(w, http.StatusOK, deviceItemForAdmin(d))
		return
	}
	d.OrganizationID = req.OrganizationID
	if err := s.devices.Upsert(r.Context(), d); err != nil {
		WriteError(w, r, err)
		return
	}
	// If an active ownership exists and the owner isn't a member
	// of the new org, unassign it so the cross-org invariant holds.
	if own, err := s.ownerships.GetActive(r.Context(), id); err == nil {
		shared, err := s.usersSharedOrg(r.Context(), own.OwnerID, []uuid.UUID{req.OrganizationID})
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if !shared {
			actorID := actor.ID
			if err := s.ownerships.Unassign(r.Context(), id, actorID); err != nil {
				WriteError(w, r, err)
				return
			}
		}
	} else if !errors.Is(err, ownership.ErrNotFound) {
		WriteError(w, r, err)
		return
	}
	// Slice 12: any pending claim against this device is now
	// stale (claimants were members of the old org; new-org
	// members haven't claimed yet).
	s.autoRejectClaimsForDevice(r, id, claim.ReasonDeviceMoved, &actor.ID)

	writeJSON(w, http.StatusOK, deviceItemForAdmin(d))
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
		items = append(items, deviceItemForAdmin(d))
	}
	writeJSON(w, http.StatusOK, dto.ListDevicesResponse{
		Items:      items,
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// deviceItemFromDomain produces the end-user-safe projection of a
// Device — same shape as the admin response minus the claim_key
// field. Used by /me/devices so regular org members don't see each
// other devices' keys.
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
		OrganizationID:    d.OrganizationID,
		CreatedAt:         d.CreatedAt,
		UpdatedAt:         d.UpdatedAt,
		ActiveOwnerID:     d.ActiveOwnerID,
	}
}

// deviceItemForAdmin is the admin variant: same shape as
// deviceItemFromDomain plus the claim_key. Use this in any handler
// guarded by PlatformAdminOnly or OrgAdminOnly. The /me/devices
// path stays on deviceItemFromDomain.
func deviceItemForAdmin(d device.Device) dto.DeviceItem {
	item := deviceItemFromDomain(d)
	item.ClaimKey = d.ClaimKey
	return item
}
