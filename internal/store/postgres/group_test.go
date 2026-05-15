//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/group"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// seedGroupWorld seeds two orgs and two devices (one in each org)
// so the org-mismatch and cross-org cascade branches have real
// rows to point at.
func seedGroupWorld(t *testing.T) (orgA, orgB uuid.UUID, devA, devB uuid.UUID) {
	t.Helper()
	pool := startContainer(t)
	truncateAll(t, pool)

	orgRepo := NewOrganizationRepository(pool)
	deviceRepo := NewDeviceRepository(pool)

	a, err := orgRepo.CreateOrganization(t.Context(), organization.Organization{Name: "OrgA"})
	if err != nil {
		t.Fatalf("seed orgA: %v", err)
	}
	b, err := orgRepo.CreateOrganization(t.Context(), organization.Organization{Name: "OrgB"})
	if err != nil {
		t.Fatalf("seed orgB: %v", err)
	}
	dA := device.Device{
		ID: uuid.New(), Status: device.StatusAccepted, DeviceType: "rpi4",
		LastInventorySync: time.Now().UTC(),
		CreatedAt:         time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		InventoryAttrs: map[string]any{}, Tags: map[string]string{},
	}
	dB := device.Device{
		ID: uuid.New(), Status: device.StatusAccepted, DeviceType: "rpi4",
		LastInventorySync: time.Now().UTC(),
		CreatedAt:         time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		InventoryAttrs: map[string]any{}, Tags: map[string]string{},
	}
	for _, d := range []device.Device{dA, dB} {
		if err := deviceRepo.Upsert(t.Context(), d); err != nil {
			t.Fatalf("seed device: %v", err)
		}
	}
	if _, err := pool.Exec(t.Context(),
		`UPDATE devices SET organization_id = $1 WHERE id = $2`, a.ID, dA.ID); err != nil {
		t.Fatalf("relink dA: %v", err)
	}
	if _, err := pool.Exec(t.Context(),
		`UPDATE devices SET organization_id = $1 WHERE id = $2`, b.ID, dB.ID); err != nil {
		t.Fatalf("relink dB: %v", err)
	}
	return a.ID, b.ID, dA.ID, dB.ID
}

func TestGroupRepository_CRUD(t *testing.T) {
	orgA, _, _, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	created, err := repo.CreateGroup(t.Context(), group.Group{
		OrganizationID: orgA, Name: "QA fleet", Description: "test",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == uuid.Nil {
		t.Fatalf("create returned zero id")
	}

	got, err := repo.GetGroup(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "QA fleet" {
		t.Errorf("name = %q want %q", got.Name, "QA fleet")
	}

	updated, err := repo.UpdateGroup(t.Context(), group.Group{
		ID: created.ID, Name: "QA renamed", Description: "still here",
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "QA renamed" {
		t.Errorf("after update: name = %q", updated.Name)
	}

	if err := repo.DeleteGroup(t.Context(), created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := repo.GetGroup(t.Context(), created.ID); !errors.Is(err, group.ErrNotFound) {
		t.Errorf("after delete: %v want ErrNotFound", err)
	}
}

func TestGroupRepository_NameUniquePerOrg(t *testing.T) {
	orgA, orgB, _, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	if _, err := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "QA"}); err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "QA"})
	if !errors.Is(err, group.ErrAlreadyExists) {
		t.Errorf("dup in same org = %v, want ErrAlreadyExists", err)
	}
	// Same name in a different org must succeed — uniqueness is
	// per-org, not global.
	if _, err := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgB, Name: "QA"}); err != nil {
		t.Errorf("same name in other org: %v", err)
	}
}

func TestGroupRepository_AddMember_OrgMismatch(t *testing.T) {
	orgA, _, _, devB := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	g, err := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "QA"})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if _, err := repo.AddMember(t.Context(), g.ID, devB, nil); !errors.Is(err, group.ErrDeviceOrgMismatch) {
		t.Errorf("cross-org add = %v, want ErrDeviceOrgMismatch", err)
	}
}

func TestGroupRepository_AddMember_HappyPathAndDuplicate(t *testing.T) {
	orgA, _, devA, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	g, err := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "QA"})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if _, err := repo.AddMember(t.Context(), g.ID, devA, nil); err != nil {
		t.Fatalf("first add: %v", err)
	}
	if _, err := repo.AddMember(t.Context(), g.ID, devA, nil); !errors.Is(err, group.ErrAlreadyMember) {
		t.Errorf("dup add = %v, want ErrAlreadyMember", err)
	}
}

func TestGroupRepository_RemoveDeviceFromGroupsNotInOrg(t *testing.T) {
	orgA, orgB, devA, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	// devA in two groups in orgA and (after we move it) zero
	// groups should remain.
	g1, _ := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "G1"})
	g2, _ := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "G2"})
	if _, err := repo.AddMember(t.Context(), g1.ID, devA, nil); err != nil {
		t.Fatalf("add g1: %v", err)
	}
	if _, err := repo.AddMember(t.Context(), g2.ID, devA, nil); err != nil {
		t.Fatalf("add g2: %v", err)
	}

	// Simulate moving devA to orgB.
	newOrg := orgB
	affected, err := repo.RemoveDeviceFromGroupsNotInOrg(t.Context(), devA, &newOrg)
	if err != nil {
		t.Fatalf("cascade: %v", err)
	}
	if len(affected) != 2 {
		t.Errorf("affected count = %d, want 2 (got %v)", len(affected), affected)
	}

	// After cascade, the device is in no groups.
	gs, err := repo.ListGroupsForDevice(t.Context(), devA)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(gs) != 0 {
		t.Errorf("after cascade: %d groups left, want 0", len(gs))
	}
}

