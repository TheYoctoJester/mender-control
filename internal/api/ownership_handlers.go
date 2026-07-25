package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// POST /api/v1/ownerships (admin)
//
// Assigns a device to an end user. By default a 409 is returned if the
// device already has an active owner; the caller can pass
// reassign=true in the request body to perform an atomic
// unassign-then-assign instead.
func (s *Server) handleAssignOwnership(w http.ResponseWriter, r *http.Request) {
	var req dto.AssignOwnershipRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	// The owner must be an active end-user.
	owner, err := s.users.Get(r.Context(), req.OwnerID)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"owner_id: user not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	// Both platform_admin and regular roles are valid owners — see
	// the 04-domain-model.md §4.2 inline revision dated 2026-05-01.
	// We still bounce disabled accounts; the FK on the ownerships
	// table doesn't care about role, so the only operational check
	// left here is "is this user actually allowed to act?".
	if owner.Status != user.StatusActive {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"owner_id: user is disabled")
		return
	}

	// Verify the device exists in the cache, and pull its org.
	dev, err := s.devices.Get(r.Context(), req.DeviceID)
	if err != nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"device_id: device not in local cache (run a sync first)")
		return
	}

	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	// ownership:manage on the device's org (platform admins bypass;
	// uncategorized devices are platform-admin-only).
	if allowed, err := s.actorHasCapAt(r.Context(), actor, dev.OrganizationID, authz.CapOwnershipManage); err != nil {
		WriteError(w, r, err)
		return
	} else if !allowed {
		s.write403(w, r)
		return
	}

	// Slice-11 cross-org guard: when the device is placed in an
	// organization, the owner must be a member of it. The guard
	// doesn't apply to uncategorized devices — placement and
	// ownership are orthogonal axes, and a platform admin
	// assigning an owner to an unplaced device doesn't introduce
	// any cross-org leak.
	if dev.OrganizationID != nil {
		shared, err := s.usersSharedOrg(r.Context(), owner.ID, []uuid.UUID{*dev.OrganizationID})
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if !shared {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"owner_id: user is not a member of the device's organization")
			return
		}
	}

	var (
		o     ownership.Ownership
		opErr error
	)
	if req.Reassign {
		o, opErr = s.ownerships.Reassign(r.Context(), req.DeviceID, req.OwnerID, actor.ID, req.Notes)
	} else {
		o, opErr = s.ownerships.Assign(r.Context(), req.DeviceID, req.OwnerID, actor.ID, req.Notes)
	}
	if opErr != nil {
		if errors.Is(opErr, ownership.ErrDeviceAlreadyOwned) {
			WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
				"device already has an active owner; pass reassign=true to replace")
			return
		}
		WriteError(w, r, opErr)
		return
	}

	s.recordOwnership(r, "ownership.assign", o, req.Reassign, dev.OrganizationID)

	// Slice 12: a direct ownership assign invalidates every
	// pending claim for the device — those claimants no longer
	// have something to claim.
	s.autoRejectClaimsForDevice(r, req.DeviceID, claim.ReasonDeviceAssigned, &actor.ID)

	writeJSON(w, http.StatusCreated, ownershipResponse(o))
}

// autoRejectClaimsForDevice runs the cascade and emits a per-row
// claim.auto_reject audit event. Idempotent: if no pending claim
// exists, the underlying call is a no-op and we emit nothing.
func (s *Server) autoRejectClaimsForDevice(r *http.Request, deviceID uuid.UUID, reason claim.AutoRejectReason, by *uuid.UUID) {
	if s.claims == nil {
		return
	}
	rejected, err := s.claims.AutoRejectAllForDevice(r.Context(), deviceID, by, reason)
	if err != nil {
		// Best-effort: log via the audit subsystem (the claim
		// rows simply remain pending, which the accept-time
		// re-validation will catch). Emit nothing to avoid
		// half-state in the audit log.
		s.logger.Error("auto-reject claims for device failed", "device_id", deviceID, "err", err)
		return
	}
	for _, c := range rejected {
		s.recordClaim(r, audit.ActionClaimAutoReject, c, map[string]any{
			"claim_id":    c.ID.String(),
			"claimant_id": c.ClaimantID.String(),
			"reason":      string(reason),
		})
	}
}

// autoRejectClaimsForUserInOrg runs the cascade for the
// "member-removed-from-org" trigger.
func (s *Server) autoRejectClaimsForUserInOrg(r *http.Request, userID, orgID uuid.UUID, reason claim.AutoRejectReason, by *uuid.UUID) {
	if s.claims == nil {
		return
	}
	rejected, err := s.claims.AutoRejectForUserInOrg(r.Context(), userID, orgID, by, reason)
	if err != nil {
		s.logger.Error("auto-reject claims for user in org failed", "user_id", userID, "org_id", orgID, "err", err)
		return
	}
	for _, c := range rejected {
		s.recordClaim(r, audit.ActionClaimAutoReject, c, map[string]any{
			"claim_id":    c.ID.String(),
			"claimant_id": c.ClaimantID.String(),
			"reason":      string(reason),
		})
	}
}

