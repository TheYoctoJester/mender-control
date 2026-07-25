package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/invitation"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// invitationTTL is how long a fresh invitation stays acceptable.
const invitationTTL = 7 * 24 * time.Hour

// roleName resolves a role id to its display name (best-effort; empty
// on lookup failure). Invitations carry a role_id directly now — any of
// the org's roles (defaults or custom), not just admin|member.
func (s *Server) roleName(ctx context.Context, roleID uuid.UUID) string {
	role, err := s.authz.GetRole(ctx, roleID)
	if err != nil {
		return ""
	}
	return role.Name
}

func invitationToDTO(inv invitation.Invitation, roleName, token string) dto.InvitationResponse {
	return dto.InvitationResponse{
		ID:             inv.ID,
		OrganizationID: inv.OrganizationID,
		Email:          inv.Email,
		RoleID:         inv.RoleID,
		RoleName:       roleName,
		Status:         string(inv.Status),
		ExpiresAt:      inv.ExpiresAt,
		CreatedAt:      inv.CreatedAt,
		Token:          token,
	}
}

// newInviteToken returns a random raw token and its SHA-256 hex digest.
func newInviteToken() (raw, hash string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, hashInviteToken(raw), nil
}

func hashInviteToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// POST /api/v1/organizations/{id}/invitations (member:add)
func (s *Server) handleCreateInvitation(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	if _, err := s.organizations.GetOrganization(r.Context(), orgID); err != nil {
		writeOrganizationError(w, r, err)
		return
	}
	var req dto.CreateInvitationRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	// The invited role must be one the org can actually assign: a
	// platform default or one of this org's own custom roles. Anything
	// else (a custom role from another org, an unknown id) is rejected.
	roles, err := s.authz.ListRoles(r.Context(), orgID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	roleName := ""
	for _, role := range roles {
		if role.ID == req.RoleID {
			roleName = role.Name
			break
		}
	}
	if roleName == "" {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"role_id: not a role available to this organization")
		return
	}
	raw, hash, err := newInviteToken()
	if err != nil {
		WriteError(w, r, err)
		return
	}
	inv := invitation.Invitation{
		OrganizationID: orgID,
		Email:          user.NormalizeEmail(req.Email),
		RoleID:         req.RoleID,
		InvitedBy:      actorIDPtr(r.Context()),
		ExpiresAt:      time.Now().UTC().Add(invitationTTL),
	}
	created, err := s.invitations.Create(r.Context(), inv, hash)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgInviteCreate, orgID, "", map[string]any{
		"email":   inv.Email,
		"role_id": req.RoleID.String(),
		"role":    roleName,
	})
	writeJSON(w, http.StatusCreated, invitationToDTO(created, roleName, raw))
}

