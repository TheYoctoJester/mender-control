package api

import (
	"context"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/middleware"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func requestIDFromContext(ctx context.Context) string {
	return middleware.RequestIDFromContext(ctx)
}

func userFromContext(ctx context.Context) (user.User, bool) {
	return middleware.User[user.User](ctx)
}

func sessionFromContext(ctx context.Context) (user.Session, bool) {
	return middleware.Session[user.Session](ctx)
}

func impersonatorFromContext(ctx context.Context) (user.User, bool) {
	return middleware.Impersonator[user.User](ctx)
}

// auditActor resolves the actor identity to record on an audit
// event. When the request is running under impersonation (an admin
// acting as another user) the impersonator is reported as the
// actor and the effective user gets surfaced in the returned
// metadata map. This keeps forensic accountability with the human
// who actually clicked rather than the user account they were
// borrowing — without it, an admin could attribute destructive
// actions to a user they impersonate.
//
// The returned metadata is empty (nil) when no impersonation is
// active; callers can spread it into their own metadata map
// unconditionally.
func auditActor(ctx context.Context) (actorID *uuid.UUID, actorEmail string, impMD map[string]any) {
	actor, ok := userFromContext(ctx)
	if !ok {
		return nil, "", nil
	}
	if imp, ok := impersonatorFromContext(ctx); ok {
		md := map[string]any{
			"effective_user_id":    actor.ID.String(),
			"effective_user_email": actor.Email,
		}
		id := imp.ID
		return &id, imp.Email, md
	}
	id := actor.ID
	return &id, actor.Email, nil
}

// mergeImpersonationMD copies impMD entries into existing without
// overwriting keys the caller already populated. Nil-safe on both
// sides; returns the merged map (which may be the original
// reference when impMD is empty).
func mergeImpersonationMD(existing, impMD map[string]any) map[string]any {
	if len(impMD) == 0 {
		return existing
	}
	if existing == nil {
		existing = make(map[string]any, len(impMD))
	}
	for k, v := range impMD {
		if _, set := existing[k]; !set {
			existing[k] = v
		}
	}
	return existing
}
