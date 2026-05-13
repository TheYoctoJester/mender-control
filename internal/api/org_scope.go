package api

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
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

// resolveOrgScope walks the caller's memberships and decides what
// they can see. It does the lightweight Member listing once per
// request; downstream handlers reuse the result rather than calling
// the repo again.
func (s *Server) resolveOrgScope(ctx context.Context, u user.User) (orgScope, error) {
	if u.Role == user.RolePlatformAdmin {
		return orgScope{PlatformAdmin: true}, nil
	}
	memberships, err := s.organizations.ListMembershipsForUser(ctx, u.ID)
	if err != nil {
		return orgScope{}, fmt.Errorf("list memberships: %w", err)
	}
	scope := orgScope{}
	for _, m := range memberships {
		if m.Role == organization.RoleAdmin {
			scope.OrganizationIDs = append(scope.OrganizationIDs, m.OrganizationID)
		}
	}
	if len(scope.OrganizationIDs) == 0 {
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
	memberships, err := s.organizations.ListMembershipsForUser(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("memberships: %w", err)
	}
	for _, m := range memberships {
		for _, oid := range orgIDs {
			if m.OrganizationID == oid {
				return true, nil
			}
		}
	}
	return false, nil
}
