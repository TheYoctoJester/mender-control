package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// AuthzRepository implements authz.Repository against PostgreSQL. It
// owns every table introduced by the org_dag_rbac migration
// (capabilities, roles, role_capabilities, role_assignments,
// org_edges, org_closure). Multi-step invariants (cycle rejection,
// custom-role scope, effective-admin) are enforced here under a
// transaction, matching the OrganizationRepository style; graph
// mutations additionally take a constant advisory lock so concurrent
// edge writes can neither jointly form a cycle nor race the closure
// maintenance.
type AuthzRepository struct {
	pool *pgxpool.Pool
}

func NewAuthzRepository(pool *pgxpool.Pool) *AuthzRepository {
	return &AuthzRepository{pool: pool}
}

func (r *AuthzRepository) q() *gen.Queries { return gen.New(r.pool) }

func (r *AuthzRepository) withTx(ctx context.Context, fn func(*gen.Queries) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(gen.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// --- Capability catalog -----------------------------------------------------

func (r *AuthzRepository) ListCapabilities(ctx context.Context) ([]authz.Capability, error) {
	rows, err := r.q().ListCapabilities(ctx)
	if err != nil {
		return nil, fmt.Errorf("list capabilities: %w", err)
	}
	out := make([]authz.Capability, 0, len(rows))
	for _, row := range rows {
		out = append(out, authz.Capability{
			ID:          row.ID,
			Resource:    row.Resource,
			Action:      row.Action,
			Key:         deref(row.Key),
			Description: row.Description,
		})
	}
	return out, nil
}

// --- Roles ------------------------------------------------------------------

func (r *AuthzRepository) GetRole(ctx context.Context, id uuid.UUID) (authz.Role, error) {
	row, err := r.q().GetRole(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return authz.Role{}, authz.ErrRoleNotFound
		}
		return authz.Role{}, fmt.Errorf("get role: %w", err)
	}
	role := roleFromGen(row)
	caps, err := r.q().ListRoleCapabilities(ctx, id)
	if err != nil {
		return authz.Role{}, fmt.Errorf("list role capabilities: %w", err)
	}
	for _, c := range caps {
		role.Capabilities = append(role.Capabilities, authz.Capability{
			ID: c.ID, Resource: c.Resource, Action: c.Action, Key: deref(c.Key), Description: c.Description,
		})
	}
	return role, nil
}

func (r *AuthzRepository) ListRoles(ctx context.Context, orgID uuid.UUID) ([]authz.Role, error) {
	rows, err := r.q().ListRolesForOrg(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	roles := make([]authz.Role, 0, len(rows))
	byID := make(map[uuid.UUID]int, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		byID[row.ID] = len(roles)
		roles = append(roles, roleFromGen(row))
		ids = append(ids, row.ID)
	}
	if len(ids) == 0 {
		return roles, nil
	}
	caps, err := r.q().ListCapabilitiesForRoles(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list capabilities for roles: %w", err)
	}
	for _, c := range caps {
		idx, ok := byID[c.RoleID]
		if !ok {
			continue
		}
		roles[idx].Capabilities = append(roles[idx].Capabilities, authz.Capability{
			ID: c.ID, Resource: c.Resource, Action: c.Action, Key: deref(c.Key), Description: c.Description,
		})
	}
	return roles, nil
}

func (r *AuthzRepository) CreateCustomRole(ctx context.Context, orgID uuid.UUID, key, name, description string, capabilityKeys []string) (authz.Role, error) {
	if err := r.validateCapabilityKeys(ctx, capabilityKeys); err != nil {
		return authz.Role{}, err
	}
	var created gen.Role
	err := r.withTx(ctx, func(q *gen.Queries) error {
		var cerr error
		created, cerr = q.CreateCustomRole(ctx, gen.CreateCustomRoleParams{
			OrgID:       orgID,
			Key:         key,
			Name:        name,
			Description: description,
		})
		if cerr != nil {
			return mapRoleWriteErr(cerr)
		}
		return q.AddRoleCapabilitiesByKeys(ctx, gen.AddRoleCapabilitiesByKeysParams{
			RoleID: created.ID,
			Keys:   capabilityKeys,
		})
	})
	if err != nil {
		return authz.Role{}, err
	}
	return r.GetRole(ctx, created.ID)
}

func (r *AuthzRepository) UpdateCustomRole(ctx context.Context, roleID uuid.UUID, name, description string, capabilityKeys []string) (authz.Role, error) {
	existing, err := r.GetRole(ctx, roleID)
	if err != nil {
		return authz.Role{}, err
	}
	if existing.IsDefault {
		return authz.Role{}, authz.ErrRoleImmutable
	}
	if err := r.validateCapabilityKeys(ctx, capabilityKeys); err != nil {
		return authz.Role{}, err
	}
	err = r.withTx(ctx, func(q *gen.Queries) error {
		if _, uerr := q.UpdateCustomRole(ctx, gen.UpdateCustomRoleParams{
			ID:          roleID,
			Name:        name,
			Description: description,
		}); uerr != nil {
			if errors.Is(uerr, pgx.ErrNoRows) {
				return authz.ErrRoleNotFound
			}
			return fmt.Errorf("update custom role: %w", uerr)
		}
		if derr := q.DeleteRoleCapabilities(ctx, roleID); derr != nil {
			return fmt.Errorf("clear role capabilities: %w", derr)
		}
		return q.AddRoleCapabilitiesByKeys(ctx, gen.AddRoleCapabilitiesByKeysParams{
			RoleID: roleID,
			Keys:   capabilityKeys,
		})
	})
	if err != nil {
		return authz.Role{}, err
	}
	return r.GetRole(ctx, roleID)
}

func (r *AuthzRepository) DeleteCustomRole(ctx context.Context, roleID uuid.UUID) error {
	existing, err := r.GetRole(ctx, roleID)
	if err != nil {
		return err
	}
	if existing.IsDefault {
		return authz.ErrRoleImmutable
	}
	rows, err := r.q().DeleteCustomRole(ctx, roleID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return authz.ErrRoleInUse
		}
		return fmt.Errorf("delete custom role: %w", err)
	}
	if rows == 0 {
		return authz.ErrRoleNotFound
	}
	return nil
}

// --- Assignments ------------------------------------------------------------

func (r *AuthzRepository) Assign(ctx context.Context, userID, orgID, roleID uuid.UUID, grantedBy *uuid.UUID) error {
	role, err := r.GetRole(ctx, roleID)
	if err != nil {
		return err
	}
	// Custom-role subgraph scope guard: a role owned by org O may only
	// be assigned at O or a descendant of O, so its cascade never
	// escapes O's subgraph. Default roles (OrgID nil) assign anywhere.
	if role.OrgID != nil {
		reachable, rerr := r.q().IsOrgAncestor(ctx, gen.IsOrgAncestorParams{
			AncestorID:   *role.OrgID,
			DescendantID: orgID,
		})
		if rerr != nil {
			return fmt.Errorf("check role scope: %w", rerr)
		}
		if !reachable {
			return authz.ErrRoleOutOfScope
		}
	}
	if err := r.q().InsertAssignment(ctx, gen.InsertAssignmentParams{
		UserID:    userID,
		OrgID:     orgID,
		RoleID:    roleID,
		GrantedBy: grantedBy,
	}); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return fmt.Errorf("assign role: %w", authz.ErrRoleNotFound)
		}
		return fmt.Errorf("assign role: %w", err)
	}
	return nil
}

