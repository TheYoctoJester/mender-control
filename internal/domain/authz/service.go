package authz

import (
	"context"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// Authorizer answers capability and visibility questions for a given
// user. It is the single entry point the API middleware and handlers
// use; it short-circuits every check for a platform admin (the global
// break-glass identity) before touching the repository, exactly as
// the old PlatformAdminOnly gate did.
type Authorizer struct {
	repo Repository
}

func NewAuthorizer(repo Repository) *Authorizer {
	return &Authorizer{repo: repo}
}

// Can reports whether u may exercise capabilityKey at orgID. Platform
// admins are always allowed. For everyone else the decision cascades
// down the DAG: a grant at orgID or any ancestor suffices.
func (a *Authorizer) Can(ctx context.Context, u user.User, orgID uuid.UUID, capabilityKey string) (bool, error) {
	if u.Role == user.RolePlatformAdmin {
		return true, nil
	}
	return a.repo.HasCapabilityAt(ctx, u.ID, orgID, capabilityKey)
}

// VisibleOrgs returns the organizations whose resources u may see. The
// all return is true for a platform admin, meaning "every org, plus
// uncategorized" -- callers must treat that as an unscoped view and
// ignore the (nil) slice, mirroring the old orgScope.PlatformAdmin
// branch.
func (a *Authorizer) VisibleOrgs(ctx context.Context, u user.User) (orgIDs []uuid.UUID, all bool, err error) {
	if u.Role == user.RolePlatformAdmin {
		return nil, true, nil
	}
	ids, err := a.repo.VisibleOrgIDs(ctx, u.ID)
	if err != nil {
		return nil, false, err
	}
	return ids, false, nil
}

// CanSeeOrg reports whether u may see the resources of orgID. A nil
// orgID ("uncategorized") is visible only to platform admins, matching
// the previous orgScope.containsOrg(nil) behaviour.
func (a *Authorizer) CanSeeOrg(ctx context.Context, u user.User, orgID *uuid.UUID) (bool, error) {
	if u.Role == user.RolePlatformAdmin {
		return true, nil
	}
	if orgID == nil {
		return false, nil
	}
	ids, _, err := a.VisibleOrgs(ctx, u)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if id == *orgID {
			return true, nil
		}
	}
	return false, nil
}
