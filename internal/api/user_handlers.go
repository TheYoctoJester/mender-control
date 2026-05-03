package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/auth"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// GET /api/v1/users (admin)
func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	filter := user.ListFilter{
		Search: q.Get("q"),
		PageRequest: pagination.PageRequest{
			Cursor:  q.Get("cursor"),
			SortBy:  q.Get("sort_by"),
			SortDir: pagination.Direction(q.Get("sort_dir")),
		},
	}
	if v := q.Get("role"); v != "" {
		role := user.Role(v)
		if !role.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "role: must be 'end_user' or 'customer_admin'")
			return
		}
		filter.Role = &role
	}
	if v := q.Get("status"); v != "" {
		status := user.Status(v)
		if !status.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "status: must be 'active' or 'disabled'")
			return
		}
		filter.Status = &status
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, "page_size: must be an integer")
			return
		}
		filter.PageSize = n
	}

	page, err := s.users.List(r.Context(), filter)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	items := make([]dto.ListUserItem, 0, len(page.Items))
	for _, u := range page.Items {
		items = append(items, dto.ListUserItemFromDomain(u))
	}
	writeJSON(w, http.StatusOK, dto.ListUsersResponse{
		Items:      items,
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// POST /api/v1/users (admin)
func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateUserRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity, err.Error())
		return
	}

	password := req.InitialPassword
	if password == "" {
		// Without an initial password we'd send a reset email; that path
		// arrives in slice 1.5+ alongside the password-reset flow. For now
		// admins must supply a password.
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"initial_password is required in slice 1; password-reset email flow follows in a later slice")
		return
	}

	u, err := s.userSvc.Create(r.Context(), user.CreateInput{
		Email:       req.Email,
		DisplayName: req.DisplayName,
		Role:        user.Role(req.Role),
		Password:    password,
	}, s.hasher)
	if err != nil {
		// Map ErrAlreadyExists to 409 conflict per docs/planning/05-api-spec.md §3.2.
		if errors.Is(err, user.ErrAlreadyExists) {
			WriteError(w, r, err)
			return
		}
		WriteError(w, r, err)
		return
	}
	// Auto-add to the Default Organization so a fresh user can
	// see something on /me/devices and is reachable via the
	// org-admin queue. platform_admin → org admin so they can
	// administer the Default Org membership immediately;
	// regular → member. Best-effort: if the membership insert
	// fails we still return the created user (an admin can fix
	// it via the org-members UI), but log the issue.
	if err := s.organizations.AddMember(
		r.Context(), u.ID, organization.DefaultOrganizationID, defaultOrgRoleFor(u.Role),
	); err != nil {
		s.logger.Error("auto-add to default org failed",
			"user_id", u.ID, "err", err)
	}
	s.recordUserCreated(r, u)
	writeJSON(w, http.StatusCreated, dto.CreateUserResponseFromDomain(u))
}

// defaultOrgRoleFor maps a global role to the per-org role a
// freshly-created user should hold in the Default Organization.
// Mirrors the slice-11 backfill: platform_admin → admin so they
// can administer the org from the start; regular → member.
func defaultOrgRoleFor(role user.Role) organization.Role {
	if role == user.RolePlatformAdmin {
		return organization.RoleAdmin
	}
	return organization.RoleMember
}

func (s *Server) recordUserCreated(r *http.Request, created user.User) {
	if s.auditSvc == nil {
		return
	}
	var actorID *uuid.UUID
	var actorEmail string
	if actor, ok := userFromContext(r.Context()); ok {
		id := actor.ID
		actorID = &id
		actorEmail = actor.Email
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     audit.ActionUserCreate,
		Subject:    audit.Subject{Type: audit.SubjectUser, ID: created.ID.String()},
		Severity:   audit.SeverityInfo,
		Metadata: map[string]any{
			"role":         string(created.Role),
			"email":        created.Email,
			"display_name": created.DisplayName,
		},
	})
}

// GET /api/v1/users/{id} (platform_admin)
//
// Single-user fetch for the admin detail page. Returns the same
// shape as the list endpoint's items.
func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUserIDParam(w, r, "id")
	if !ok {
		return
	}
	u, err := s.users.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "user not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.ListUserItemFromDomain(u))
}