// autoRejectClaimsForUser runs the cascade for the "user disabled"
// trigger. Pending claims by a disabled user can never be accepted
// (the user couldn't log in to use the device), so the cascade
// clears them at disable time. Cross-org: a user might be a member
// of several orgs and have pending claims in any of them.
func (s *Server) autoRejectClaimsForUser(r *http.Request, userID uuid.UUID, reason claim.AutoRejectReason, by *uuid.UUID) {
	if s.claims == nil {
		return
	}
	rejected, err := s.claims.AutoRejectAllForUser(r.Context(), userID, by, reason)
	if err != nil {
		s.logger.Error("auto-reject claims for user failed", "user_id", userID, "err", err)
		return
	}
	for _, c := range rejected {
		s.recordClaim(r, audit.ActionClaimAutoReject, c, map[string]any{
			"claim_id":    c.ID.String(),
			"claimant_id": c.ClaimantID.String(),
			"reason":      string(reason),
		})
	}
}

// DELETE /api/v1/ownerships/by-device/{device_id} (admin)
//
// Unassigns the active ownership of the given device, if any. 404 if
// the device has no active owner.
func (s *Server) handleUnassignOwnership(w http.ResponseWriter, r *http.Request) {
	deviceIDStr := chi.URLParam(r, "device_id")
	deviceID, err := uuid.Parse(deviceIDStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "device_id: must be a UUID")
		return
	}

	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}

	// Authorize against the device's org before disclosing anything
	// about its ownership state. ownership:manage cascades; platform
	// admins bypass; uncategorized devices are platform-admin-only.
	dev, err := s.devices.Get(r.Context(), deviceID)
	if err != nil {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
		return
	}
	if allowed, err := s.actorHasCapAt(r.Context(), actor, dev.OrganizationID, authz.CapOwnershipManage); err != nil {
		WriteError(w, r, err)
		return
	} else if !allowed {
		s.write403(w, r)
		return
	}

	// Capture the active row before unassigning so the audit metadata
	// can name the previous owner.
	prev, getErr := s.ownerships.GetActive(r.Context(), deviceID)
	if errors.Is(getErr, ownership.ErrNotFound) {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
			"device has no active owner")
		return
	}
	if getErr != nil {
		WriteError(w, r, getErr)
		return
	}

	if err := s.ownerships.Unassign(r.Context(), deviceID, actor.ID); err != nil {
		if errors.Is(err, ownership.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
				"device has no active owner")
			return
		}
		WriteError(w, r, err)
		return
	}

	s.recordOwnership(r, "ownership.revoke", prev, false, dev.OrganizationID)
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/v1/me/devices (any authenticated user)
//
// Strictly owner-scoped: the caller sees only devices for which
// they hold an active ownership row. Org-peer visibility (the
// "discover the org's unowned pool" half added in slice 11) was
// removed alongside the by-key claim flow — unowned devices are
// no longer browsable, and a user gains ownership by submitting
// the device's claim key.
//
// Filter shape (status / device_type / q / cursor / page_size)
// matches GET /api/v1/devices so the SPA's query hooks stay
// indistinguishable from the admin variant.
func (s *Server) handleListMyDevices(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	filter, ok := parseDeviceFilter(w, r)
	if !ok {
		return
	}

	page, err := s.devices.ListMine(r.Context(), actor.ID, filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items := make([]dto.DeviceItem, 0, len(page.Items))
	groupsByDevice := s.lookupGroupsForDevices(r, page.Items)
	for _, d := range page.Items {
		item := deviceItemFromDomain(d)
		item.Groups = groupsByDevice[d.ID]
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, dto.ListDevicesResponse{
		Items:      items,
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

func ownershipResponse(o ownership.Ownership) dto.OwnershipResponse {
	return dto.OwnershipResponse{
		ID:           o.ID,
		DeviceID:     o.DeviceID,
		OwnerID:      o.OwnerID,
		AssignedAt:   o.AssignedAt,
		AssignedBy:   o.AssignedBy,
		UnassignedAt: o.UnassignedAt,
		UnassignedBy: o.UnassignedBy,
		Notes:        o.Notes,
	}
}

func (s *Server) recordOwnership(r *http.Request, action string, o ownership.Ownership, reassigned bool, orgID *uuid.UUID) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{
		"ownership_id": o.ID,
		"owner_id":     o.OwnerID,
		"reassigned":   reassigned,
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:        actorID,
		ActorEmail:     actorEmail,
		Action:         action,
		Subject:        audit.Subject{Type: audit.SubjectDevice, ID: o.DeviceID.String()},
		Severity:       audit.SeverityInfo,
		Metadata:       mergeImpersonationMD(md, impMD),
		OrganizationID: orgID,
	})
}