func (r *AuthzRepository) OrgsStrandedByDisablingUser(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return r.q().OrgsStrandedByDisablingUser(ctx, userID)
}

func (r *AuthzRepository) Unassign(ctx context.Context, userID, orgID, roleID uuid.UUID) error {
	role, err := r.GetRole(ctx, roleID)
	if err != nil {
		return err
	}
	return r.withTx(ctx, func(q *gen.Queries) error {
		var before []uuid.UUID
		if role.IsAdminGrant {
			var berr error
			if before, berr = q.OrgsMissingEffectiveAdmin(ctx, orgID); berr != nil {
				return fmt.Errorf("check effective admins: %w", berr)
			}
		}
		rows, derr := q.DeleteAssignment(ctx, gen.DeleteAssignmentParams{
			UserID: userID,
			OrgID:  orgID,
			RoleID: roleID,
		})
		if derr != nil {
			return fmt.Errorf("unassign role: %w", derr)
		}
		if rows == 0 || !role.IsAdminGrant {
			return nil
		}
		// Removing an admin-grant can strand orgID and its descendants;
		// fail only if the removal *newly* strands an org.
		after, merr := q.OrgsMissingEffectiveAdmin(ctx, orgID)
		if merr != nil {
			return fmt.Errorf("check effective admins: %w", merr)
		}
		if newlyMissingAdmin(before, after) {
			return authz.ErrLastAdmin
		}
		return nil
	})
}

