package api

import (
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/auth"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// POST /api/v1/auth/login (public)
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req dto.LoginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	ip := clientIP(r)
	u, err := s.identity.Authenticate(r.Context(), user.Credentials{
		Email:    req.Email,
		Password: req.Password,
	})
	if err != nil {
		s.recordLoginFailed(r, user.NormalizeEmail(req.Email), ip)
		WriteError(w, r, err)
		return
	}

	sess, err := s.sessions.Issue(r.Context(), u.ID, auth.IssueOptions{
		RememberMe: req.RememberMe,
		IPAddr:     ip,
		UserAgent:  truncate(r.UserAgent(), user.MaxUserAgentLength),
	})
	if err != nil {
		WriteError(w, r, err)
		return
	}

	csrfTok, err := auth.GenerateCSRFToken()
	if err != nil {
		WriteError(w, r, err)
		return
	}

	s.recordLoginSucceeded(r, u, ip)
	s.setSessionCookies(w, sess, csrfTok)

	// Best-effort: include the caller's admin orgs in the login
	// response so the SPA doesn't need a second /auth/me round-trip
	// to decide which shell to render. A failure here doesn't fail
	// login — the SPA's normal /auth/me bootstrap will still
	// populate the list.
	var adminOrgIDs []uuid.UUID
	if s.organizations != nil {
		if memberships, mErr := s.organizations.ListMembershipsForUser(r.Context(), u.ID); mErr == nil {
			for _, m := range memberships {
				if m.Role == organization.RoleAdmin {
					adminOrgIDs = append(adminOrgIDs, m.OrganizationID)
				}
			}
		}
	}
	eff, _ := s.effectiveCapabilitiesFor(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, dto.LoginResponse{
		User:                 dto.UserBriefFromDomain(u),
		AdminOrganizationIDs: adminOrgIDs,
		EffectiveAccess:      eff,
	})
}

// POST /api/v1/auth/logout (user)
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	sess, ok := sessionFromContext(r.Context())
	if !ok {
		writeNoContent(w)
		return
	}
	if err := s.sessions.Revoke(r.Context(), sess.ID); err != nil {
		WriteError(w, r, err)
		return
	}
	if u, ok := userFromContext(r.Context()); ok {
		s.recordLogout(r, u)
	}
	s.clearSessionCookies(w)
	writeNoContent(w)
}

// GET /api/v1/auth/me (user)
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u, ok := userFromContext(r.Context())
	if !ok {
		WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "no session")
		return
	}
	resp := dto.MeResponseFromDomain(u)
	if imp, ok := impersonatorFromContext(r.Context()); ok {
		brief := dto.UserBriefFromDomain(imp)
		resp.Impersonator = &brief
	}
	// Slice 11: surface the caller's admin orgs so the SPA can
	// render the admin shell for org admins (regular users with
	// at least one admin membership) without a second round-trip.
	if s.organizations != nil {
		memberships, err := s.organizations.ListMembershipsForUser(r.Context(), u.ID)
		if err == nil {
			for _, m := range memberships {
				if m.Role == organization.RoleAdmin {
					resp.AdminOrganizationIDs = append(resp.AdminOrganizationIDs, m.OrganizationID)
				}
			}
		}
	}
	resp.EffectiveAccess, _ = s.effectiveCapabilitiesFor(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/v1/auth/csrf (user)
func (s *Server) handleCSRF(w http.ResponseWriter, r *http.Request) {
	tok, err := auth.GenerateCSRFToken()
	if err != nil {
		WriteError(w, r, err)
		return
	}
	s.setCSRFCookie(w, tok)
	writeJSON(w, http.StatusOK, dto.CSRFResponse{CSRFToken: tok})
}

// --- cookie helpers ---------------------------------------------------------

func (s *Server) setSessionCookies(w http.ResponseWriter, sess user.Session, csrfTok string) {
	maxAge := int(time.Until(sess.ExpiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    sess.ID,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.cfg.Auth.CookieSecure,
		SameSite: http.SameSiteStrictMode,
		Domain:   s.cfg.Auth.CookieDomain,
	})
	s.setCSRFCookie(w, csrfTok)
}

func (s *Server) setCSRFCookie(w http.ResponseWriter, tok string) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CSRFCookieName,
		Value:    tok,
		Path:     "/",
		HttpOnly: false, // SPA needs to read this and echo in X-CSRF-Token
		Secure:   s.cfg.Auth.CookieSecure,
		SameSite: http.SameSiteStrictMode,
		Domain:   s.cfg.Auth.CookieDomain,
	})
}

func (s *Server) clearSessionCookies(w http.ResponseWriter) {
	for _, name := range []string{auth.CookieName, auth.CSRFCookieName} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: name == auth.CookieName,
			Secure:   s.cfg.Auth.CookieSecure,
			SameSite: http.SameSiteStrictMode,
			Domain:   s.cfg.Auth.CookieDomain,
		})
	}
}

// clientIP returns the request's client IP, preferring X-Forwarded-For when
// the request came through a trusted proxy. For slice 1 we trust the
// transport-level RemoteAddr; reverse-proxy header handling is a v1.5
// concern.
func clientIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil
	}
	return net.ParseIP(host)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// --- audit emission --------------------------------------------------------

func (s *Server) recordLoginSucceeded(r *http.Request, u user.User, ip net.IP) {
	if s.auditSvc == nil {
		return
	}
	id := u.ID
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    &id,
		ActorEmail: u.Email,
		Action:     audit.ActionUserLogin,
		Subject:    audit.Subject{Type: audit.SubjectUser, ID: u.ID.String()},
		Severity:   audit.SeverityInfo,
		Metadata: map[string]any{
			"remote_addr": ipString(ip),
			"user_agent":  truncate(r.UserAgent(), user.MaxUserAgentLength),
		},
	})
}

func (s *Server) recordLoginFailed(r *http.Request, emailAttempted string, ip net.IP) {
	if s.auditSvc == nil {
		return
	}
	subjectID := emailAttempted
	if subjectID == "" {
		subjectID = "unknown"
	}
	if len(subjectID) > audit.MaxSubjectIDLength {
		subjectID = subjectID[:audit.MaxSubjectIDLength]
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		Action:   audit.ActionUserLoginFailed,
		Subject:  audit.Subject{Type: audit.SubjectSystem, ID: subjectID},
		Severity: audit.SeverityWarning,
		Metadata: map[string]any{
			"email_attempted": emailAttempted,
			"remote_addr":     ipString(ip),
			"user_agent":      truncate(r.UserAgent(), user.MaxUserAgentLength),
		},
	})
}

func (s *Server) recordLogout(r *http.Request, u user.User) {
	if s.auditSvc == nil {
		return
	}
	// auditActor() so an admin who logs out while impersonating
	// gets the logout attributed to themselves with effective_user
	// pinned in metadata, not to the impersonated user.
	actorID, actorEmail, impMD := auditActor(r.Context())
	if actorID == nil {
		// Fall back to the supplied user when no context actor
		// is set (defensive; the caller already pulled it).
		id := u.ID
		actorID = &id
		actorEmail = u.Email
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     audit.ActionUserLogout,
		Subject:    audit.Subject{Type: audit.SubjectUser, ID: u.ID.String()},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(nil, impMD),
	})
}

func ipString(ip net.IP) string {
	if ip == nil {
		return ""
	}
	return ip.String()
}
