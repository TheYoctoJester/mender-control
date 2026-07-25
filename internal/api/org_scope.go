package api

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// orgScope describes how the calling user is allowed to see /devices
// and similar org-scoped read endpoints.
//
//   - PlatformAdmin: see everything; OrganizationIDs is nil.
//   - OrgAdmins: see only devices in OrganizationIDs (the orgs the
//     user holds organization-admin role in).
//   - Regular: not authorised for these endpoints — Forbidden is true
//     and the caller should 403.
type orgScope struct {
	PlatformAdmin   bool
	Forbidden       bool
	OrganizationIDs []uuid.UUID
}

// resolveOrgScopeFor is resolveOrgScope narrowed to the orgs where the
// caller holds a specific capability (e.g. device:read). This is the
// correct scope for capability-gated list views: a role like Auditor
// that grants only audit:read must NOT widen the device list.
func (s *Server) resolveOrgScopeFor(ctx context.Context, u user.User, capabilityKey string) (orgScope, error) {
	if u.Role == user.RolePlatformAdmin {
		return orgScope{PlatformAdmin: true}, nil
	}
	ids, err := s.authz.VisibleOrgIDsForCapability(ctx, u.ID, capabilityKey)
	if err != nil {
		return orgScope{}, fmt.Errorf("visible org ids for capability: %w", err)
	}
	scope := orgScope{OrganizationIDs: ids}
	if len(ids) == 0 {
		scope.Forbidden = true
	}
	return scope, nil
}

// containsOrg reports whether the scope grants visibility into the
// named org. Platform admins always see, regular users never see (a
// Forbidden scope's OrganizationIDs is empty), org admins see the
// orgs they admin.
//
// A nil orgID means "uncategorized" — only platform admins see
// those devices; org admins do not, since the device isn't in any
// org they manage.
func (s orgScope) containsOrg(id *uuid.UUID) bool {
	if s.PlatformAdmin {
		return true
	}
	if id == nil {
		return false
	}
	for _, oid := range s.OrganizationIDs {
		if oid == *id {
			return true
		}
	}
	return false
}

// actorHasCapAt reports whether the actor may exercise capabilityKey in
// orgID. Platform admins always may (the global break-glass identity);
// otherwise the closure-aware capability check decides. A nil orgID —
// an uncategorized device or otherwise unplaced resource — is
// actionable only by platform admins, since no org role can cascade to
// it. Used by handlers that resolve the org from a request body or a
// fetched entity rather than the URL (where requireCap middleware fits).
func (s *Server) actorHasCapAt(ctx context.Context, actor user.User, orgID *uuid.UUID, capabilityKey string) (bool, error) {
	if actor.Role == user.RolePlatformAdmin {
		return true, nil
	}
	if orgID == nil {
		return false, nil
	}
	ok, err := s.authz.HasCapabilityAt(ctx, actor.ID, *orgID, capabilityKey)
	if err != nil {
		return false, fmt.Errorf("has capability at: %w", err)
	}
	return ok, nil
}

// sharedOrg reports whether the supplied user holds any membership
// in any of the named organizations. The middleware does the
// equivalent for admin checks; this helper is for cross-cutting
// validations like "device D and user U share an org" before we
// allow an ownership assignment.
func (s *Server) usersSharedOrg(ctx context.Context, userID uuid.UUID, orgIDs []uuid.UUID) (bool, error) {
	if len(orgIDs) == 0 {
		return false, nil
	}
	visible, err := s.authz.VisibleOrgIDs(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("visible org ids: %w", err)
	}
	for _, v := range visible {
		for _, oid := range orgIDs {
			if v == oid {
				return true, nil
			}
		}
	}
	return false, nil
}
