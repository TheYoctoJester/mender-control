package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// POST /api/v1/admin/impersonate/{user_id}
//
// Marks the current session as impersonating the target user. The
// admin's session row is unchanged; only the impersonated_user_id
// column flips. After this call /auth/me reports the target user
// (with `impersonator` set) and every other endpoint behaves as
// if the target had logged in directly. PlatformAdminOnly middleware
// applies, so an admin who is already impersonating cannot start
// a new impersonation without stopping first (the effective role
// would be the impersonated regular user → 403).
//
// Refuses to impersonate:
//   - oneself (no-op gibberish)
//   - another platform admin (impersonation is for support
//     scenarios involving regular users; admin↔admin is dangerous)
//   - a disabled user
func (s *Server) handleImpersonate(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "user_id")
	targetID, err := uuid.Parse(idStr)
	if err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidID, "user_id: must be a UUID")
		return
	}

	actor, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}
	if targetID == actor.ID {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"cannot impersonate yourself")
		return
	}

	target, err := s.users.Get(r.Context(), targetID)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "user not found")
			return
		}
		WriteError(w, r, err)
		return
	}
	if target.Role == user.RolePlatformAdmin {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"impersonation of platform_admin users is not allowed")
		return
	}
	if target.Status != user.StatusActive {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"target user is disabled")
		return
	}

	sess, ok := sessionFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}

	id := target.ID
	if err := s.sessions.SetImpersonation(r.Context(), sess.ID, &id); err != nil {
		WriteError(w, r, err)
		return
	}

	s.recordImpersonation(r, "impersonation.start", actor, target)
	writeJSON(w, http.StatusOK, dto.ImpersonationStateResponse{
		Impersonating:        true,
		User:                 dto.UserBriefFromDomain(target),
		Impersonator:         briefIntoPtr(&actor),
		AdminOrganizationIDs: s.adminOrgIDsFor(r, target.ID),
		EffectiveAccess:      s.effAccessFor(r, target.ID),
	})
}

// POST /api/v1/auth/stop-impersonation
//
// Clears the impersonated_user_id on the current session row,
// returning the request's effective identity to the session owner
// (the admin). Mounted in the AuthRequired group, NOT PlatformAdminOnly,
// because while impersonation is active the effective role is the
// impersonated user's; a regular-effective request still needs
// to be able to "step out" of impersonation. The handler is a
// no-op (200 with Impersonating=false) when the session was not
// impersonating.
func (s *Server) handleStopImpersonation(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	}

	if sess.ImpersonatedUserID == nil {
		// Not impersonating; return the current identity as-is so
		// the SPA can refetch /auth/me without surprise.
		me, ok := userFromContext(r.Context())
		if !ok {
			WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
			return
		}
		writeJSON(w, http.StatusOK, dto.ImpersonationStateResponse{
			Impersonating:        false,
			User:                 dto.UserBriefFromDomain(me),
			AdminOrganizationIDs: s.adminOrgIDsFor(r, me.ID),
			EffectiveAccess:      s.effAccessFor(r, me.ID),
		})
		return
	}

	// Capture the impersonator and target before clearing — the
	// audit code wants both, and the response wants the post-stop
	// identity.
	imp, _ := impersonatorFromContext(r.Context())
	target, _ := userFromContext(r.Context())

	if err := s.sessions.SetImpersonation(r.Context(), sess.ID, nil); err != nil {
		WriteError(w, r, err)
		return
	}

	s.recordImpersonation(r, "impersonation.stop", imp, target)
	writeJSON(w, http.StatusOK, dto.ImpersonationStateResponse{
		Impersonating:        false,
		User:                 dto.UserBriefFromDomain(imp),
		AdminOrganizationIDs: s.adminOrgIDsFor(r, imp.ID),
		EffectiveAccess:      s.effAccessFor(r, imp.ID),
	})
}

// effAccessFor is the best-effort effective-capability map for the
// impersonation responses, mirroring adminOrgIDsFor.
func (s *Server) effAccessFor(r *http.Request, userID uuid.UUID) map[string][]string {
	eff, _ := s.effectiveCapabilitiesFor(r.Context(), userID)
	return eff
}

// adminOrgIDsFor mirrors the inline membership lookup in
// handleLogin / handleMe: returns the organization ids the user
// holds the admin role in. Best-effort — a repo failure returns
// an empty slice rather than failing the impersonation call,
// which matches login's existing behaviour.
func (s *Server) adminOrgIDsFor(r *http.Request, userID uuid.UUID) []uuid.UUID {
	if s.organizations == nil {
		return nil
	}
	memberships, err := s.organizations.ListMembershipsForUser(r.Context(), userID)
	if err != nil {
		return nil
	}
	var ids []uuid.UUID
	for _, m := range memberships {
		if m.Role == organization.RoleAdmin {
			ids = append(ids, m.OrganizationID)
		}
	}
	return ids
}

func (s *Server) recordImpersonation(r *http.Request, action string, admin user.User, target user.User) {
	if s.auditSvc == nil {
		return
	}
	id := admin.ID
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    &id,
		ActorEmail: admin.Email,
		Action:     action,
		Subject:    audit.Subject{Type: audit.SubjectUser, ID: target.ID.String()},
		Severity:   audit.SeverityWarning,
		Metadata: map[string]any{
			"target_user_id":    target.ID,
			"target_user_email": target.Email,
		},
	})
}

func briefIntoPtr(u *user.User) *dto.UserBrief {
	if u == nil {
		return nil
	}
	v := dto.UserBriefFromDomain(*u)
	return &v
}
