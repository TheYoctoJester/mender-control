//go:build integration

package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
)

func authzInsertUser(t *testing.T, pool *pgxpool.Pool, email string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO users (id, email, display_name, role, status, password_hash)
		 VALUES ($1, $2, $2, 'regular', 'active', 'x')`, id, email); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	return id
}

func authzInsertOrg(t *testing.T, r *AuthzRepository, pool *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO organizations (id, name) VALUES ($1, $2)`, id, name); err != nil {
		t.Fatalf("insert org: %v", err)
	}
	if err := r.SeedOrgClosure(t.Context(), id); err != nil {
		t.Fatalf("seed closure: %v", err)
	}
	return id
}

func TestAuthzRepository_CascadeAndVisibility(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	r := NewAuthzRepository(pool)
	ctx := context.Background()

	a := authzInsertOrg(t, r, pool, "A")
	b := authzInsertOrg(t, r, pool, "B")
	c := authzInsertOrg(t, r, pool, "C")
	if err := r.AddEdge(ctx, a, b, nil); err != nil {
		t.Fatalf("edge a->b: %v", err)
	}
	if err := r.AddEdge(ctx, b, c, nil); err != nil {
		t.Fatalf("edge b->c: %v", err)
	}
	u := authzInsertUser(t, pool, "op@x.io")
	if err := r.Assign(ctx, u, a, authz.RoleOperatorID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}

	ok, err := r.HasCapabilityAt(ctx, u, c, authz.CapDeviceDeploy)
	if err != nil || !ok {
		t.Fatalf("deploy at C should cascade from A: ok=%v err=%v", ok, err)
	}
	ok, _ = r.HasCapabilityAt(ctx, u, c, authz.CapOrgDelete)
	if ok {
		t.Fatal("operator must not have org:delete")
	}

	vis, err := r.VisibleOrgIDs(ctx, u)
	if err != nil {
		t.Fatalf("visible: %v", err)
	}
	set := map[uuid.UUID]int{}
	for _, id := range vis {
		set[id]++
	}
	for _, id := range []uuid.UUID{a, b, c} {
		if set[id] != 1 {
			t.Fatalf("org %v visible count = %d, want 1", id, set[id])
		}
	}
}

