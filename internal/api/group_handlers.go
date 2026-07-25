package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/group"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/imageio"
)

// --- helpers ---------------------------------------------------------------

func groupIDFromURL(r *http.Request) (uuid.UUID, bool) {
	raw := chi.URLParam(r, "id")
	if raw == "" {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, false
	}
	return id, true
}

// groupOrgIDFromURL is the OrgAdminOnly / OrgMemberOnly hook for
// routes whose URL param identifies a group (not an org). Resolves
// the group's organization_id; the middleware then checks the
// caller's membership in that org. Mirrors the claim-handlers
// claimOrgIDFromURL pattern.
func (s *Server) groupOrgIDFromURL(r *http.Request) (uuid.UUID, bool) {
	id, ok := groupIDFromURL(r)
	if !ok {
		return uuid.Nil, false
	}
	g, err := s.groups.GetGroup(r.Context(), id)
	if err != nil {
		return uuid.Nil, false
	}
	return g.OrganizationID, true
}

func groupResponse(g group.Group, count int) dto.GroupResponse {
	return dto.GroupResponse{
		ID:             g.ID,
		OrganizationID: g.OrganizationID,
		Name:           g.Name,
		Description:    g.Description,
		DeviceCount:    count,
		CreatedAt:      g.CreatedAt,
		UpdatedAt:      g.UpdatedAt,
		ImageURL:       ImageURLFor(g.ImageID),
	}
}

// --- /api/v1/organizations/{org_id}/groups (org member / org admin) --------

// GET /api/v1/organizations/{org_id}/groups (OrgMemberOnly)
func (s *Server) handleListOrganizationGroups(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), orgID); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	q := r.URL.Query()
	filter := group.ListFilter{
		OrganizationIDs: []uuid.UUID{orgID},
		Search:          strings.TrimSpace(q.Get("q")),
		PageSize:        100,
	}
	out, err := s.groups.ListGroups(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	resp := dto.ListGroupsResponse{Items: make([]dto.GroupResponse, 0, len(out))}
	for _, g := range out {
		resp.Items = append(resp.Items, groupResponse(g.Group, g.DeviceCount))
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/v1/organizations/{org_id}/groups (OrgAdminOnly)
func (s *Server) handleCreateOrganizationGroup(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), orgID); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	var req dto.CreateGroupRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	var createdBy *uuid.UUID
	if u, ok := userFromContext(r.Context()); ok {
		id := u.ID
		createdBy = &id
	}
	created, err := s.groups.CreateGroup(r.Context(), group.Group{
		OrganizationID: orgID,
		Name:           strings.TrimSpace(req.Name),
		Description:    req.Description,
		CreatedBy:      createdBy,
	})
	if err != nil {
		writeGroupError(w, r, err)
		return
	}
	s.recordGroupEvent(r, audit.ActionGroupCreate, created.ID, created.OrganizationID, created.Name, map[string]any{
		"organization_id": orgID.String(),
	})
	writeJSON(w, http.StatusCreated, groupResponse(created, 0))
}

// --- /api/v1/groups/{id} (OrgMemberOnly / OrgAdminOnly via group→org) -----

// GET /api/v1/groups/{id} (OrgMemberOnly resolved via group's org)
func (s *Server) handleGetGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := groupIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "group not found")
		return
	}
	g, err := s.groups.GetGroup(r.Context(), id)
	if err != nil {
		writeGroupError(w, r, err)
		return
	}
	count := 0
	if summaries, err := s.groups.ListGroups(r.Context(), group.ListFilter{
		OrganizationIDs: []uuid.UUID{g.OrganizationID},
		PageSize:        1000,
	}); err == nil {
		for _, s := range summaries {
			if s.ID == g.ID {
				count = s.DeviceCount
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, groupResponse(g, count))
}

// PATCH /api/v1/groups/{id} (OrgAdminOnly)
func (s *Server) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := groupIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "group not found")
		return
	}
	var req dto.UpdateGroupRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	current, err := s.groups.GetGroup(r.Context(), id)
	if err != nil {
		writeGroupError(w, r, err)
		return
	}
	if req.Name != nil {
		current.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		current.Description = *req.Description
	}
	updated, err := s.groups.UpdateGroup(r.Context(), current)
	if err != nil {
		writeGroupError(w, r, err)
		return
	}
	s.recordGroupEvent(r, audit.ActionGroupUpdate, updated.ID, updated.OrganizationID, updated.Name, map[string]any{
		"organization_id": updated.OrganizationID.String(),
	})
	writeJSON(w, http.StatusOK, groupResponse(updated, 0))
}