// GET /api/v1/organizations/{id}/invitations (member:read)
func (s *Server) handleListInvitations(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	invites, err := s.invitations.ListForOrg(r.Context(), orgID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	// Resolve role ids → names once for the whole org's role set.
	nameByRole := map[uuid.UUID]string{}
	if roles, rErr := s.authz.ListRoles(r.Context(), orgID); rErr == nil {
		for _, role := range roles {
			nameByRole[role.ID] = role.Name
		}
	}
	resp := dto.ListInvitationsResponse{Items: make([]dto.InvitationResponse, 0, len(invites))}
	for _, inv := range invites {
		resp.Items = append(resp.Items, invitationToDTO(inv, nameByRole[inv.RoleID], ""))
	}
	writeJSON(w, http.StatusOK, resp)
}

// DELETE /api/v1/organizations/{id}/invitations/{invite_id} (member:add)
func (s *Server) handleRevokeInvitation(w http.ResponseWriter, r *http.Request) {
	orgID, ok := orgIDFromURL(r)
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "organization not found")
		return
	}
	inviteID, ok := userIDFromURL(r, "invite_id")
	if !ok {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "invitation not found")
		return
	}
	if err := s.invitations.Revoke(r.Context(), inviteID, orgID); err != nil {
		if errors.Is(err, invitation.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "invitation not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	s.recordOrganizationEvent(r, audit.ActionOrgInviteRevoke, orgID, "", map[string]any{
		"invitation_id": inviteID.String(),
	})
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/v1/me/invitations (any authenticated)
func (s *Server) handleListMyInvitations(w http.ResponseWriter, r *http.Request) {
	u, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	invites, err := s.invitations.ListPendingForEmail(r.Context(), u.Email)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	resp := dto.MyInvitationsResponse{Items: make([]dto.MyInvitationItem, 0, len(invites))}
	for _, inv := range invites {
		name := ""
		if o, oErr := s.organizations.GetOrganization(r.Context(), inv.OrganizationID); oErr == nil {
			name = o.Name
		}
		resp.Items = append(resp.Items, dto.MyInvitationItem{
			ID:               inv.ID,
			OrganizationID:   inv.OrganizationID,
			OrganizationName: name,
			RoleName:         s.roleName(r.Context(), inv.RoleID),
			ExpiresAt:        inv.ExpiresAt,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/v1/invitations/{token}/accept (public; token-authenticated)
//
// Sits outside the auth+CSRF group: possession of the single-use token
// is the credential, mirroring the login endpoint. If the invited
// email has no account yet, a password creates one; an existing
// account is simply added to the org.
func (s *Server) handleAcceptInvitation(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	if token == "" {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "invitation not found")
		return
	}
	var req dto.AcceptInvitationRequest
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			writeDecodeError(w, r, err)
			return
		}
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	inv, err := s.invitations.GetByTokenHash(r.Context(), hashInviteToken(token))
	if err != nil {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "invitation not found or already used")
		return
	}
	if inv.Status != invitation.StatusPending {
		WriteSimpleError(w, r, http.StatusConflict, CodeConflict, "invitation is no longer valid")
		return
	}
	if inv.Expired(time.Now().UTC()) {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity, "invitation has expired")
		return
	}

	// Resolve or create the invited account.
	accountCreated := false
	target, err := s.users.GetByEmail(r.Context(), inv.Email)
	if err != nil {
		if !errors.Is(err, user.ErrNotFound) {
			WriteError(w, r, err)
			return
		}
		if req.Password == "" {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"password is required to create your account")
			return
		}
		displayName := req.DisplayName
		if displayName == "" {
			displayName = inv.Email
		}
		target, err = s.userSvc.Create(r.Context(), user.CreateInput{
			Email:       inv.Email,
			DisplayName: displayName,
			Role:        user.RoleRegular,
			Password:    req.Password,
		}, s.hasher)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		accountCreated = true
	}

	// Grant the invited role. Assign is idempotent (ON CONFLICT), so
	// re-accepting or an already-present role is harmless.
	if err := s.authz.Assign(r.Context(), target.ID, inv.OrganizationID, inv.RoleID, nil); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := s.invitations.MarkAccepted(r.Context(), inv.ID); err != nil {
		WriteError(w, r, err)
		return
	}

	orgName := ""
	if o, oErr := s.organizations.GetOrganization(r.Context(), inv.OrganizationID); oErr == nil {
		orgName = o.Name
	}
	s.recordInviteAccepted(r, inv, target)
	writeJSON(w, http.StatusOK, dto.AcceptInvitationResponse{
		OrganizationID:   inv.OrganizationID,
		OrganizationName: orgName,
		AccountCreated:   accountCreated,
	})
}

func (s *Server) recordInviteAccepted(r *http.Request, inv invitation.Invitation, target user.User) {
	if s.auditSvc == nil {
		return
	}
	id := target.ID
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    &id,
		ActorEmail: target.Email,
		Action:     audit.ActionOrgInviteAccept,
		Subject:    audit.Subject{Type: audit.SubjectOrganization, ID: inv.OrganizationID.String()},
		Severity:   audit.SeverityInfo,
		Metadata: map[string]any{
			"invitation_id": inv.ID.String(),
			"user_id":       target.ID.String(),
		},
	})
}
