//go:build test || integration

package organization

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// TestFake_LastAdminInvariant pins the "≥1 admin per org" rule on
// the in-memory Fake. The same invariant lives in the Postgres
// repo; this test guards the rule that downstream packages rely on
// when they pick the Fake for unit tests.
func TestFake_LastAdminInvariant(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	org, err := f.CreateOrganization(ctx, Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}

	alice := uuid.New()
	if err := f.AddMember(ctx, alice, org.ID, RoleAdmin); err != nil {
		t.Fatalf("add alice: %v", err)
	}

	// Removing the last admin must be rejected.
	if err := f.RemoveMember(ctx, alice, org.ID); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("RemoveMember(last admin) = %v, want ErrLastAdmin", err)
	}

	// Demoting the last admin must be rejected too.
	if err := f.UpdateMemberRole(ctx, alice, org.ID, RoleMember); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("UpdateMemberRole(last admin → member) = %v, want ErrLastAdmin", err)
	}

	// Add a second admin; either previous op is now legal.
	bob := uuid.New()
	if err := f.AddMember(ctx, bob, org.ID, RoleAdmin); err != nil {
		t.Fatalf("add bob: %v", err)
	}
	if err := f.UpdateMemberRole(ctx, alice, org.ID, RoleMember); err != nil {
		t.Errorf("UpdateMemberRole after adding second admin: %v", err)
	}
	// alice is now a member; bob is the only admin. Removing bob is
	// rejected; removing alice (a member) is fine.
	if err := f.RemoveMember(ctx, bob, org.ID); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("RemoveMember(now-only admin) = %v, want ErrLastAdmin", err)
	}
	if err := f.RemoveMember(ctx, alice, org.ID); err != nil {
		t.Errorf("RemoveMember(member) = %v", err)
	}
}

func TestFake_DeleteRespectsDeviceCount(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	org, err := f.CreateOrganization(ctx, Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	f.SetDeviceCountLookup(func(_ context.Context, id uuid.UUID) int {
		if id == org.ID {
			return 3
		}
		return 0
	})
	if err := f.DeleteOrganization(ctx, org.ID); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("Delete with devices = %v, want ErrNotEmpty", err)
	}

	f.SetDeviceCountLookup(func(_ context.Context, _ uuid.UUID) int { return 0 })
	if err := f.DeleteOrganization(ctx, org.ID); err != nil {
		t.Errorf("Delete with no devices: %v", err)
	}
	if _, err := f.GetOrganization(ctx, org.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after Delete = %v, want ErrNotFound", err)
	}
}

func TestFake_DuplicateName(t *testing.T) {
	ctx := context.Background()
	f := NewFake()
	if _, err := f.CreateOrganization(ctx, Organization{Name: "Acme"}); err != nil {
		t.Fatalf("first: %v", err)
	}
	_, err := f.CreateOrganization(ctx, Organization{Name: "ACME"}) // case-insensitive
	if !errors.Is(err, ErrAlreadyExists) {
		t.Errorf("duplicate name = %v, want ErrAlreadyExists", err)
	}
}