func (r *AuthzRepository) SetMemberRole(ctx context.Context, userID, orgID, roleID uuid.UUID, grantedBy *uuid.UUID) error {
	role, err := r.GetRole(ctx, roleID)
	if err != nil {
		return err
	}
	if role.OrgID != nil {
		reachable, rerr := r.q().IsOrgAncestor(ctx, gen.IsOrgAncestorParams{AncestorID: *role.OrgID, DescendantID: orgID})
		if rerr != nil {
			return fmt.Errorf("check role scope: %w", rerr)
		}
		if !reachable {
			return authz.ErrRoleOutOfScope
		}
	}
	return r.withTx(ctx, func(q *gen.Queries) error {
		before, berr := q.OrgsMissingEffectiveAdmin(ctx, orgID)
		if berr != nil {
			return fmt.Errorf("check effective admins: %w", berr)
		}
		if _, derr := q.DeleteUserAssignmentsInOrg(ctx, gen.DeleteUserAssignmentsInOrgParams{UserID: userID, OrgID: orgID}); derr != nil {
			return fmt.Errorf("clear member assignments: %w", derr)
		}
		if ierr := q.InsertAssignment(ctx, gen.InsertAssignmentParams{UserID: userID, OrgID: orgID, RoleID: roleID, GrantedBy: grantedBy}); ierr != nil {
			return fmt.Errorf("assign member role: %w", ierr)
		}
		after, aerr := q.OrgsMissingEffectiveAdmin(ctx, orgID)
		if aerr != nil {
			return fmt.Errorf("check effective admins: %w", aerr)
		}
		if newlyMissingAdmin(before, after) {
			return authz.ErrLastAdmin
		}
		return nil
	})
}

func (r *AuthzRepository) RemoveOrgMember(ctx context.Context, userID, orgID uuid.UUID) error {
	return r.withTx(ctx, func(q *gen.Queries) error {
		before, berr := q.OrgsMissingEffectiveAdmin(ctx, orgID)
		if berr != nil {
			return fmt.Errorf("check effective admins: %w", berr)
		}
		if _, derr := q.DeleteUserAssignmentsInOrg(ctx, gen.DeleteUserAssignmentsInOrgParams{UserID: userID, OrgID: orgID}); derr != nil {
			return fmt.Errorf("remove member: %w", derr)
		}
		after, aerr := q.OrgsMissingEffectiveAdmin(ctx, orgID)
		if aerr != nil {
			return fmt.Errorf("check effective admins: %w", aerr)
		}
		if newlyMissingAdmin(before, after) {
			return authz.ErrLastAdmin
		}
		return nil
	})
}

// newlyMissingAdmin reports whether the mutation stranded an org that
// previously had an effective admin. It is not a violation for an org
// that already lacked one (a platform-admin-governed org) to still
// lack one afterward.
func newlyMissingAdmin(before, after []uuid.UUID) bool {
	was := make(map[uuid.UUID]struct{}, len(before))
	for _, id := range before {
		was[id] = struct{}{}
	}
	for _, id := range after {
		if _, ok := was[id]; !ok {
			return true
		}
	}
	return false
}