func TestGroupRepository_RemoveDeviceFromGroupsNotInOrg_KeepsSameOrg(t *testing.T) {
	orgA, _, devA, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	g, _ := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "G"})
	if _, err := repo.AddMember(t.Context(), g.ID, devA, nil); err != nil {
		t.Fatalf("add: %v", err)
	}
	// "Move" within the same org → no rows touched.
	newOrg := orgA
	affected, err := repo.RemoveDeviceFromGroupsNotInOrg(t.Context(), devA, &newOrg)
	if err != nil {
		t.Fatalf("cascade: %v", err)
	}
	if len(affected) != 0 {
		t.Errorf("affected = %v, want []", affected)
	}
}

func TestGroupRepository_RemoveDeviceFromGroupsNotInOrg_Uncategorize(t *testing.T) {
	orgA, _, devA, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	g, _ := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "G"})
	if _, err := repo.AddMember(t.Context(), g.ID, devA, nil); err != nil {
		t.Fatalf("add: %v", err)
	}
	// nil newOrgID means uncategorize → every membership goes.
	affected, err := repo.RemoveDeviceFromGroupsNotInOrg(t.Context(), devA, nil)
	if err != nil {
		t.Fatalf("cascade: %v", err)
	}
	if len(affected) != 1 || affected[0] != g.ID {
		t.Errorf("affected = %v, want [%v]", affected, g.ID)
	}
}

func TestGroupRepository_DeleteCascadesMemberships(t *testing.T) {
	orgA, _, devA, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	g, _ := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "G"})
	if _, err := repo.AddMember(t.Context(), g.ID, devA, nil); err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := repo.DeleteGroup(t.Context(), g.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	// The membership rows must have cascaded.
	gs, err := repo.ListGroupsForDevice(t.Context(), devA)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(gs) != 0 {
		t.Errorf("after group delete: %d memberships remain", len(gs))
	}
}

func TestGroupRepository_DeviceDeleteCascadesMemberships(t *testing.T) {
	orgA, _, devA, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	g, _ := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "G"})
	if _, err := repo.AddMember(t.Context(), g.ID, devA, nil); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := pool.Exec(t.Context(), `DELETE FROM devices WHERE id = $1`, devA); err != nil {
		t.Fatalf("delete device: %v", err)
	}
	page, err := repo.ListMembers(t.Context(), g.ID, pagination.PageRequest{PageSize: 50})
	if err != nil {
		t.Fatalf("list members: %v", err)
	}
	if len(page.Items) != 0 {
		t.Errorf("after device delete: %d members remain", len(page.Items))
	}
}

func TestGroupRepository_ListGroups_ScopedByOrg(t *testing.T) {
	orgA, orgB, _, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	for _, name := range []string{"Berlin", "Hamburg"} {
		if _, err := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: name}); err != nil {
			t.Fatalf("create orgA %s: %v", name, err)
		}
	}
	if _, err := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgB, Name: "Tokyo"}); err != nil {
		t.Fatalf("create orgB Tokyo: %v", err)
	}

	out, err := repo.ListGroups(t.Context(), group.ListFilter{OrganizationIDs: []uuid.UUID{orgA}})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(out) != 2 {
		t.Errorf("orgA list = %d rows, want 2", len(out))
	}
	for _, g := range out {
		if g.OrganizationID != orgA {
			t.Errorf("leaked orgB group: %v", g)
		}
	}
}

func TestGroupRepository_ListGroupsForDevices_Batched(t *testing.T) {
	orgA, _, devA, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)

	g1, _ := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "G1"})
	g2, _ := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "G2"})
	if _, err := repo.AddMember(t.Context(), g1.ID, devA, nil); err != nil {
		t.Fatalf("add g1: %v", err)
	}
	if _, err := repo.AddMember(t.Context(), g2.ID, devA, nil); err != nil {
		t.Fatalf("add g2: %v", err)
	}

	other := uuid.New()
	m, err := repo.ListGroupsForDevices(t.Context(), []uuid.UUID{devA, other})
	if err != nil {
		t.Fatalf("batched: %v", err)
	}
	if len(m[devA]) != 2 {
		t.Errorf("devA groups = %d, want 2", len(m[devA]))
	}
	if got, ok := m[other]; !ok {
		t.Errorf("missing key for unknown device id")
	} else if len(got) != 0 {
		t.Errorf("unknown device returned %d groups", len(got))
	}
}

func TestGroupRepository_ImageSetAndClear(t *testing.T) {
	orgA, _, _, _ := seedGroupWorld(t)
	pool := startContainer(t)
	repo := NewGroupRepository(pool)
	imageRepo := NewImageRepository(pool)

	g, err := repo.CreateGroup(t.Context(), group.Group{OrganizationID: orgA, Name: "G"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	img := seedImage(t, imageRepo, 0x99)
	if err := repo.SetImage(t.Context(), g.ID, img.ID); err != nil {
		t.Fatalf("set image: %v", err)
	}
	got, err := repo.GetGroup(t.Context(), g.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ImageID == nil || *got.ImageID != img.ID {
		t.Errorf("image_id = %v, want %v", got.ImageID, img.ID)
	}
	if err := repo.ClearImage(t.Context(), g.ID); err != nil {
		t.Fatalf("clear: %v", err)
	}
	got, _ = repo.GetGroup(t.Context(), g.ID)
	if got.ImageID != nil {
		t.Errorf("after clear: image_id = %v, want nil", got.ImageID)
	}
}
