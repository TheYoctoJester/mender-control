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

// resolveOrgScope computes the set of orgs whose resources the caller
// may see. Under the capability model this is the caller's visible-org
// set: the orgs of every role assignment plus all their descendants
// (resources roll up the DAG). A caller with no assignments is
// Forbidden. Computed once per request; downstream handlers reuse the
// result rather than re-querying.
func (s *Server) resolveOrgScope(ctx context.Context, u user.User) (orgScope, error) {
	if u.Role == user.RolePlatformAdmin {
		return orgScope{PlatformAdmin: true}, nil
	}
	ids, err := s.authz.VisibleOrgIDs(ctx, u.ID)
	if err != nil {
		return orgScope{}, fmt.Errorf("visible org ids: %w", err)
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
