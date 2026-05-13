package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// claimKeyLength is the byte count for a freshly minted random
// claim key. 4 bytes → 8 hex characters, matching the default
// derived from the first 8 chars of the device UUID. Short enough
// to read off a sticker or screen, long enough that brute force
// against the unique constraint is not a realistic concern in v1.
const claimKeyLength = 4

// generateClaimKey returns a fresh random hex-encoded key of
// claimKeyLength bytes. Crypto-rand because the key is the only
// auth signal for the by-key claim path; math/rand would be
// guessable.
func generateClaimKey() (string, error) {
	buf := make([]byte, claimKeyLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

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

// POST /api/v1/me/claims/by-key
//
// By-key claim: the slice-12.5 replacement for the "pick an
// unowned device from a list and click Claim" flow. The end user
// enters a short key (printed on the device, displayed by the
// manufacturer's docs, etc.); the handler resolves it to exactly
// one device and creates the same pending claim the device-id
// path would have. Admin still confirms via /inbox — by-key is a
// device-resolution shortcut, not an approval bypass.
//
// Platform admins are 422'd off this path for the same reason as
// the device-id path: they have direct-assign powers via POST
// /api/v1/ownerships and the two-person check doesn't apply.
//
// Existence is not disclosed: unknown keys, keys for devices in
// an organization the caller is not a member of, and keys for
// devices that already have an owner all collapse to 404 "no
// device matches that key". An admin who needs to debug a real
// 422 path uses the device-id endpoint.
func (s *Server) handleCreateClaimByKey(w http.ResponseWriter, r *http.Request) {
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

	var req dto.CreateClaimByKeyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	dev, err := s.devices.GetByClaimKey(r.Context(), req.Key)
	if err != nil {
		if errors.Is(err, device.ErrNotFound) {
			// Same wording for every failure below — the API
			// must not let a regular member distinguish "key
			// matches a real device but you can't see it" from
			// "no such key".
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "no device matches that key")
			return
		}
		WriteError(w, r, err)
		return
	}

	// Caller must be a member of the device's organization.
	shared, err := s.usersSharedOrg(r.Context(), actor.ID, []uuid.UUID{dev.OrganizationID})
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if !shared {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "no device matches that key")
		return
	}

	if _, ownErr := s.ownerships.GetActive(r.Context(), dev.ID); ownErr == nil {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "no device matches that key")
		return
	} else if !errors.Is(ownErr, ownership.ErrNotFound) {
		WriteError(w, r, ownErr)
		return
	}

	created, err := s.claims.Create(r.Context(), claim.Claim{
		DeviceID:       dev.ID,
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
		"method":          "by_key",
	})
	writeJSON(w, http.StatusCreated, claimResponse(created, detailFromClaim(created)))
}