func (r *AuthzRepository) ListAssignmentsForUser(ctx context.Context, userID uuid.UUID) ([]authz.Assignment, error) {
	rows, err := r.q().ListAssignmentsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list assignments for user: %w", err)
	}
	return assignmentsFromGen(rows), nil
}

func (r *AuthzRepository) ListAssignmentsForOrg(ctx context.Context, orgID uuid.UUID) ([]authz.Assignment, error) {
	rows, err := r.q().ListAssignmentsForOrg(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list assignments for org: %w", err)
	}
	return assignmentsFromGen(rows), nil
}

// --- Organization DAG -------------------------------------------------------

func (r *AuthzRepository) SeedOrgClosure(ctx context.Context, orgID uuid.UUID) error {
	if err := r.q().SeedOrgClosureSelf(ctx, orgID); err != nil {
		return fmt.Errorf("seed org closure: %w", err)
	}
	return nil
}

func (r *AuthzRepository) AddEdge(ctx context.Context, parentID, childID uuid.UUID, createdBy *uuid.UUID) error {
	if parentID == childID {
		return authz.ErrWouldCreateCycle
	}
	return r.withTx(ctx, func(q *gen.Queries) error {
		if err := q.LockOrgGraph(ctx); err != nil {
			return fmt.Errorf("lock org graph: %w", err)
		}
		cycle, err := q.EdgeWouldCreateCycle(ctx, gen.EdgeWouldCreateCycleParams{
			ChildID:  childID,
			ParentID: parentID,
		})
		if err != nil {
			return fmt.Errorf("cycle check: %w", err)
		}
		if cycle {
			return authz.ErrWouldCreateCycle
		}
		if err := q.InsertOrgEdge(ctx, gen.InsertOrgEdgeParams{
			ParentID:  parentID,
			ChildID:   childID,
			CreatedBy: createdBy,
		}); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23503" {
				return organizationNotFound(err)
			}
			return fmt.Errorf("insert org edge: %w", err)
		}
		if err := q.InsertEdgeClosure(ctx, gen.InsertEdgeClosureParams{
			ParentID: parentID,
			ChildID:  childID,
		}); err != nil {
			return fmt.Errorf("maintain closure: %w", err)
		}
		return nil
	})
}

func (r *AuthzRepository) RemoveEdge(ctx context.Context, parentID, childID uuid.UUID) error {
	return r.withTx(ctx, func(q *gen.Queries) error {
		if err := q.LockOrgGraph(ctx); err != nil {
			return fmt.Errorf("lock org graph: %w", err)
		}
		// Capture the pre-removal admin state (old closure) so the
		// guard only rejects edges whose removal *newly* strands orgs.
		before, berr := q.OrgsMissingEffectiveAdmin(ctx, childID)
		if berr != nil {
			return fmt.Errorf("check effective admins: %w", berr)
		}
		if _, err := q.DeleteOrgEdge(ctx, gen.DeleteOrgEdgeParams{
			ParentID: parentID,
			ChildID:  childID,
		}); err != nil {
			return fmt.Errorf("delete org edge: %w", err)
		}
		// Rebuild the whole closure from the surviving edges. Cheap at
		// this product's org counts and provably correct under a DAG,
		// where incremental subtraction across diamonds is not.
		if err := q.DeleteAllOrgClosure(ctx); err != nil {
			return fmt.Errorf("clear closure: %w", err)
		}
		if err := q.RebuildOrgClosure(ctx); err != nil {
			return fmt.Errorf("rebuild closure: %w", err)
		}
		after, err := q.OrgsMissingEffectiveAdmin(ctx, childID)
		if err != nil {
			return fmt.Errorf("check effective admins: %w", err)
		}
		if newlyMissingAdmin(before, after) {
			return authz.ErrLastAdmin
		}
		return nil
	})
}

func (r *AuthzRepository) Ancestors(ctx context.Context, orgID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.q().ListOrgAncestors(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list ancestors: %w", err)
	}
	return ids, nil
}

func (r *AuthzRepository) Descendants(ctx context.Context, orgID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.q().ListOrgDescendants(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list descendants: %w", err)
	}
	return ids, nil
}

