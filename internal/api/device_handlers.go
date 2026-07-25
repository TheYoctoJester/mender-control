package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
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
	// Device list scopes by device:read specifically, so a role that
	// grants only, say, audit:read does not widen the fleet view.
	scope, err := s.resolveOrgScopeFor(r.Context(), actor, authz.CapDeviceRead)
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
	// Optional single-org narrowing (the SPA's org switcher). A
	// platform admin may name any org; anyone else may only name an
	// org already in their visible scope — asking for one outside it
	// is a 403 rather than a silent full-scope fallback.
	if v := r.URL.Query().Get("organization_id"); v != "" {
		orgID, perr := uuid.Parse(v)
		if perr != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "organization_id: must be a UUID")
			return
		}
		if !scope.PlatformAdmin && !scope.containsOrg(&orgID) {
			s.write403(w, r)
			return
		}
		filter.OrganizationIDs = []uuid.UUID{orgID}
	} else if !scope.PlatformAdmin {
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
	scope, err := s.resolveOrgScopeFor(r.Context(), actor, authz.CapDeviceRead)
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
	scope, err := s.resolveOrgScopeFor(r.Context(), actor, authz.CapDeviceRead)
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
	scope, err := s.resolveOrgScopeFor(r.Context(), actor, authz.CapDeviceRead)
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
	// Validate the target org if one was specified. A nil target
	// means "uncategorize the device" — no org-existence check
	// needed.
	if req.OrganizationID != nil {
		if _, err := s.organizations.GetOrganization(r.Context(), *req.OrganizationID); err != nil {
			if errors.Is(err, organization.ErrNotFound) {
				WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
					"organization_id: not a known organization")
				return
			}
			WriteError(w, r, err)
			return
		}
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
	// Reassigning a device is a cross-org move, so the caller needs
	// device:reassign-org in BOTH the source and target orgs (platform
	// admins bypass). An uncategorized side has no org to hold the cap,
	// so moving to/from "uncategorized" stays platform-admin-only.
	if actor.Role != user.RolePlatformAdmin {
		okSrc, err := s.actorHasCapAt(r.Context(), actor, d.OrganizationID, authz.CapDeviceReassignOrg)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		okDst := true
		if req.OrganizationID != nil {
			okDst, err = s.actorHasCapAt(r.Context(), actor, req.OrganizationID, authz.CapDeviceReassignOrg)
			if err != nil {
				WriteError(w, r, err)
				return
			}
		}
		if !okSrc || !okDst {
			s.write403(w, r)
			return
		}
	}
	if uuidPtrEqual(d.OrganizationID, req.OrganizationID) {
		writeJSON(w, http.StatusOK, deviceItemForAdmin(d))
		return
	}
	previousOrgID := d.OrganizationID
	if err := s.devices.SetOrganization(r.Context(), id, req.OrganizationID); err != nil {
		WriteError(w, r, err)
		return
	}
	d.OrganizationID = req.OrganizationID
	s.recordDeviceOrgSet(r, id, previousOrgID, req.OrganizationID, "admin_patch")

	// Wipe any group memberships that no longer match the device's
	// current org (groups are org-scoped; cross-org membership is
	// invalid at the API edge). A nil target org wipes all
	// memberships — uncategorized devices cannot be in any group.
	// Not wrapped in a transaction with SetOrganization: in the
	// crash window between the two writes the worst case is a
	// brief degraded state where stale rows surface until the
	// next move; AddMember refuses to re-add them in the
	// meantime via ErrDeviceOrgMismatch.
	if affected, gErr := s.groups.RemoveDeviceFromGroupsNotInOrg(r.Context(), id, req.OrganizationID); gErr == nil {
		for _, gid := range affected {
			s.recordGroupMemberAutoRemove(r, gid, id, previousOrgID, req.OrganizationID, "device_org_changed")
		}
	}

	// If we moved into a concrete org and an active ownership
	// exists whose owner isn't a member, unassign so the cross-
	// org invariant holds. PATCHing to uncategorized doesn't
	// touch ownership — placement and ownership are orthogonal.
	if req.OrganizationID != nil {
		if own, ownErr := s.ownerships.GetActive(r.Context(), id); ownErr == nil {
			shared, shareErr := s.usersSharedOrg(r.Context(), own.OwnerID, []uuid.UUID{*req.OrganizationID})
			if shareErr != nil {
				WriteError(w, r, shareErr)
				return
			}
			if !shared {
				actorID := actor.ID
				if unErr := s.ownerships.Unassign(r.Context(), id, actorID); unErr != nil {
					WriteError(w, r, unErr)
					return
				}
			}
		} else if !errors.Is(ownErr, ownership.ErrNotFound) {
			WriteError(w, r, ownErr)
			return
		}
	}
	// Slice 12: any pending claim against this device is now
	// stale (claimants were members of the old org; new-org
	// members haven't claimed yet).
	s.autoRejectClaimsForDevice(r, id, claim.ReasonDeviceMoved, &actor.ID)

	writeJSON(w, http.StatusOK, deviceItemForAdmin(d))
}

