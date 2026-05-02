package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// claimResponse projects a claim.Detail into the DTO. Where the
// caller has only a claim.Claim (e.g., immediately after Create),
// pass an empty Detail; the handler later fills in the joined
// fields by re-fetching when needed.
func claimResponse(c claim.Claim, d claim.Detail) dto.ClaimResponse {
	resp := dto.ClaimResponse{
		ID:                  c.ID,
		DeviceID:            c.DeviceID,
		OrganizationID:      c.OrganizationID,
		ClaimantID:          c.ClaimantID,
		ClaimantEmail:       d.ClaimantEmail,
		ClaimantDisplayName: d.ClaimantDisplayName,
		DeviceName:          d.DeviceName,
		DeviceType:          d.DeviceType,
		Status:              string(c.Status),
		Note:                c.Note,
		ResolutionNote:      c.ResolutionNote,
		CreatedAt:           c.CreatedAt,
		UpdatedAt:           c.UpdatedAt,
	}
	if c.ResolvedAt != nil {
		t := *c.ResolvedAt
		resp.ResolvedAt = &t
	}
	if c.ResolvedBy != nil {
		v := *c.ResolvedBy
		resp.ResolvedBy = &v
	}
	return resp
}

// detailFromClaim wraps a claim.Claim in a claim.Detail with
// blank join fields. Used by handlers that produce a Claim without
// running the join query (Create, Cancel) when we still want a
// uniform response shape.
func detailFromClaim(c claim.Claim) claim.Detail {
	return claim.Detail{Claim: c}
}

// POST /api/v1/devices/{id}/claim
//
// Any authenticated user who is a regular member of the device's
// organization can create a claim on an unassigned device.
// Platform admins skip this flow (they have direct-assign powers
// via POST /ownerships); the handler 422s their attempt so the
// SPA's button-hiding stays the only source of truth.
func (s *Server) handleCreateClaim(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	if actor.Role == user.RolePlatformAdmin {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"platform admins assign devices directly via POST /api/v1/ownerships; the claim flow is for regular members")
		return
	}

	deviceID, ok := parseDeviceID(w, r)
	if !ok {
		return
	}

	var req dto.CreateClaimRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	dev, err := s.devices.Get(r.Context(), deviceID)
	if err != nil {
		if errors.Is(err, device.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
			return
		}
		WriteError(w, r, err)
		return
	}

	// Caller must be a member of the device's organization. The
	// usersSharedOrg helper returns true iff the caller has any
	// membership in any of the supplied org ids.
	shared, err := s.usersSharedOrg(r.Context(), actor.ID, []uuid.UUID{dev.OrganizationID})
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if !shared {
		// Match the device-detail 404: don't leak existence to
		// non-members.
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
		return
	}

	// The device must not already have an owner.
	if _, err := s.ownerships.GetActive(r.Context(), deviceID); err == nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"device already has an active owner; nothing to claim")
		return
	} else if !errors.Is(err, ownership.ErrNotFound) {
		WriteError(w, r, err)
		return
	}

	created, err := s.claims.Create(r.Context(), claim.Claim{
		DeviceID:       deviceID,
		OrganizationID: dev.OrganizationID,
		ClaimantID:     actor.ID,
		Note:           req.Note,
	})
	if err != nil {
		if errors.Is(err, claim.ErrAlreadyPending) {
			WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
				"you already have a pending claim on this device")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordClaim(r, audit.ActionClaimCreate, created, map[string]any{
		"claim_id":        created.ID.String(),
		"organization_id": created.OrganizationID.String(),
	})
	writeJSON(w, http.StatusCreated, claimResponse(created, detailFromClaim(created)))
}

// DELETE /api/v1/devices/{id}/claim
//
// Cancels the caller's own pending claim on the device. The repo
// scopes the UPDATE by claimant_id, so an attempt to cancel
// someone else's claim collapses to ErrNotFound — same as if the
// row didn't exist.
func (s *Server) handleCancelClaim(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	deviceID, ok := parseDeviceID(w, r)
	if !ok {
		return
	}
	pending, err := s.claims.PendingForUserAndDevice(r.Context(), actor.ID, deviceID)
	if err != nil {
		if errors.Is(err, claim.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
				"no pending claim on this device")
			return
		}
		WriteError(w, r, err)
		return
	}
	cancelled, err := s.claims.Cancel(r.Context(), pending.ID, actor.ID)
	if err != nil {
		if errors.Is(err, claim.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
				"no pending claim on this device")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordClaim(r, audit.ActionClaimCancel, cancelled, map[string]any{
		"claim_id": cancelled.ID.String(),
	})
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/v1/me/claims?include_resolved=true|false
//
// The claimant-side feed. Default (omitted) returns only pending
// claims so the SPA can render the badge counter on /me/devices
// rows; ?include_resolved=true returns the full history.
func (s *Server) handleListMyClaims(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	includeResolved := r.URL.Query().Get("include_resolved") == "true"
	rows, err := s.claims.ListForUser(r.Context(), actor.ID, includeResolved)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	resp := dto.ListClaimsResponse{Items: make([]dto.ClaimResponse, 0, len(rows))}
	for _, d := range rows {
		resp.Items = append(resp.Items, claimResponse(d.Claim, d))
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/devices/{id}/claims
//
// Pending-claim queue for a single device. Visible to platform
// admins and to org admins of the device's organization. The
// outer route gate (OrgAdminOnly via the URL-bound device-id-to-org
// resolver) handles this; the handler just runs the query.
func (s *Server) handleListDeviceClaims(w http.ResponseWriter, r *http.Request) {
	deviceID, ok := parseDeviceID(w, r)
	if !ok {
		return
	}
	// Sanity: confirm device exists; also gives the org admin
	// route gate something to authenticate against.
	if _, err := s.devices.Get(r.Context(), deviceID); err != nil {
		if errors.Is(err, device.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	rows, err := s.claims.ListPendingForDevice(r.Context(), deviceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	resp := dto.ListClaimsResponse{Items: make([]dto.ClaimResponse, 0, len(rows))}
	for _, d := range rows {
		resp.Items = append(resp.Items, claimResponse(d.Claim, d))
	}
	writeJSON(w, http.StatusOK, resp)
}

// recordClaim emits a claim.* audit event. Subject is the device,
// matching the existing ownership.assign/revoke pattern at
// ownership_handlers.go:221 — the claim id rides in metadata so
// queries can still find it.
func (s *Server) recordClaim(r *http.Request, action string, c claim.Claim, extra map[string]any) {
	if s.auditSvc == nil {
		return
	}
	actor, _ := userFromContext(r.Context())
	id := actor.ID
	md := map[string]any{
		"claim_id":     c.ID.String(),
		"claimant_id":  c.ClaimantID.String(),
		"organization": c.OrganizationID.String(),
	}
	for k, v := range extra {
		md[k] = v
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    &id,
		ActorEmail: actor.Email,
		Action:     action,
		Subject:    audit.Subject{Type: audit.SubjectDevice, ID: c.DeviceID.String()},
		Severity:   audit.SeverityInfo,
		Metadata:   md,
	})
}

// claimOrgIDFromURL is the OrgAdminOnly hook for routes whose URL
// param identifies a device (not an org directly). Resolves the
// device's organization_id; the middleware then checks the caller's
// membership in that org.
func (s *Server) claimOrgIDFromURL(r *http.Request) (uuid.UUID, bool) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return uuid.Nil, false
	}
	d, err := s.devices.Get(r.Context(), id)
	if err != nil {
		return uuid.Nil, false
	}
	return d.OrganizationID, true
}
