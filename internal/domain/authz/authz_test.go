//go:build test || integration

package authz_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func regular(id uuid.UUID) user.User  { return user.User{ID: id, Role: user.RoleRegular} }
func platform(id uuid.UUID) user.User { return user.User{ID: id, Role: user.RolePlatformAdmin} }

// buildChain wires A -> B -> C and returns their ids.
func buildChain(t *testing.T, f *authz.Fake) (a, b, c uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	a, b, c = uuid.New(), uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{a, b, c} {
		if err := f.SeedOrgClosure(ctx, id); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if err := f.AddEdge(ctx, a, b, nil); err != nil {
		t.Fatalf("edge a->b: %v", err)
	}
	if err := f.AddEdge(ctx, b, c, nil); err != nil {
		t.Fatalf("edge b->c: %v", err)
	}
	return a, b, c
}

func TestCan_CascadesDown(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	az := authz.NewAuthorizer(f)
	a, _, c := buildChain(t, f)
	u := regular(uuid.New())

	// Operator at the root A must be able to deploy at descendant C.
	if err := f.Assign(ctx, u.ID, a, authz.RoleOperatorID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}
	ok, err := az.Can(ctx, u, c, authz.CapDeviceDeploy)
	if err != nil || !ok {
		t.Fatalf("expected deploy at C to cascade from A: ok=%v err=%v", ok, err)
	}
	// Operator does not grant structural powers even at the assigned org.
	ok, _ = az.Can(ctx, u, a, authz.CapOrgReparent)
	if ok {
		t.Fatal("operator should not have org:reparent")
	}
}

func TestCan_DoesNotCascadeUp(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	az := authz.NewAuthorizer(f)
	a, _, c := buildChain(t, f)
	u := regular(uuid.New())

	// Assigned only at the leaf C -> no authority at ancestor A.
	if err := f.Assign(ctx, u.ID, c, authz.RoleAdminID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}
	ok, _ := az.Can(ctx, u, a, authz.CapDeviceRead)
	if ok {
		t.Fatal("assignment at a descendant must not grant access at an ancestor")
	}
}

func TestVisibleOrgs_RollsUpAndDedupsDiamond(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	az := authz.NewAuthorizer(f)
	// Diamond: A -> B, A -> C, B -> D, C -> D.
	a, b, c, d := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, e := range [][2]uuid.UUID{{a, b}, {a, c}, {b, d}, {c, d}} {
		if err := f.AddEdge(ctx, e[0], e[1], nil); err != nil {
			t.Fatalf("edge: %v", err)
		}
	}
	u := regular(uuid.New())
	if err := f.Assign(ctx, u.ID, a, authz.RoleViewerID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}
	ids, all, err := az.VisibleOrgs(ctx, u)
	if err != nil || all {
		t.Fatalf("unexpected: all=%v err=%v", all, err)
	}
	seen := map[uuid.UUID]int{}
	for _, id := range ids {
		seen[id]++
	}
	for _, id := range []uuid.UUID{a, b, c, d} {
		if seen[id] != 1 {
			t.Fatalf("org %v should appear exactly once, got %d", id, seen[id])
		}
	}
}

func TestCan_PlatformAdminShortCircuits(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	az := authz.NewAuthorizer(f)
	// No orgs, no assignments at all.
	ok, err := az.Can(ctx, platform(uuid.New()), uuid.New(), authz.CapOrgDelete)
	if err != nil || !ok {
		t.Fatalf("platform admin should be allowed anything: ok=%v err=%v", ok, err)
	}
	_, all, err := az.VisibleOrgs(ctx, platform(uuid.New()))
	if err != nil || !all {
		t.Fatalf("platform admin VisibleOrgs should be unscoped: all=%v err=%v", all, err)
	}
}

func TestAssign_CustomRoleSubgraphScope(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	a, b, c := buildChain(t, f)
	u := uuid.New()

	// Custom role owned by B.
	role, err := f.CreateCustomRole(ctx, b, "deployer", "Deployer", "", []string{authz.CapDeviceDeploy})
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	// Assigning it at ancestor A must fail (would escape B's subgraph).
	if err := f.Assign(ctx, u, a, role.ID, nil); !errors.Is(err, authz.ErrRoleOutOfScope) {
		t.Fatalf("expected ErrRoleOutOfScope at ancestor, got %v", err)
	}
	// At B (self) and at descendant C it is allowed.
	if err := f.Assign(ctx, u, b, role.ID, nil); err != nil {
		t.Fatalf("assign at owning org: %v", err)
	}
	if err := f.Assign(ctx, u, c, role.ID, nil); err != nil {
		t.Fatalf("assign at descendant: %v", err)
	}
}

func TestAddEdge_RejectsCycle(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	a, _, c := buildChain(t, f)
	// A -> B -> C already; C -> A would close a cycle.
	if err := f.AddEdge(ctx, c, a, nil); !errors.Is(err, authz.ErrWouldCreateCycle) {
		t.Fatalf("expected ErrWouldCreateCycle, got %v", err)
	}
	// Self-loop too.
	if err := f.AddEdge(ctx, a, a, nil); !errors.Is(err, authz.ErrWouldCreateCycle) {
		t.Fatalf("expected ErrWouldCreateCycle for self loop, got %v", err)
	}
}

func TestUnassign_LastEffectiveAdminGuard(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	a, b, _ := buildChain(t, f)
	admin := uuid.New()

	// Sole owner at root A also governs B and C by cascade.
	if err := f.Assign(ctx, admin, a, authz.RoleOwnerID, nil); err != nil {
		t.Fatalf("assign owner: %v", err)
	}
	if err := f.Unassign(ctx, admin, a, authz.RoleOwnerID); !errors.Is(err, authz.ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin, got %v", err)
	}
	// Give B its own owner; now A's owner can be removed for B, but A
	// itself would still be stranded, so it still fails.
	other := uuid.New()
	if err := f.Assign(ctx, other, b, authz.RoleOwnerID, nil); err != nil {
		t.Fatalf("assign second owner: %v", err)
	}
	if err := f.Unassign(ctx, admin, a, authz.RoleOwnerID); !errors.Is(err, authz.ErrLastAdmin) {
		t.Fatalf("A still needs an admin; expected ErrLastAdmin, got %v", err)
	}
}

func TestRemoveEdge_StrandsSubtreeGuard(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	a, b, c := buildChain(t, f)
	admin := uuid.New()

	// Only admin sits at A; B and C inherit through the edges.
	if err := f.Assign(ctx, admin, a, authz.RoleOwnerID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}
	// Removing A->B strands B and C (their only admin came via A).
	if err := f.RemoveEdge(ctx, a, b); !errors.Is(err, authz.ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin on edge removal, got %v", err)
	}
	// If B has its own owner, the edge can be removed.
	if err := f.Assign(ctx, uuid.New(), b, authz.RoleOwnerID, nil); err != nil {
		t.Fatalf("assign b owner: %v", err)
	}
	if err := f.RemoveEdge(ctx, a, b); err != nil {
		t.Fatalf("edge removal should now succeed: %v", err)
	}
	// C is still reachable from B, so still governed.
	if n, _ := f.CountEffectiveAdmins(ctx, c); n == 0 {
		t.Fatal("C should still have an effective admin via B")
	}
}

func TestRemoveEdge_AllowsAlreadyAdminlessSubtree(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	a, b := uuid.New(), uuid.New()
	if err := f.AddEdge(ctx, a, b, nil); err != nil {
		t.Fatalf("edge: %v", err)
	}
	// Neither org has any admin. Removing the edge must not be blocked
	// by the last-admin guard: it strands nothing that had an admin.
	if err := f.RemoveEdge(ctx, a, b); err != nil {
		t.Fatalf("removing an edge in an already-adminless subtree should succeed, got %v", err)
	}
}

func TestRemoveOrgMember_AllowsNonAdminFromAdminlessOrg(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	org := uuid.New()
	u := uuid.New()
	if err := f.SeedOrgClosure(ctx, org); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// A viewer (no admin-grant) in an org that has no admin at all.
	if err := f.Assign(ctx, u, org, authz.RoleViewerID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}
	// Removing them must succeed — the org was already adminless, so
	// the removal does not *newly* strand it.
	if err := f.RemoveOrgMember(ctx, u, org); err != nil {
		t.Fatalf("removing a non-admin from an adminless org should succeed, got %v", err)
	}
}

func TestDeleteCustomRole_InUse(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	a, _, _ := buildChain(t, f)
	role, err := f.CreateCustomRole(ctx, a, "x", "X", "", []string{authz.CapDeviceRead})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := f.Assign(ctx, uuid.New(), a, role.ID, nil); err != nil {
		t.Fatalf("assign: %v", err)
	}
	if err := f.DeleteCustomRole(ctx, role.ID); !errors.Is(err, authz.ErrRoleInUse) {
		t.Fatalf("expected ErrRoleInUse, got %v", err)
	}
	// Default roles are immutable.
	if err := f.DeleteCustomRole(ctx, authz.RoleOwnerID); !errors.Is(err, authz.ErrRoleImmutable) {
		t.Fatalf("expected ErrRoleImmutable, got %v", err)
	}
}

func TestCreateCustomRole_UnknownCapability(t *testing.T) {
	ctx := context.Background()
	f := authz.NewFake()
	a, _, _ := buildChain(t, f)
	if _, err := f.CreateCustomRole(ctx, a, "bad", "Bad", "", []string{"does:notexist"}); !errors.Is(err, authz.ErrUnknownCapability) {
		t.Fatalf("expected ErrUnknownCapability, got %v", err)
	}
}