// PATCH /api/v1/users/{id} (platform_admin)
//
// Partial update for display_name, role, email, status. Each
// field is optional; nil = leave unchanged. Email change goes
// through the same Update query — uniqueness is enforced by the
// existing unique index on lower(email), surfaced as 409.
//
// Self-edits are *allowed* but the SPA gates them behind a
// confirm dialog (the user picked "allow with confirm step" when
// scoping this slice). The handler does no special-casing on
// self vs. other — admin power is a foot, with a gun.
//
// Status flips emit a separate audit action (user.disable /
// user.enable) so the timeline reads cleanly; everything else
// folds into user.update with diff metadata.
func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUserIDParam(w, r, "id")
	if !ok {
		return
	}
	var req dto.UpdateUserRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	current, err := s.users.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "user not found")
			return
		}
		WriteError(w, r, err)
		return
	}

	// Apply the diff onto a copy. Track which fields actually
	// changed so audit metadata only mentions what moved.
	updated := current
	changes := map[string]any{}
	if req.Email != nil && user.NormalizeEmail(*req.Email) != current.Email {
		updated.Email = user.NormalizeEmail(*req.Email)
		changes["email"] = map[string]any{"from": current.Email, "to": updated.Email}
	}
	if req.DisplayName != nil && *req.DisplayName != current.DisplayName {
		updated.DisplayName = *req.DisplayName
		changes["display_name"] = map[string]any{"from": current.DisplayName, "to": updated.DisplayName}
	}
	if req.Role != nil {
		role := user.Role(*req.Role)
		if !role.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"role: must be 'platform_admin' or 'regular'")
			return
		}
		if role != current.Role {
			updated.Role = role
			changes["role"] = map[string]any{"from": string(current.Role), "to": string(updated.Role)}
		}
	}
	statusChanged := false
	var newStatus user.Status
	if req.Status != nil {
		newStatus = user.Status(*req.Status)
		if !newStatus.Valid() {
			WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
				"status: must be 'active' or 'disabled'")
			return
		}
		if newStatus != current.Status {
			updated.Status = newStatus
			statusChanged = true
		}
	}

	if len(changes) == 0 && !statusChanged {
		// No-op: nothing to write, nothing to audit, return the
		// current row as the response so the SPA can refresh
		// without a separate GET.
		writeJSON(w, http.StatusOK, dto.ListUserItemFromDomain(current))
		return
	}

	// ≥1-active-platform-admin invariant. The system would deadlock
	// if zero platform admins remain (no one to re-promote / re-
	// enable anyone), so refuse changes that would take an admin
	// away from a system that only has them. Two transitions fall
	// under the guard:
	//   - demoting a platform_admin to regular
	//   - disabling an active platform_admin
	// We check by counting the *current* active admin set and
	// asking whether `current` is in it. There is a TOCTOU race with
	// a parallel admin-edit, but the exposure is bounded — the worst
	// case is "two admins demote each other simultaneously and we
	// end up with zero." A future slice can wrap the read+update in
	// a serializable tx; today we accept the race.
	demoting := updated.Role == user.RoleRegular &&
		current.Role == user.RolePlatformAdmin
	disabling := statusChanged && newStatus == user.StatusDisabled &&
		current.Role == user.RolePlatformAdmin && current.Status == user.StatusActive
	if demoting || disabling {
		n, err := s.users.CountActivePlatformAdmins(r.Context())
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if n <= 1 {
			WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
				"cannot remove the last active platform admin from the system")
			return
		}
	}

	if err := s.users.Update(r.Context(), updated); err != nil {
		if errors.Is(err, user.ErrAlreadyExists) {
			WriteSimpleError(w, r, http.StatusConflict, CodeConflict,
				"a user with that email already exists")
			return
		}
		WriteError(w, r, err)
		return
	}

	// If status flipped to disabled, revoke any active sessions
	// (so a logged-in tab can't keep working) and auto-reject any
	// pending claims (so an admin can't accept a claim from a
	// disabled user, writing ownership rows pointing at an account
	// that can't log in to use the device). Best-effort: log and
	// continue on error.
	if statusChanged && newStatus == user.StatusDisabled {
		if err := s.sessions.RevokeForUser(r.Context(), id); err != nil {
			s.logger.Error("revoke sessions on disable failed", "user_id", id, "err", err)
		}
		var by *uuid.UUID
		if actor, ok := userFromContext(r.Context()); ok {
			a := actor.ID
			by = &a
		}
		s.autoRejectClaimsForUser(r, id, claim.ReasonClaimantDisabled, by)
	}

	// Email change moves the login identifier; the cookie remains
	// valid (cookies are opaque), but if the user signs out they
	// would be locked out of their account because they only ever
	// knew the old email. Revoking sessions on email change
	// forces a re-login under the new identifier so the user
	// cannot end up in that state. Best-effort.
	if _, emailChanged := changes["email"]; emailChanged {
		if err := s.sessions.RevokeForUser(r.Context(), id); err != nil {
			s.logger.Error("revoke sessions on email change failed", "user_id", id, "err", err)
		}
	}

	if len(changes) > 0 {
		s.recordUserAudit(r, audit.ActionUserUpdate, updated, map[string]any{
			"changes": changes,
		})
	}
	if statusChanged {
		action := audit.ActionUserEnable
		if newStatus == user.StatusDisabled {
			action = audit.ActionUserDisable
		}
		s.recordUserAudit(r, action, updated, map[string]any{
			"from": string(current.Status),
			"to":   string(newStatus),
		})
	}
	writeJSON(w, http.StatusOK, dto.ListUserItemFromDomain(updated))
}