// uuidPtrEqual compares two *uuid.UUID values for semantic
// equality (both nil, or both non-nil and equal).
func uuidPtrEqual(a, b *uuid.UUID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// recordDeviceOrgSet emits the device.organization_set audit
// event. Reason is "admin_patch" for direct PATCH placements and
// "claim_accept" for the auto-place path. Both previous_org_id
// and new_org_id render as null when nil, so a query against
// the audit log can see the full placement history.
func (s *Server) recordDeviceOrgSet(r *http.Request, deviceID uuid.UUID, prev, next *uuid.UUID, reason string) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{
		"previous_org_id": uuidPtrString(prev),
		"new_org_id":      uuidPtrString(next),
		"reason":          reason,
	}
	// Stamp with the destination org when there is one (so the target
	// org's admins see the arrival), else the source org it left.
	auditOrg := next
	if auditOrg == nil {
		auditOrg = prev
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:        actorID,
		ActorEmail:     actorEmail,
		Action:         audit.ActionDeviceOrganizationSet,
		Subject:        audit.Subject{Type: audit.SubjectDevice, ID: deviceID.String()},
		Severity:       audit.SeverityInfo,
		Metadata:       mergeImpersonationMD(md, impMD),
		OrganizationID: auditOrg,
	})
}

func uuidPtrString(p *uuid.UUID) any {
	if p == nil {
		return nil
	}
	return p.String()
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
	if v := q.Get("group_id"); v != "" {
		gid, err := uuid.Parse(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"group_id: must be a UUID")
			return device.ListFilter{}, false
		}
		filter.GroupIDs = []uuid.UUID{gid}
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
	groupsByDevice := s.lookupGroupsForDevices(r, page.Items)
	for _, d := range page.Items {
		item := deviceItemForAdmin(d)
		item.Groups = groupsByDevice[d.ID]
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, dto.ListDevicesResponse{
		Items:      items,
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// lookupGroupsForDevices batches a (device id → []GroupRef) lookup
// for a list response. Errors are logged-and-swallowed: a group-
// repo hiccup must not 500 the whole device list. Every returned
// map entry is non-nil (empty slice when there are no groups) so
// the JSON shape stays consistent.
func (s *Server) lookupGroupsForDevices(r *http.Request, items []device.Device) map[uuid.UUID][]dto.GroupRef {
	out := make(map[uuid.UUID][]dto.GroupRef, len(items))
	for _, d := range items {
		out[d.ID] = []dto.GroupRef{}
	}
	if len(items) == 0 || s.groups == nil {
		return out
	}
	ids := make([]uuid.UUID, 0, len(items))
	for _, d := range items {
		ids = append(ids, d.ID)
	}
	resolved, err := s.groups.ListGroupsForDevices(r.Context(), ids)
	if err != nil {
		s.logger.WarnContext(r.Context(), "list groups for devices failed", "err", err)
		return out
	}
	for id, gs := range resolved {
		refs := make([]dto.GroupRef, 0, len(gs))
		for _, g := range gs {
			refs = append(refs, dto.GroupRef{ID: g.ID, Name: g.Name})
		}
		out[id] = refs
	}
	return out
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
		ImageURL:          ImageURLFor(d.ImageID),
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
