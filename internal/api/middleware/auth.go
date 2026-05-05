package middleware

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/auth"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// ResolveFunc resolves a session ID into the session, the EFFECTIVE
// user the request acts as, and (when impersonation is in flight)
// the session-owner user. The auth package's SessionStore is wrapped
// with ResolveWithStore.
type ResolveFunc func(r *http.Request, sessionID string) (user.Session, user.User, *user.User, error)

// ResolveWithStore adapts an *auth.SessionStore into a ResolveFunc.
func ResolveWithStore(store *auth.SessionStore) ResolveFunc {
	return func(r *http.Request, id string) (user.Session, user.User, *user.User, error) {
		got, err := store.Resolve(r.Context(), id)
		if err != nil {
			return user.Session{}, user.User{}, nil, err
		}
		return got.Session, got.EffectiveUser, got.Impersonator, nil
	}
}

// CookieOptions carries the attributes the middleware needs to
// emit a cookie that matches the one set by the login handler. The
// Domain attribute in particular has to match for the browser to
// actually evict the session cookie on the auth-failure clear path
// — clearing with no Domain when the original was set with one
// leaves the cookie in place and produces "phantom session" bug
// reports.
type CookieOptions struct {
	Domain string
	Secure bool
}

// AuthRequired enforces a valid session cookie on every request that reaches
// the wrapped handler. On success the session and user are stored on the
// context (retrievable via Session[user.Session] and User[user.User]). On
// failure the response is a 401 unauthenticated envelope.
func AuthRequired(resolve ResolveFunc, write401 func(http.ResponseWriter, *http.Request), cookieOpts CookieOptions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(auth.CookieName)
			if err != nil || c.Value == "" {
				write401(w, r)
				return
			}
			sess, u, imp, err := resolve(r, c.Value)
			if err != nil {
				if errors.Is(err, user.ErrSessionNotFound) ||
					errors.Is(err, user.ErrSessionExpired) ||
					errors.Is(err, user.ErrDisabled) ||
					errors.Is(err, user.ErrNotFound) {
					clearSessionCookie(w, cookieOpts)
					write401(w, r)
					return
				}
				write401(w, r) // unknown failures also become 401; logged upstream
				return
			}
			ctx := SetSession(r.Context(), sess)
			ctx = SetUser(ctx, u)
			if imp != nil {
				ctx = SetImpersonator(ctx, *imp)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// PlatformAdminOnly enforces that the effective user on the context
// has RolePlatformAdmin. Must be installed AFTER AuthRequired.
func PlatformAdminOnly(write403 func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := User[user.User](r.Context())
			if !ok || u.Role != user.RolePlatformAdmin {
				write403(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// MembershipResolver looks up the calling user's membership in the
// org named by orgID. Returns ErrNotFound when the user is not a
// member. Implementations are expected to wrap an
// organization.Repository.
type MembershipResolver func(ctx context.Context, userID, orgID uuid.UUID) (organization.Member, error)

// MembershipFromRepo adapts an organization.Repository into a
// MembershipResolver. Kept as a separate constructor so middleware
// stays decoupled from the repository concrete type.
func MembershipFromRepo(repo organization.Repository) MembershipResolver {
	return repo.MembershipFor
}

// OrgIDFromRequest pulls a uuid.UUID from a chi URL parameter. The
// returned function is chi-aware via the supplied lookup so the
// middleware can stay independent of chi imports.
type OrgIDFromRequest func(r *http.Request) (uuid.UUID, bool)

// OrgAdminOnly lets the request through iff the effective user is
// either a platform admin or an admin of the org named in the URL.
// Must be installed AFTER AuthRequired.
//
// orgIDFrom returns (uuid.Nil, false) when the URL parameter is
// missing or unparseable; the middleware emits 403 in that case
// (rather than 400) because exposing the difference to an
// unauthorised caller leaks structure.
func OrgAdminOnly(
	resolver MembershipResolver,
	orgIDFrom OrgIDFromRequest,
	write403 func(http.ResponseWriter, *http.Request),
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := User[user.User](r.Context())
			if !ok {
				write403(w, r)
				return
			}
			if u.Role == user.RolePlatformAdmin {
				next.ServeHTTP(w, r)
				return
			}
			orgID, ok := orgIDFrom(r)
			if !ok {
				write403(w, r)
				return
			}
			m, err := resolver(r.Context(), u.ID, orgID)
			if err != nil || m.Role != organization.RoleAdmin {
				write403(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// OrgMemberOnly is the read-side counterpart: lets the request
// through iff the caller is a platform admin or any member of the
// org. Used by GET /organizations/{id} and similar.
func OrgMemberOnly(
	resolver MembershipResolver,
	orgIDFrom OrgIDFromRequest,
	write403 func(http.ResponseWriter, *http.Request),
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := User[user.User](r.Context())
			if !ok {
				write403(w, r)
				return
			}
			if u.Role == user.RolePlatformAdmin {
				next.ServeHTTP(w, r)
				return
			}
			orgID, ok := orgIDFrom(r)
			if !ok {
				write403(w, r)
				return
			}
			if _, err := resolver(r.Context(), u.ID, orgID); err != nil {
				write403(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CSRF enforces the double-submit pattern on state-changing methods. The
// mc_csrf cookie value must match the X-CSRF-Token header. Safe methods
// (GET, HEAD, OPTIONS) and unauthenticated public endpoints are not
// constrained here — the router decides where to mount this middleware.
func CSRF(writeCSRFInvalid func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			c, err := r.Cookie(auth.CSRFCookieName)
			if err != nil || c.Value == "" {
				writeCSRFInvalid(w, r)
				return
			}
			header := r.Header.Get(auth.CSRFHeaderName)
			if err := auth.VerifyCSRFToken(c.Value, header); err != nil {
				writeCSRFInvalid(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isSafeMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

func clearSessionCookie(w http.ResponseWriter, opts CookieOptions) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   opts.Secure,
		SameSite: http.SameSiteStrictMode,
		Domain:   opts.Domain,
	})
}
