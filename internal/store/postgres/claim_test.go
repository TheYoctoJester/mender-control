//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// seedClaimContext sets up a typical claim test world: one org,
// one device in that org, and one user who's a member. Returns
// the ids the test uses.
func seedClaimContext(t *testing.T) (orgID, deviceID, userID uuid.UUID) {
	t.Helper()
	pool := startContainer(t)
	truncateAll(t, pool)

	orgRepo := NewOrganizationRepository(pool)
	userRepo := NewUserRepository(pool)
	deviceRepo := NewDeviceRepository(pool)

	org, err := orgRepo.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("seed org: %v", err)
	}
	u := mustNewUser(t, "claimant@example.com", user.RoleRegular)
	if err := userRepo.Create(t.Context(), u); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := orgRepo.AddMember(t.Context(), u.ID, org.ID, organization.RoleMember); err != nil {
		t.Fatalf("add member: %v", err)
	}
	d := device.Device{
		ID:                uuid.New(),
		Status:            device.StatusAccepted,
		DeviceType:        "test-device",
		LastInventorySync: time.Now().UTC(),
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
		InventoryAttrs:    map[string]any{},
		Tags:              map[string]string{},
	}
	if err := deviceRepo.Upsert(t.Context(), d); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	if _, err := pool.Exec(t.Context(),
		`UPDATE devices SET organization_id = $1 WHERE id = $2`, org.ID, d.ID); err != nil {
		t.Fatalf("relink device: %v", err)
	}
	return org.ID, d.ID, u.ID
}

func TestClaimRepository_RoundTrip(t *testing.T) {
	orgID, deviceID, userID := seedClaimContext(t)
	pool := startContainer(t)
	repo := NewClaimRepository(pool)

	created, err := repo.Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: userID, Note: "please",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Status != claim.StatusPending {
		t.Errorf("status = %q, want pending", created.Status)
	}

	got, err := repo.Get(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Note != "please" {
		t.Errorf("note round-trip lost: %q", got.Note)
	}
}

func TestClaimRepository_PartialUniquePending(t *testing.T) {
	orgID, deviceID, userID := seedClaimContext(t)
	pool := startContainer(t)
	repo := NewClaimRepository(pool)

	if _, err := repo.Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: userID,
	}); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	_, err := repo.Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: userID,
	})
	if !errors.Is(err, claim.ErrAlreadyPending) {
		t.Errorf("dup pending: %v, want ErrAlreadyPending", err)
	}
}

func TestClaimRepository_ReclaimAfterCancel(t *testing.T) {
	orgID, deviceID, userID := seedClaimContext(t)
	pool := startContainer(t)
	repo := NewClaimRepository(pool)

	first, err := repo.Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: userID,
	})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := repo.Cancel(t.Context(), first.ID, userID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := repo.Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: userID,
	}); err != nil {
		t.Errorf("re-claim after cancel: %v", err)
	}
}

func TestClaimRepository_AutoRejectAllForDevice(t *testing.T) {
	orgID, deviceID, _ := seedClaimContext(t)
	pool := startContainer(t)
	repo := NewClaimRepository(pool)

	// Add a second member so we can stack two pending claims.
	bob := mustNewUser(t, "bob@example.com", user.RoleRegular)
	if err := NewUserRepository(pool).Create(t.Context(), bob); err != nil {
		t.Fatalf("seed bob: %v", err)
	}
	if err := NewOrganizationRepository(pool).AddMember(t.Context(), bob.ID, orgID, organization.RoleMember); err != nil {
		t.Fatalf("add bob to org: %v", err)
	}

	alice := mustNewUser(t, "alice@example.com", user.RoleRegular)
	if err := NewUserRepository(pool).Create(t.Context(), alice); err != nil {
		t.Fatalf("seed alice: %v", err)
	}
	if err := NewOrganizationRepository(pool).AddMember(t.Context(), alice.ID, orgID, organization.RoleMember); err != nil {
		t.Fatalf("add alice to org: %v", err)
	}

	if _, err := repo.Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	}); err != nil {
		t.Fatalf("alice claim: %v", err)
	}
	if _, err := repo.Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: bob.ID,
	}); err != nil {
		t.Fatalf("bob claim: %v", err)
	}

	admin := mustNewUser(t, "admin@example.com", user.RolePlatformAdmin)
	if err := NewUserRepository(pool).Create(t.Context(), admin); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	rejected, err := repo.AutoRejectAllForDevice(t.Context(), deviceID, &admin.ID, claim.ReasonDeviceMoved)
	if err != nil {
		t.Fatalf("auto-reject: %v", err)
	}
	if len(rejected) != 2 {
		t.Errorf("rejected = %d, want 2", len(rejected))
	}
	for _, r := range rejected {
		if r.Status != claim.StatusAutoRejected {
			t.Errorf("status = %q", r.Status)
		}
		if r.ResolutionNote != string(claim.ReasonDeviceMoved) {
			t.Errorf("note = %q", r.ResolutionNote)
		}
	}
	pending, _ := repo.ListPendingForDevice(t.Context(), deviceID)
	if len(pending) != 0 {
		t.Errorf("pending after auto-reject = %d, want 0", len(pending))
	}
}

func TestClaimRepository_CountPendingForOrgs(t *testing.T) {
	orgID, deviceID, userID := seedClaimContext(t)
	pool := startContainer(t)
	repo := NewClaimRepository(pool)

	if _, err := repo.Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: userID,
	}); err != nil {
		t.Fatalf("claim: %v", err)
	}
	n, err := repo.CountPendingForOrgs(t.Context(), []uuid.UUID{orgID})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Errorf("count = %d, want 1", n)
	}
	n, _ = repo.CountPendingForOrgs(t.Context(), nil)
	if n != 0 {
		t.Errorf("empty count = %d, want 0", n)
	}
}

func TestClaimRepository_CascadeOnOrgDelete(t *testing.T) {
	orgID, deviceID, userID := seedClaimContext(t)
	pool := startContainer(t)
	repo := NewClaimRepository(pool)

	if _, err := repo.Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: userID,
	}); err != nil {
		t.Fatalf("claim: %v", err)
	}
	// Detach the device from the org first (FK to organizations
	// is RESTRICT on devices) so the org can be deleted.
	if _, err := pool.Exec(t.Context(),
		`UPDATE devices SET organization_id = '00000000-0000-0000-0000-000000000001' WHERE id = $1`, deviceID); err != nil {
		t.Fatalf("detach device: %v", err)
	}
	if err := NewOrganizationRepository(pool).DeleteOrganization(t.Context(), orgID); err != nil {
		t.Fatalf("delete org: %v", err)
	}
	// Cascade should have removed the claim row.
	if _, err := repo.Get(t.Context(), uuid.Nil); !errors.Is(err, claim.ErrNotFound) {
		// Just sanity-check Get; the actual cascade is the row count below.
		_ = err
	}
	rows, err := pool.Query(t.Context(), `SELECT id FROM device_claims WHERE organization_id = $1`, orgID)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Errorf("expected zero rows after org delete, found at least one")
	}
}