func TestAuthzRepository_DiamondDedup(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	r := NewAuthzRepository(pool)
	ctx := context.Background()

	a := authzInsertOrg(t, r, pool, "A")
	b := authzInsertOrg(t, r, pool, "B")
	c := authzInsertOrg(t, r, pool, "C")
	d := authzInsertOrg(t, r, pool, "D")
	for _, e := range [][2]uuid.UUID{{a, b}, {a, c}, {b, d}, {c, d}} {
		if err := r.AddEdge(ctx, e[0], e[1], nil); err != nil {
			t.Fatalf("edge: %v", err)
		}
	}
	u := authzInsertUser(t, pool, "v@x.io")
	if err := r.Assign(ctx, u, a, authz.RoleViewerID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}
	ok, err := r.HasCapabilityAt(ctx, u, d, authz.CapDeviceRead)
	if err != nil || !ok {
		t.Fatalf("read at D via diamond: ok=%v err=%v", ok, err)
	}
	vis, _ := r.VisibleOrgIDs(ctx, u)
	count := 0
	for _, id := range vis {
		if id == d {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("D should appear once in visible set, got %d", count)
	}
}

func TestAuthzRepository_CycleRejected(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	r := NewAuthzRepository(pool)
	ctx := context.Background()

	a := authzInsertOrg(t, r, pool, "A")
	b := authzInsertOrg(t, r, pool, "B")
	c := authzInsertOrg(t, r, pool, "C")
	if err := r.AddEdge(ctx, a, b, nil); err != nil {
		t.Fatalf("a->b: %v", err)
	}
	if err := r.AddEdge(ctx, b, c, nil); err != nil {
		t.Fatalf("b->c: %v", err)
	}
	// transitive cycle
	if err := r.AddEdge(ctx, c, a, nil); !errors.Is(err, authz.ErrWouldCreateCycle) {
		t.Fatalf("expected ErrWouldCreateCycle, got %v", err)
	}
	// direct self loop
	if err := r.AddEdge(ctx, a, a, nil); !errors.Is(err, authz.ErrWouldCreateCycle) {
		t.Fatalf("expected ErrWouldCreateCycle for self, got %v", err)
	}
}

func TestAuthzRepository_CustomRoleScope(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	r := NewAuthzRepository(pool)
	ctx := context.Background()

	a := authzInsertOrg(t, r, pool, "A")
	b := authzInsertOrg(t, r, pool, "B")
	c := authzInsertOrg(t, r, pool, "C")
	_ = r.AddEdge(ctx, a, b, nil)
	_ = r.AddEdge(ctx, b, c, nil)

	role, err := r.CreateCustomRole(ctx, b, "deployer", "Deployer", "", []string{authz.CapDeviceDeploy})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	if len(role.Capabilities) != 1 || role.Capabilities[0].Key != authz.CapDeviceDeploy {
		t.Fatalf("role capabilities not populated: %+v", role.Capabilities)
	}
	u := authzInsertUser(t, pool, "u@x.io")
	if err := r.Assign(ctx, u, a, role.ID, nil); !errors.Is(err, authz.ErrRoleOutOfScope) {
		t.Fatalf("assign at ancestor should be out of scope, got %v", err)
	}
	if err := r.Assign(ctx, u, b, role.ID, nil); err != nil {
		t.Fatalf("assign at owning org: %v", err)
	}
	if err := r.Assign(ctx, u, c, role.ID, nil); err != nil {
		t.Fatalf("assign at descendant: %v", err)
	}
	// role now in use -> not deletable; default roles immutable
	if err := r.DeleteCustomRole(ctx, role.ID); !errors.Is(err, authz.ErrRoleInUse) {
		t.Fatalf("expected ErrRoleInUse, got %v", err)
	}
	if err := r.DeleteCustomRole(ctx, authz.RoleOwnerID); !errors.Is(err, authz.ErrRoleImmutable) {
		t.Fatalf("expected ErrRoleImmutable, got %v", err)
	}
}

func TestAuthzRepository_LastAdminOnUnassign(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	r := NewAuthzRepository(pool)
	ctx := context.Background()

	a := authzInsertOrg(t, r, pool, "A")
	b := authzInsertOrg(t, r, pool, "B")
	_ = r.AddEdge(ctx, a, b, nil)
	admin := authzInsertUser(t, pool, "owner@x.io")
	if err := r.Assign(ctx, admin, a, authz.RoleOwnerID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}
	if err := r.Unassign(ctx, admin, a, authz.RoleOwnerID); !errors.Is(err, authz.ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin, got %v", err)
	}
	// assignment must still be present after the rejected unassign
	if n, _ := r.CountEffectiveAdmins(ctx, b); n != 1 {
		t.Fatalf("B should still have 1 effective admin after rejected unassign, got %d", n)
	}
}

func TestAuthzRepository_RemoveEdgeStrands(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	r := NewAuthzRepository(pool)
	ctx := context.Background()

	a := authzInsertOrg(t, r, pool, "A")
	b := authzInsertOrg(t, r, pool, "B")
	c := authzInsertOrg(t, r, pool, "C")
	_ = r.AddEdge(ctx, a, b, nil)
	_ = r.AddEdge(ctx, b, c, nil)
	admin := authzInsertUser(t, pool, "root@x.io")
	if err := r.Assign(ctx, admin, a, authz.RoleOwnerID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}
	// Removing A->B strands B and C.
	if err := r.RemoveEdge(ctx, a, b); !errors.Is(err, authz.ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin on edge removal, got %v", err)
	}
	// Edge must still be intact (rolled back): C still reachable from A.
	if ok, _ := r.IsAncestor(ctx, a, c); !ok {
		t.Fatal("A->...->C should still hold after rejected edge removal")
	}
	// Give B its own owner, then the edge can go.
	admin2 := authzInsertUser(t, pool, "borg@x.io")
	if err := r.Assign(ctx, admin2, b, authz.RoleOwnerID, nil); err != nil {
		t.Fatalf("assign b: %v", err)
	}
	if err := r.RemoveEdge(ctx, a, b); err != nil {
		t.Fatalf("edge removal should succeed now: %v", err)
	}
	if ok, _ := r.IsAncestor(ctx, a, c); ok {
		t.Fatal("A should no longer reach C after edge removal")
	}
	if ok, _ := r.IsAncestor(ctx, b, c); !ok {
		t.Fatal("B should still reach C")
	}
}

func TestAuthzRepository_ListRolesIncludesDefaults(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	r := NewAuthzRepository(pool)
	ctx := context.Background()

	a := authzInsertOrg(t, r, pool, "A")
	if _, err := r.CreateCustomRole(ctx, a, "custom", "Custom", "", []string{authz.CapDeviceRead}); err != nil {
		t.Fatalf("create: %v", err)
	}
	roles, err := r.ListRoles(ctx, a)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	// 4 defaults + 1 custom
	if len(roles) != 5 {
		t.Fatalf("want 5 roles (4 default + 1 custom), got %d", len(roles))
	}
	var owner *authz.Role
	for i := range roles {
		if roles[i].ID == authz.RoleOwnerID {
			owner = &roles[i]
		}
	}
	if owner == nil {
		t.Fatal("owner default role missing from listing")
	}
	if len(owner.Capabilities) != 27 {
		t.Fatalf("owner should have all 27 capabilities, got %d", len(owner.Capabilities))
	}
}

func TestOrganizationRepository_ProjectsAuthz(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	orgs := NewOrganizationRepository(pool)
	az := NewAuthzRepository(pool)
	ctx := context.Background()

	// Creating an org seeds its reflexive closure row.
	org, err := orgs.CreateOrganization(ctx, organizationForTest("Acme"))
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	if ok, _ := az.IsAncestor(ctx, org.ID, org.ID); !ok {
		t.Fatal("org closure reflexive row missing after create")
	}

	admin := authzInsertUser(t, pool, "adm@x.io")
	member := authzInsertUser(t, pool, "mem@x.io")
	if err := orgs.AddMember(ctx, admin, org.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("add admin: %v", err)
	}
	if err := orgs.AddMember(ctx, member, org.ID, organization.RoleMember); err != nil {
		t.Fatalf("add member: %v", err)
	}

	// Admin projects to an admin-grant role: can manage members.
	if ok, _ := az.HasCapabilityAt(ctx, admin, org.ID, authz.CapMemberAdd); !ok {
		t.Error("admin member should project member:add capability")
	}
	if n, _ := az.CountEffectiveAdmins(ctx, org.ID); n != 1 {
		t.Errorf("effective admins = %d, want 1", n)
	}
	// Member projects to Operator: can deploy but not manage members.
	if ok, _ := az.HasCapabilityAt(ctx, member, org.ID, authz.CapDeviceDeploy); !ok {
		t.Error("member should project device:deploy (operator)")
	}
	if ok, _ := az.HasCapabilityAt(ctx, member, org.ID, authz.CapMemberAdd); ok {
		t.Error("member must not have member:add")
	}

	// Promote member to admin, then the projection follows.
	if err := orgs.UpdateMemberRole(ctx, member, org.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("promote: %v", err)
	}
	if ok, _ := az.HasCapabilityAt(ctx, member, org.ID, authz.CapMemberAdd); !ok {
		t.Error("promoted member should now have member:add")
	}
	// Remove the original admin; projection drops the assignment.
	if err := orgs.RemoveMember(ctx, admin, org.ID); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if ok, _ := az.HasCapabilityAt(ctx, admin, org.ID, authz.CapMemberAdd); ok {
		t.Error("removed admin should no longer have member:add")
	}
}

func organizationForTest(name string) organization.Organization {
	return organization.Organization{Name: name}
}

func TestAuthzRepository_ListCapabilities(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	r := NewAuthzRepository(pool)
	caps, err := r.ListCapabilities(context.Background())
	if err != nil {
		t.Fatalf("list capabilities: %v", err)
	}
	if len(caps) != 27 {
		t.Fatalf("want 27 capabilities, got %d", len(caps))
	}
	for _, c := range caps {
		if c.Key == "" || c.Key != c.Resource+":"+c.Action {
			t.Fatalf("capability key malformed: %+v", c)
		}
	}
}