// POST /api/v1/users/{id}/password (platform_admin)
//
// Admin-side password reset. The admin sets the new password
// directly; the user is expected to communicate it out-of-band.
// v1 has no welcome-email / token-based reset flow.
//
// All active sessions for the target user are revoked so a
// previously-stolen cookie can't keep working past the reset.
func (s *Server) handleResetUserPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUserIDParam(w, r, "id")
	if !ok {
		return
	}
	var req dto.ResetUserPasswordRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	target, err := s.users.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "user not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	hash, err := s.hasher.Hash(req.NewPassword)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := s.users.SetPassword(r.Context(), id, hash); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := s.sessions.RevokeForUser(r.Context(), id); err != nil {
		s.logger.Error("revoke sessions on password reset failed", "user_id", id, "err", err)
	}
	s.recordUserAudit(r, audit.ActionUserPasswordReset, target, nil)
	w.WriteHeader(http.StatusNoContent)
}

// PATCH /api/v1/me (any authenticated user)
//
// Self-service profile edit. Scope is deliberately narrower than
// the admin PATCH: only display_name moves through this path.
// Email changes the login identifier and is admin-only in v1;
// role and status are obviously admin-only.
func (s *Server) handleSelfUpdate(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	var req dto.SelfUpdateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	current, err := s.users.Get(r.Context(), actor.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	updated := current
	changes := map[string]any{}
	if req.DisplayName != nil && *req.DisplayName != current.DisplayName {
		updated.DisplayName = *req.DisplayName
		changes["display_name"] = map[string]any{
			"from": current.DisplayName, "to": updated.DisplayName,
		}
	}
	if len(changes) == 0 {
		writeJSON(w, http.StatusOK, dto.ListUserItemFromDomain(current))
		return
	}
	if err := s.users.Update(r.Context(), updated); err != nil {
		WriteError(w, r, err)
		return
	}
	s.recordUserAudit(r, audit.ActionUserUpdate, updated, map[string]any{
		"changes": changes,
		"self":    true,
	})
	writeJSON(w, http.StatusOK, dto.ListUserItemFromDomain(updated))
}

// POST /api/v1/me/password (any authenticated user)
//
// Self-service password change. Unlike the admin reset, the user
// must supply the current password — guards against a hijacked
// session pivoting to a credential change.
//
// All sessions for the user (including the current one) are
// revoked on success; the user signs back in under the new
// password. The /auth/me caller polling will hit 401 next and
// the SPA bounces to /login.
func (s *Server) handleSelfPassword(w http.ResponseWriter, r *http.Request) {
	actor, ok := userFromContext(r.Context())
	if !ok {
		s.write401(w, r)
		return
	}
	var req dto.SelfPasswordRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	current, err := s.users.Get(r.Context(), actor.ID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := auth.VerifyPassword(current.PasswordHash, req.CurrentPassword); err != nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"current password is incorrect")
		return
	}
	hash, err := s.hasher.Hash(req.NewPassword)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := s.users.SetPassword(r.Context(), actor.ID, hash); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := s.sessions.RevokeForUser(r.Context(), actor.ID); err != nil {
		s.logger.Error("revoke sessions on self password change failed", "user_id", actor.ID, "err", err)
	}
	s.recordUserAudit(r, audit.ActionUserPasswordReset, current, map[string]any{
		"self": true,
	})
	w.WriteHeader(http.StatusNoContent)
}

// recordUserAudit emits a user.* audit event with the actor on
// the request context (typically a platform admin acting on the
// target). Subject is the target user; the supplied metadata
// merges over a base set of (target email + display name) so
// queries can group by target identity without an extra join.
func (s *Server) recordUserAudit(r *http.Request, action string, target user.User, extra map[string]any) {
	if s.auditSvc == nil {
		return
	}
	var actorID *uuid.UUID
	var actorEmail string
	if actor, ok := userFromContext(r.Context()); ok {
		id := actor.ID
		actorID = &id
		actorEmail = actor.Email
	}
	md := map[string]any{
		"target_email":        target.Email,
		"target_display_name": target.DisplayName,
	}
	for k, v := range extra {
		md[k] = v
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     action,
		Subject:    audit.Subject{Type: audit.SubjectUser, ID: target.ID.String()},
		Severity:   audit.SeverityInfo,
		Metadata:   md,
	})
}

// parseUserIDParam pulls a UUID URL param under the supplied key.
// Replicated locally rather than reusing parseDeviceID etc. so the
// 400 error message is user-specific.
func parseUserIDParam(w http.ResponseWriter, r *http.Request, key string) (uuid.UUID, bool) {
	idStr := chi.URLParam(r, key)
	id, err := uuid.Parse(idStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, key+": must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}