// DELETE /api/v1/groups/{id} (OrgAdminOnly)
func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := groupIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "group not found")
		return
	}
	prev, err := s.groups.GetGroup(r.Context(), id)
	if err != nil {
		writeGroupError(w, r, err)
		return
	}
	if err := s.groups.DeleteGroup(r.Context(), id); err != nil {
		writeGroupError(w, r, err)
		return
	}
	s.recordGroupEvent(r, audit.ActionGroupDelete, prev.ID, prev.OrganizationID, prev.Name, map[string]any{
		"organization_id": prev.OrganizationID.String(),
	})
	w.WriteHeader(http.StatusNoContent)
}

// --- /api/v1/groups/{id}/devices ------------------------------------------

// GET /api/v1/groups/{id}/devices (OrgMemberOnly)
func (s *Server) handleListGroupDevices(w http.ResponseWriter, r *http.Request) {
	id, ok := groupIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "group not found")
		return
	}
	if _, err := s.groups.GetGroup(r.Context(), id); err != nil {
		writeGroupError(w, r, err)
		return
	}
	q := r.URL.Query()
	page := pagination.PageRequest{
		Cursor:   q.Get("cursor"),
		PageSize: 50,
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "page_size: must be an integer")
			return
		}
		page.PageSize = n
	}
	mp, err := s.groups.ListMembers(r.Context(), id, page)
	if err != nil {
		writeGroupError(w, r, err)
		return
	}
	deviceIDs := make([]uuid.UUID, 0, len(mp.Items))
	for _, m := range mp.Items {
		deviceIDs = append(deviceIDs, m.DeviceID)
	}
	devs := make([]device.Device, 0, len(deviceIDs))
	for _, devID := range deviceIDs {
		d, err := s.devices.Get(r.Context(), devID)
		if err != nil {
			// FK keeps these in sync; missing means a concurrent
			// delete. Skip silently.
			continue
		}
		devs = append(devs, d)
	}
	groupsByDevice := s.lookupGroupsForDevices(r, devs)
	items := make([]dto.DeviceItem, 0, len(devs))
	for _, d := range devs {
		// OrgMember-gated route: use the end-user-safe projection so
		// claim_key never leaks to non-admins. Admin-only handlers use
		// deviceItemForAdmin.
		item := deviceItemFromDomain(d)
		item.Groups = groupsByDevice[d.ID]
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, dto.ListDevicesResponse{
		Items:      items,
		NextCursor: mp.NextCursor,
	})
}

// POST /api/v1/groups/{id}/devices/{device_id} (OrgAdminOnly)
func (s *Server) handleAddGroupMember(w http.ResponseWriter, r *http.Request) {
	groupID, ok := groupIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "group not found")
		return
	}
	deviceID, ok := userIDFromURL(r, "device_id")
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid device id")
		return
	}
	actor, _ := userFromContext(r.Context())
	actorID := actor.ID
	if _, err := s.groups.AddMember(r.Context(), groupID, deviceID, &actorID); err != nil {
		writeGroupError(w, r, err)
		return
	}
	orgID, _ := s.groupOrgIDFromURL(r)
	s.recordGroupEvent(r, audit.ActionGroupMemberAdd, groupID, orgID, "", map[string]any{
		"device_id": deviceID.String(),
	})
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/v1/groups/{id}/devices/{device_id} (OrgAdminOnly)
func (s *Server) handleRemoveGroupMember(w http.ResponseWriter, r *http.Request) {
	groupID, ok := groupIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "group not found")
		return
	}
	deviceID, ok := userIDFromURL(r, "device_id")
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid device id")
		return
	}
	orgID, _ := s.groupOrgIDFromURL(r)
	if err := s.groups.RemoveMember(r.Context(), groupID, deviceID); err != nil {
		writeGroupError(w, r, err)
		return
	}
	s.recordGroupEvent(r, audit.ActionGroupMemberRemove, groupID, orgID, "", map[string]any{
		"device_id": deviceID.String(),
	})
	w.WriteHeader(http.StatusNoContent)
}

// --- /api/v1/me/groups ----------------------------------------------------

