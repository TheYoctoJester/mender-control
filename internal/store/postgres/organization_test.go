//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func TestOrganizationRepository_CRUD(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOrganizationRepository(pool)

	created, err := repo.CreateOrganization(t.Context(), organization.Organization{
		Name: "Acme", Description: "test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == uuid.Nil {
		t.Fatalf("create returned zero id")
	}

	got, err := repo.GetOrganization(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "Acme" {
		t.Errorf("name = %q want Acme", got.Name)
	}

	updated, err := repo.UpdateOrganization(t.Context(), organization.Organization{
		ID:          created.ID,
		Name:        "Acme Renamed",
		Description: "still here",
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "Acme Renamed" {
		t.Errorf("after update: name = %q", updated.Name)
	}

	if err := repo.DeleteOrganization(t.Context(), created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := repo.GetOrganization(t.Context(), created.ID); !errors.Is(err, organization.ErrNotFound) {
		t.Errorf("after delete: %v want ErrNotFound", err)
	}
}

func TestOrganizationRepository_DuplicateName(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOrganizationRepository(pool)

	if _, err := repo.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"}); err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err := repo.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if !errors.Is(err, organization.ErrAlreadyExists) {
		t.Errorf("duplicate name = %v, want ErrAlreadyExists", err)
	}
}

func TestOrganizationRepository_DeleteRefusesIfDevicesAttached(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOrganizationRepository(pool)
	deviceRepo := NewDeviceRepository(pool)

	org, err := repo.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Attach a device explicitly to the new org so the row's
	// organization_id ≠ Default. The Upsert path uses the column
	// default, so we patch the row by hand.
	d := device.Device{
		ID:                uuid.New(),
		Status:            device.StatusAccepted,
		DeviceType:        "test",
		LastInventorySync: time.Now().UTC(),
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
		InventoryAttrs:    map[string]any{},
		Tags:              map[string]string{},
	}
	if err := deviceRepo.Upsert(t.Context(), d); err != nil {
		t.Fatalf("upsert device: %v", err)
	}
	if _, err := pool.Exec(t.Context(),
		`UPDATE devices SET organization_id = $1 WHERE id = $2`,
		org.ID, d.ID,
	); err != nil {
		t.Fatalf("relink device to test org: %v", err)
	}

	if err := repo.DeleteOrganization(t.Context(), org.ID); !errors.Is(err, organization.ErrNotEmpty) {
		t.Errorf("delete with device = %v, want ErrNotEmpty", err)
	}
}

func TestOrganizationRepository_MembershipLastAdminInvariant(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOrganizationRepository(pool)
	alice := mustNewUser(t, "alice@example.com", user.RoleRegular)
	bob := mustNewUser(t, "bob@example.com", user.RoleRegular)
	if err := NewUserRepository(pool).Create(t.Context(), alice); err != nil {
		t.Fatalf("seed alice: %v", err)
	}
	if err := NewUserRepository(pool).Create(t.Context(), bob); err != nil {
		t.Fatalf("seed bob: %v", err)
	}
	org, err := repo.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	if err := repo.AddMember(t.Context(), alice.ID, org.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("add alice admin: %v", err)
	}

	if err := repo.RemoveMember(t.Context(), alice.ID, org.ID); !errors.Is(err, organization.ErrLastAdmin) {
		t.Errorf("remove last admin = %v, want ErrLastAdmin", err)
	}
	if err := repo.UpdateMemberRole(t.Context(), alice.ID, org.ID, organization.RoleMember); !errors.Is(err, organization.ErrLastAdmin) {
		t.Errorf("demote last admin = %v, want ErrLastAdmin", err)
	}

	if err := repo.AddMember(t.Context(), bob.ID, org.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("add bob admin: %v", err)
	}
	if err := repo.UpdateMemberRole(t.Context(), alice.ID, org.ID, organization.RoleMember); err != nil {
		t.Errorf("demote alice (bob still admin): %v", err)
	}
	if err := repo.RemoveMember(t.Context(), bob.ID, org.ID); !errors.Is(err, organization.ErrLastAdmin) {
		t.Errorf("remove only remaining admin = %v, want ErrLastAdmin", err)
	}
	if err := repo.RemoveMember(t.Context(), alice.ID, org.ID); err != nil {
		t.Errorf("remove member: %v", err)
	}
}

func TestOrganizationRepository_DuplicateMember(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOrganizationRepository(pool)
	alice := mustNewUser(t, "alice@example.com", user.RoleRegular)
	if err := NewUserRepository(pool).Create(t.Context(), alice); err != nil {
		t.Fatalf("seed alice: %v", err)
	}
	org, err := repo.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	if err := repo.AddMember(t.Context(), alice.ID, org.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("first add: %v", err)
	}
	if err := repo.AddMember(t.Context(), alice.ID, org.ID, organization.RoleMember); !errors.Is(err, organization.ErrAlreadyExists) {
		t.Errorf("dup add = %v, want ErrAlreadyExists", err)
	}
}

// Sanity-check that pgxpool's Pool import stays referenced, so when
// we trim helpers later we notice.
var _ = (*pgxpool.Pool)(nil)