func (r *AuthzRepository) IsAncestor(ctx context.Context, ancestorID, descendantID uuid.UUID) (bool, error) {
	ok, err := r.q().IsOrgAncestor(ctx, gen.IsOrgAncestorParams{
		AncestorID:   ancestorID,
		DescendantID: descendantID,
	})
	if err != nil {
		return false, fmt.Errorf("is ancestor: %w", err)
	}
	return ok, nil
}

func (r *AuthzRepository) ChildEdges(ctx context.Context, parentID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.q().ListChildEdges(ctx, parentID)
	if err != nil {
		return nil, fmt.Errorf("list child edges: %w", err)
	}
	return ids, nil
}

func (r *AuthzRepository) ParentEdges(ctx context.Context, childID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.q().ListParentEdges(ctx, childID)
	if err != nil {
		return nil, fmt.Errorf("list parent edges: %w", err)
	}
	return ids, nil
}

// --- Closure-aware authorization primitives ---------------------------------

func (r *AuthzRepository) HasCapabilityAt(ctx context.Context, userID, orgID uuid.UUID, capabilityKey string) (bool, error) {
	ok, err := r.q().UserHasCapabilityAt(ctx, gen.UserHasCapabilityAtParams{
		UserID:        userID,
		OrgID:         orgID,
		CapabilityKey: capabilityKey,
	})
	if err != nil {
		return false, fmt.Errorf("has capability: %w", err)
	}
	return ok, nil
}

func (r *AuthzRepository) VisibleOrgIDs(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.q().VisibleOrgIDsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("visible org ids: %w", err)
	}
	return ids, nil
}

func (r *AuthzRepository) VisibleOrgIDsForCapability(ctx context.Context, userID uuid.UUID, capabilityKey string) ([]uuid.UUID, error) {
	ids, err := r.q().VisibleOrgIDsForUserWithCapability(ctx, gen.VisibleOrgIDsForUserWithCapabilityParams{
		UserID:        userID,
		CapabilityKey: capabilityKey,
	})
	if err != nil {
		return nil, fmt.Errorf("visible org ids for capability: %w", err)
	}
	return ids, nil
}

func (r *AuthzRepository) CountEffectiveAdmins(ctx context.Context, orgID uuid.UUID) (int, error) {
	n, err := r.q().CountEffectiveAdmins(ctx, orgID)
	if err != nil {
		return 0, fmt.Errorf("count effective admins: %w", err)
	}
	return int(n), nil
}

// --- helpers ----------------------------------------------------------------

func (r *AuthzRepository) validateCapabilityKeys(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	n, err := r.q().CountCapabilitiesByKeys(ctx, keys)
	if err != nil {
		return fmt.Errorf("validate capabilities: %w", err)
	}
	if int(n) != len(uniqueStrings(keys)) {
		return authz.ErrUnknownCapability
	}
	return nil
}

func roleFromGen(row gen.Role) authz.Role {
	return authz.Role{
		ID:           row.ID,
		OrgID:        row.OrgID,
		Key:          row.Key,
		Name:         row.Name,
		Description:  row.Description,
		IsDefault:    row.IsDefault,
		IsAdminGrant: row.IsAdminGrant,
		CreatedAt:    row.CreatedAt.Time,
		UpdatedAt:    row.UpdatedAt.Time,
	}
}

func assignmentsFromGen(rows []gen.RoleAssignment) []authz.Assignment {
	out := make([]authz.Assignment, 0, len(rows))
	for _, row := range rows {
		out = append(out, authz.Assignment{
			UserID:    row.UserID,
			OrgID:     row.OrgID,
			RoleID:    row.RoleID,
			GrantedAt: row.GrantedAt.Time,
			GrantedBy: row.GrantedBy,
		})
	}
	return out
}

func mapRoleWriteErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return authz.ErrRoleExists
	}
	return fmt.Errorf("write role: %w", err)
}

func organizationNotFound(err error) error {
	// AddEdge FK violation means a parent/child org id does not exist.
	return fmt.Errorf("org edge references missing organization: %w", err)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
