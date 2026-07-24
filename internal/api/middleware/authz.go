package middleware

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// CapabilityChecker reports whether the given user holds capability at
// the named org, evaluated over the organization DAG (a grant at an
// ancestor-or-self applies). Implementations wrap
// authz.Repository.HasCapabilityAt. The platform-admin short-circuit
// lives in the middleware, not here, mirroring the old OrgAdminOnly.
type CapabilityChecker func(ctx context.Context, userID, orgID uuid.UUID, capability string) (bool, error)

// RequireCapability lets the request through iff the effective user is
// a platform admin OR holds capability at the org named in the URL.
// Must be installed AFTER AuthRequired.
//
// orgIDFrom returns (uuid.Nil, false) when the URL parameter is
// missing or unparseable; the middleware emits 403 in that case
// (rather than 400) because exposing the difference to an unauthorised
// caller leaks structure — same rationale as the old OrgAdminOnly.
func RequireCapability(
	check CapabilityChecker,
	capability string,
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
			allowed, err := check(r.Context(), u.ID, orgID, capability)
			if err != nil || !allowed {
				write403(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