// GET /api/v1/me/groups (any authenticated)
//
// Returns the groups whose organization the caller is a member of
// (admin or regular member). Regular members see groups as a
// read-only filter source for /me/devices; org admins use this as
// the manage-list landing source.
func (s *Server) handleListMyGroups(w http.ResponseWriter, r *http.Request) {
	u, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	// Platform admins see every group across every org.
	var orgIDs []uuid.UUID
	if u.Role != user.RolePlatformAdmin {
		ids, err := s.authz.VisibleOrgIDs(r.Context(), u.ID)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		orgIDs = ids
		if len(orgIDs) == 0 {
			writeJSON(w, http.StatusOK, dto.ListGroupsResponse{Items: []dto.GroupResponse{}})
			return
		}
	}
	out, err := s.groups.ListGroups(r.Context(), group.ListFilter{
		OrganizationIDs: orgIDs,
		PageSize:        500,
	})
	if err != nil {
		WriteError(w, r, err)
		return
	}
	resp := dto.ListGroupsResponse{Items: make([]dto.GroupResponse, 0, len(out))}
	for _, g := range out {
		resp.Items = append(resp.Items, groupResponse(g.Group, g.DeviceCount))
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- /api/v1/groups/{id}/image (OrgAdminOnly) -----------------------------

func (s *Server) handlePutGroupImage(w http.ResponseWriter, r *http.Request) {
	id, ok := groupIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid group id")
		return
	}
	if _, err := s.groups.GetGroup(r.Context(), id); err != nil {
		writeGroupError(w, r, err)
		return
	}
	img, ok := s.acceptImageUpload(w, r, imageio.AvatarMaxEdge)
	if !ok {
		return
	}
	if err := s.groups.SetImage(r.Context(), id, img.ID); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageEvent(r, audit.ActionGroupImageSet, audit.SubjectGroup, id.String(), img, nil)
	writeJSON(w, http.StatusOK, imageResponseDTO(img))
}

func (s *Server) handleDeleteGroupImage(w http.ResponseWriter, r *http.Request) {
	id, ok := groupIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "invalid group id")
		return
	}
	g, err := s.groups.GetGroup(r.Context(), id)
	if err != nil {
		writeGroupError(w, r, err)
		return
	}
	if g.ImageID == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	previous := *g.ImageID
	if err := s.groups.ClearImage(r.Context(), id); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordImageClear(r, audit.ActionGroupImageClear, audit.SubjectGroup, id.String(), previous)
	w.WriteHeader(http.StatusNoContent)
}

// --- error mapping --------------------------------------------------------

func writeGroupError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, group.ErrNotFound):
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "group not found")
	case errors.Is(err, group.ErrAlreadyExists):
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict, "group with that name already exists in this organization")
	case errors.Is(err, group.ErrAlreadyMember):
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict, "device is already a member of this group")
	case errors.Is(err, group.ErrDeviceOrgMismatch):
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"device is not in the group's organization")
	case errors.Is(err, organization.ErrNotFound):
		// surfaced when the underlying device's org is wrong
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
	default:
		WriteError(w, r, err)
	}
}

// recordGroupMemberAutoRemove emits a group.member.auto_remove
// event when the device-org-change cascade kicks a device out of
// a group. Metadata carries device_id, previous_org_id,
// new_org_id (both nullable), and a stable reason string.
func (s *Server) recordGroupMemberAutoRemove(r *http.Request, groupID, deviceID uuid.UUID, prev, next *uuid.UUID, reason string) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{
		"device_id":       deviceID.String(),
		"previous_org_id": uuidPtrString(prev),
		"new_org_id":      uuidPtrString(next),
		"reason":          reason,
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     audit.ActionGroupMemberAutoRemove,
		Subject:    audit.Subject{Type: audit.SubjectGroup, ID: groupID.String()},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(md, impMD),
		// The group belongs to the device's previous org (a device is
		// only ever in groups of its own org), so stamp with prev.
		OrganizationID: prev,
	})
}

// recordGroupEvent emits a group.* audit event. The label slot
// carries the group's name (for create/update/delete); membership
// events leave it empty and surface the device id via metadata.
func (s *Server) recordGroupEvent(r *http.Request, action string, groupID, orgID uuid.UUID, label string, extra map[string]any) {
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
	org := orgID
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:        actorID,
		ActorEmail:     actorEmail,
		Action:         action,
		Subject:        audit.Subject{Type: audit.SubjectGroup, ID: groupID.String()},
		Severity:       audit.SeverityInfo,
		Metadata:       mergeImpersonationMD(md, impMD),
		OrganizationID: &org,
	})
}
