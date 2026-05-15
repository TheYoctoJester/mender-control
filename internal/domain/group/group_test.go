//go:build test || integration

package group

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// TestFake_OrgMismatchAndCascade pins the two invariants the
// fake mirrors from the Postgres implementation: AddMember
// rejects a device whose current org differs from the group's,
// and RemoveDeviceFromGroupsNotInOrg wipes only memberships in
// foreign orgs.
func TestFake_OrgMismatchAndCascade(t *testing.T) {
	ctx := context.Background()
	f := NewFake()

	orgA, orgB := uuid.New(), uuid.New()
	devA, devB := uuid.New(), uuid.New()

	f.SetDeviceOrgLookup(func(_ context.Context, id uuid.UUID) (*uuid.UUID, bool) {
		switch id {
		case devA:
			return &orgA, true
		case devB:
			return &orgB, true
		}
		return nil, false
	})

	g, err := f.CreateGroup(ctx, Group{OrganizationID: orgA, Name: "QA"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Cross-org add must fail with ErrDeviceOrgMismatch.
	if _, err := f.AddMember(ctx, g.ID, devB, nil); !errors.Is(err, ErrDeviceOrgMismatch) {
		t.Errorf("cross-org add = %v, want ErrDeviceOrgMismatch", err)
	}

	// Same-org add succeeds.
	if _, err := f.AddMember(ctx, g.ID, devA, nil); err != nil {
		t.Fatalf("same-org add: %v", err)
	}

	// Move devA to orgB → membership disappears.
	affected, err := f.RemoveDeviceFromGroupsNotInOrg(ctx, devA, &orgB)
	if err != nil {
		t.Fatalf("cascade: %v", err)
	}
	if len(affected) != 1 || affected[0] != g.ID {
		t.Errorf("affected = %v, want [%v]", affected, g.ID)
	}
	gs, _ := f.ListGroupsForDevice(ctx, devA)
	if len(gs) != 0 {
		t.Errorf("after cascade: %d groups, want 0", len(gs))
	}
}

func TestFake_DuplicateNamePerOrg(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	orgA, orgB := uuid.New(), uuid.New()

	if _, err := f.CreateGroup(ctx, Group{OrganizationID: orgA, Name: "QA"}); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := f.CreateGroup(ctx, Group{OrganizationID: orgA, Name: "qa"}); !errors.Is(err, ErrAlreadyExists) {
		t.Errorf("case-insensitive dup in same org = %v, want ErrAlreadyExists", err)
	}
	// Same name in another org is fine.
	if _, err := f.CreateGroup(ctx, Group{OrganizationID: orgB, Name: "QA"}); err != nil {
		t.Errorf("same name in other org: %v", err)
	}
}
