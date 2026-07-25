package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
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

	// Determine the target org for the claim.
	//
	// - If the device is already in an org, the caller must be a
	//   member of it. Any body-supplied organization_id has to
	//   match (mismatch = 422).
	// - If the device is uncategorized, the caller's memberships
	//   decide: zero memberships → 422 (not in any org); exactly
	//   one → auto-select; multiple → require the caller to
	//   specify organization_id, and that id must be one of
	//   their memberships.
	targetOrgID, errCode, errMsg := s.resolveClaimTargetOrg(r.Context(), actor.ID, dev, req.OrganizationID)
	if errCode != 0 {
		WriteSimpleError(w, r, errCode, CodeUnprocessableEntity, errMsg)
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
		OrganizationID: targetOrgID,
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
	md := map[string]any{
		"claim_id":        created.ID.String(),
		"organization_id": created.OrganizationID.String(),
		"method":          "by_key",
	}
	if dev.OrganizationID == nil {
		md["device_uncategorized_at_submit"] = true
	}
	s.recordClaim(r, audit.ActionClaimCreate, created, md)
	writeJSON(w, http.StatusCreated, claimResponse(created, detailFromClaim(created)))
}

// resolveClaimTargetOrg picks the org id to stamp on a by-key
// claim. Returns (orgID, 0, "") on success; (uuid.Nil, status,
// message) on a user error the handler should surface. The
// returned status is one of http.Status* constants and the
// message goes verbatim to the client.
//
// Existence is partially disclosed here (the 422s tell a caller
// "you matched a key but couldn't claim"); that's intentional
// for the org-pick UX — the alternative (collapse to 404 like
// the device-exists path) would leave the SPA with no way to
// surface "pick an org" guidance.
func (s *Server) resolveClaimTargetOrg(ctx context.Context, claimantID uuid.UUID, dev device.Device, requested *uuid.UUID) (uuid.UUID, int, string) {
	visible, err := s.authz.VisibleOrgIDs(ctx, claimantID)
	if err != nil {
		return uuid.Nil, http.StatusInternalServerError, "memberships lookup failed"
	}
	memberOrgs := make(map[uuid.UUID]struct{}, len(visible))
	for _, oid := range visible {
		memberOrgs[oid] = struct{}{}
	}

	if dev.OrganizationID != nil {
		// Device already placed. Caller must be a member; a body-
		// supplied org_id must match the device's actual org.
		if _, ok := memberOrgs[*dev.OrganizationID]; !ok {
			return uuid.Nil, http.StatusNotFound, "no device matches that key"
		}
		if requested != nil && *requested != *dev.OrganizationID {
			return uuid.Nil, http.StatusUnprocessableEntity,
				"organization_id does not match the device's current organization"
		}
		return *dev.OrganizationID, 0, ""
	}

	// Device is uncategorized — claimant's memberships decide.
	if len(memberOrgs) == 0 {
		return uuid.Nil, http.StatusUnprocessableEntity,
			"your account is not a member of any organization; ask your admin to add you to one first"
	}
	if requested != nil {
		if _, ok := memberOrgs[*requested]; !ok {
			return uuid.Nil, http.StatusUnprocessableEntity,
				"organization_id: you are not a member of that organization"
		}
		return *requested, 0, ""
	}
	if len(memberOrgs) == 1 {
		for id := range memberOrgs {
			return id, 0, ""
		}
	}
	return uuid.Nil, http.StatusUnprocessableEntity,
		"your account is a member of multiple organizations; specify organization_id in the request"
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
			ActorID:        actorID,
			ActorEmail:     actorEmail,
			Action:         audit.ActionClaimKeyRegenerate,
			Subject:        audit.Subject{Type: audit.SubjectDevice, ID: deviceID.String()},
			Severity:       audit.SeverityWarning,
			Metadata:       mergeImpersonationMD(md, impMD),
			OrganizationID: dev.OrganizationID,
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

// DELETE /api/v1/me/claims/{id}
//
// Cancels the caller's own pending claim. The repo's Cancel
// scopes the UPDATE by claimant_id, so an attempt to cancel a
// claim that isn't yours collapses to ErrNotFound — same posture
// as if the row never existed, no existence-disclosure to a
// random caller.
func (s *Server) handleCancelMyClaim(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	claimID, ok := parseClaimID(w, r)
	if !ok {
		return
	}
	cancelled, err := s.claims.Cancel(r.Context(), claimID, actor.ID)
	if err != nil {
		if errors.Is(err, claim.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound,
				"no pending claim with that id")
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
		ok, cErr := s.authz.HasCapabilityAt(r.Context(), actor.ID, c.OrganizationID, authz.CapClaimReview)
		if cErr != nil || !ok {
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
	if ok, cErr := s.authz.HasCapabilityAt(r.Context(), c.ClaimantID, c.OrganizationID, authz.CapDeviceRead); cErr != nil || !ok {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"claimant is no longer a member of the organization")
		return
	}
	// Re-fetch the device to determine whether we need to auto-
	// place it during the accept tx. If the device is in some
	// other org now (admin manually placed it between submit and
	// accept), refuse — the claimant chose a different target and
	// shouldn't be silently routed elsewhere.
	dev, err := s.devices.Get(r.Context(), c.DeviceID)
	if err != nil {
		if errors.Is(err, device.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"device no longer exists in the cache")
			return
		}
		WriteError(w, r, err)
		return
	}
	autoPlace := dev.OrganizationID == nil
	if dev.OrganizationID != nil && *dev.OrganizationID != c.OrganizationID {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"device was placed in a different organization since the claim was submitted; ask the claimant to re-submit")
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

	// One transaction across the three repos. When the device is
	// uncategorized at submit-acceptance time, the same tx also
	// places it into the claim's target org so the three pieces
	// (claim resolved, ownership row, device placement) commit
	// together.
	var accepted claim.Claim
	var newOwn ownership.Ownership
	var siblings []claim.Claim
	txErr := s.claimAcceptTx.InAcceptTx(r.Context(), func(claims claim.Repository, ownerships ownership.Repository, devices device.Repository) error {
		var err error
		accepted, err = claims.Resolve(r.Context(), claimID, claim.StatusAccepted, &actor.ID, req.Note)
		if err != nil {
			return err
		}
		if autoPlace {
			orgID := c.OrganizationID
			if placeErr := devices.SetOrganization(r.Context(), c.DeviceID, &orgID); placeErr != nil {
				return placeErr
			}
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
	if autoPlace {
		orgID := c.OrganizationID
		s.recordDeviceOrgSet(r, c.DeviceID, nil, &orgID, "claim_accept")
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
		ok, cErr := s.authz.HasCapabilityAt(r.Context(), actor.ID, c.OrganizationID, authz.CapClaimReview)
		if cErr != nil || !ok {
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
			"you cannot reject your own claim; cancel it instead via DELETE /api/v1/me/claims/{id}")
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
	claimOrg := c.OrganizationID
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:        actorID,
		ActorEmail:     actorEmail,
		Action:         action,
		Subject:        audit.Subject{Type: audit.SubjectDevice, ID: c.DeviceID.String()},
		Severity:       audit.SeverityInfo,
		Metadata:       mergeImpersonationMD(md, impMD),
		OrganizationID: &claimOrg,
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
	// Uncategorized devices have no org for the OrgAdminOnly
	// middleware to check against — only platform admins can act
	// on them. The middleware has a platform-admin bypass; we
	// return (uuid.Nil, false) so the org check fails for
	// everyone else and the platform-admin bypass remains the
	// only entry point.
	if d.OrganizationID == nil {
		return uuid.Nil, false
	}
	return *d.OrganizationID, true
}