// POST /api/v1/devices/{id}/claim-key/regenerate
//
// Admin (or platform admin) rotates the device's claim key. The
// previous key stops working immediately; the response carries
// the new key so the admin can copy it and re-distribute. Audited
// at warning severity since rotation typically follows a leak
// suspicion or a key-already-burned-by-mistake.
//
// Route is gated by OrgAdminOnly via claimOrgIDFromURL; the
// handler can trust the gate and just run.
func (s *Server) handleRegenerateClaimKey(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	deviceID, ok := parseDeviceID(w, r)
	if !ok {
		return
	}
	// Existence + post-mutation response shape.
	dev, err := s.devices.Get(r.Context(), deviceID)
	if err != nil {
		if errors.Is(err, device.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	newKey, err := generateClaimKey()
	if err != nil {
		WriteError(w, r, err)
		return
	}
	persisted, err := s.devices.RegenerateClaimKey(r.Context(), deviceID, newKey)
	if err != nil {
		if errors.Is(err, device.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "device not found")
			return
		}
		WriteError(w, r, err)
		return
	}

	if s.auditSvc != nil {
		actorID, actorEmail, impMD := auditActor(r.Context())
		md := map[string]any{
			"organization_id": dev.OrganizationID.String(),
			"previous_key":    dev.ClaimKey,
		}
		s.auditSvc.Record(r.Context(), audit.Input{
			ActorID:    actorID,
			ActorEmail: actorEmail,
			Action:     audit.ActionClaimKeyRegenerate,
			Subject:    audit.Subject{Type: audit.SubjectDevice, ID: deviceID.String()},
			Severity:   audit.SeverityWarning,
			Metadata:   mergeImpersonationMD(md, impMD),
		})
	}
	// Mark the actor as deliberately used for impersonation
	// attribution — recordClaim already does this in its branch,
	// but this handler builds the audit input directly to keep
	// the dev row's old key in metadata, so reference actor here
	// to satisfy the unused-variable check.
	_ = actor

	writeJSON(w, http.StatusOK, dto.RegenerateClaimKeyResponse{ClaimKey: persisted})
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

// POST /api/v1/claims/{id}/accept
//
// An org admin (or platform admin) accepts a pending claim. The
// transaction does three things atomically: flips the claim to
// "accepted", writes the ownership row, and auto-rejects every
// other pending claim on the device with reason
// "sibling_accepted".
//
// The handler also enforces the no-self-accept rule: the accepter
// cannot be the claimant. Admins who want a device for themselves
// use POST /api/v1/ownerships directly.
func (s *Server) handleAcceptClaim(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	claimID, ok := parseClaimID(w, r)
	if !ok {
		return
	}
	var req dto.ResolveClaimRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	// Pre-fetch for the auth gate + state checks.
	c, err := s.claims.Get(r.Context(), claimID)
	if err != nil {
		if errors.Is(err, claim.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "claim not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	// Authorize FIRST: platform admin OR admin of the claim's org.
	// Non-admins get 404 (not 403) so they can't tell a real claim
	// id from a random one — the route is reachable from the
	// AuthRequired group, no per-route org-admin gate.
	if actor.Role != user.RolePlatformAdmin {
		m, mErr := s.organizations.MembershipFor(r.Context(), actor.ID, c.OrganizationID)
		if mErr != nil || m.Role != organization.RoleAdmin {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "claim not found")
			return
		}
	}
	if c.Status != claim.StatusPending {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"claim is no longer pending")
		return
	}
	if c.ClaimantID == actor.ID {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"you cannot accept your own claim; assign yourself directly via POST /ownerships")
		return
	}

	// Re-validate at accept time: device must still be unassigned
	// (admin might have assigned via the other flow), claimant
	// must still be a member of the org.
	if _, err := s.ownerships.GetActive(r.Context(), c.DeviceID); err == nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"device already has an active owner; refresh and try again")
		return
	} else if !errors.Is(err, ownership.ErrNotFound) {
		WriteError(w, r, err)
		return
	}
	if _, err := s.organizations.MembershipFor(r.Context(), c.ClaimantID, c.OrganizationID); err != nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"claimant is no longer a member of the organization")
		return
	}
	// Claimant must still be active. The disable-cascade auto-
	// rejects pending claims at disable time, but a parallel
	// disable could land between this load and the tx; the check
	// keeps the path safe even if the cascade did not run yet (or
	// if the system was upgraded onto a population of claims that
	// pre-date the cascade).
	claimantUser, err := s.users.Get(r.Context(), c.ClaimantID)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"claimant no longer exists")
			return
		}
		WriteError(w, r, err)
		return
	}
	if claimantUser.Status != user.StatusActive {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"claimant account is disabled; refresh and try again")
		return
	}

	// One transaction across both repos.
	var accepted claim.Claim
	var newOwn ownership.Ownership
	var siblings []claim.Claim
	txErr := s.claimAcceptTx.InAcceptTx(r.Context(), func(claims claim.Repository, ownerships ownership.Repository) error {
		var err error
		accepted, err = claims.Resolve(r.Context(), claimID, claim.StatusAccepted, &actor.ID, req.Note)
		if err != nil {
			return err
		}
		newOwn, err = ownerships.Assign(r.Context(), c.DeviceID, c.ClaimantID, actor.ID, "")
		if err != nil {
			return err
		}
		siblings, err = claims.AutoRejectAllForDevice(r.Context(), c.DeviceID, &actor.ID, claim.ReasonSiblingAccepted)
		return err
	})
	if txErr != nil {
		WriteError(w, r, txErr)
		return
	}

	s.recordClaim(r, audit.ActionClaimAccept, accepted, map[string]any{
		"claim_id":     accepted.ID.String(),
		"claimant_id":  accepted.ClaimantID.String(),
		"ownership_id": newOwn.ID.String(),
	})
	for _, sib := range siblings {
		s.recordClaim(r, audit.ActionClaimAutoReject, sib, map[string]any{
			"claim_id":    sib.ID.String(),
			"claimant_id": sib.ClaimantID.String(),
			"reason":      string(claim.ReasonSiblingAccepted),
		})
	}

	resp := dto.AcceptClaimResponse{
		Claim:     claimResponse(accepted, detailFromClaim(accepted)),
		Ownership: ownershipResponse(newOwn),
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/v1/claims/{id}/reject
func (s *Server) handleRejectClaim(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	claimID, ok := parseClaimID(w, r)
	if !ok {
		return
	}
	var req dto.ResolveClaimRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	c, err := s.claims.Get(r.Context(), claimID)
	if err != nil {
		if errors.Is(err, claim.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "claim not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	// Authorize FIRST so a non-admin caller cannot enumerate
	// claim existence via the 422/403 split. Same pattern as
	// handleAcceptClaim above.
	if actor.Role != user.RolePlatformAdmin {
		m, mErr := s.organizations.MembershipFor(r.Context(), actor.ID, c.OrganizationID)
		if mErr != nil || m.Role != organization.RoleAdmin {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "claim not found")
			return
		}
	}
	if c.Status != claim.StatusPending {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"claim is no longer pending")
		return
	}
	if c.ClaimantID == actor.ID {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"you cannot reject your own claim; cancel it instead via DELETE /devices/{id}/claim")
		return
	}
	rejected, err := s.claims.Resolve(r.Context(), claimID, claim.StatusRejected, &actor.ID, req.Note)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordClaim(r, audit.ActionClaimReject, rejected, map[string]any{
		"claim_id":    rejected.ID.String(),
		"claimant_id": rejected.ClaimantID.String(),
		"reason":      req.Note,
	})
	writeJSON(w, http.StatusOK, claimResponse(rejected, detailFromClaim(rejected)))
}

// parseClaimID extracts the {id} chi parameter as a UUID.
func parseClaimID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "id: must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

// recordClaim emits a claim.* audit event. Subject is the device,
// matching the existing ownership.assign/revoke pattern at
// ownership_handlers.go:221 — the claim id rides in metadata so
// queries can still find it.
func (s *Server) recordClaim(r *http.Request, action string, c claim.Claim, extra map[string]any) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{
		"claim_id":        c.ID.String(),
		"claimant_id":     c.ClaimantID.String(),
		"organization_id": c.OrganizationID.String(),
	}
	for k, v := range extra {
		md[k] = v
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     action,
		Subject:    audit.Subject{Type: audit.SubjectDevice, ID: c.DeviceID.String()},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(md, impMD),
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
