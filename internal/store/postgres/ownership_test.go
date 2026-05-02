//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// seedDevice and seedEndUser create the FK targets the ownership
// table demands. They live next to the test that uses them so the
// dependencies stay obvious.
func seedDevice(t *testing.T, pool *pgxpool.Pool) device.Device {
	t.Helper()
	repo := NewDeviceRepository(pool)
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
	if err := repo.Upsert(t.Context(), d); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	return d
}

func seedEndUser(t *testing.T, pool *pgxpool.Pool, email string) user.User {
	t.Helper()
	repo := NewUserRepository(pool)
	u := user.User{
		ID:           uuid.New(),
		Email:        user.NormalizeEmail(email),
		DisplayName:  email,
		Role:         user.RoleRegular,
		Status:       user.StatusActive,
		PasswordHash: "$2a$04$abcdefghijklmnopqrstuv",
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}
	if err := repo.Create(t.Context(), u); err != nil {
		t.Fatalf("seed user %s: %v", email, err)
	}
	return u
}

func seedAdmin(t *testing.T, pool *pgxpool.Pool, email string) user.User {
	t.Helper()
	repo := NewUserRepository(pool)
	u := user.User{
		ID:           uuid.New(),
		Email:        user.NormalizeEmail(email),
		DisplayName:  email,
		Role:         user.RolePlatformAdmin,
		Status:       user.StatusActive,
		PasswordHash: "$2a$04$abcdefghijklmnopqrstuv",
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}
	if err := repo.Create(t.Context(), u); err != nil {
		t.Fatalf("seed admin %s: %v", email, err)
	}
	return u
}

func TestOwnershipRepository_AssignAndGetActive(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOwnershipRepository(pool)

	dev := seedDevice(t, pool)
	end := seedEndUser(t, pool, "alice@example.com")
	admin := seedAdmin(t, pool, "admin@example.com")

	o, err := repo.Assign(t.Context(), dev.ID, end.ID, admin.ID, "alice's first device")
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	if !o.Active() {
		t.Errorf("expected active=true on freshly assigned ownership")
	}
	if o.OwnerID != end.ID || o.DeviceID != dev.ID {
		t.Errorf("ownership IDs round-trip mismatch: %+v", o)
	}

	got, err := repo.GetActive(t.Context(), dev.ID)
	if err != nil {
		t.Fatalf("GetActive: %v", err)
	}
	if got.ID != o.ID {
		t.Errorf("GetActive returned wrong row: %+v", got)
	}
}

func TestOwnershipRepository_AssignTwiceFails(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOwnershipRepository(pool)

	dev := seedDevice(t, pool)
	a := seedEndUser(t, pool, "a@example.com")
	b := seedEndUser(t, pool, "b@example.com")
	admin := seedAdmin(t, pool, "admin@example.com")

	if _, err := repo.Assign(t.Context(), dev.ID, a.ID, admin.ID, ""); err != nil {
		t.Fatalf("first Assign: %v", err)
	}
	_, err := repo.Assign(t.Context(), dev.ID, b.ID, admin.ID, "")
	if !errors.Is(err, ownership.ErrDeviceAlreadyOwned) {
		t.Fatalf("second Assign: want ErrDeviceAlreadyOwned, got %v", err)
	}
}

func TestOwnershipRepository_UnassignThenAssign(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOwnershipRepository(pool)

	dev := seedDevice(t, pool)
	a := seedEndUser(t, pool, "a@example.com")
	b := seedEndUser(t, pool, "b@example.com")
	admin := seedAdmin(t, pool, "admin@example.com")

	first, err := repo.Assign(t.Context(), dev.ID, a.ID, admin.ID, "")
	if err != nil {
		t.Fatalf("first Assign: %v", err)
	}
	if uErr := repo.Unassign(t.Context(), dev.ID, admin.ID); uErr != nil {
		t.Fatalf("Unassign: %v", uErr)
	}
	second, err := repo.Assign(t.Context(), dev.ID, b.ID, admin.ID, "")
	if err != nil {
		t.Fatalf("second Assign after unassign: %v", err)
	}
	if first.ID == second.ID {
		t.Errorf("expected new ownership row id; got same %s", first.ID)
	}

	hist, err := repo.HistoryByDevice(t.Context(), dev.ID)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(hist) != 2 {
		t.Fatalf("expected 2 history rows, got %d", len(hist))
	}
	if hist[0].Active() == hist[1].Active() {
		t.Errorf("expected exactly one active row in history: %+v", hist)
	}
}

func TestOwnershipRepository_Reassign(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOwnershipRepository(pool)

	dev := seedDevice(t, pool)
	a := seedEndUser(t, pool, "a@example.com")
	b := seedEndUser(t, pool, "b@example.com")
	admin := seedAdmin(t, pool, "admin@example.com")

	if _, err := repo.Assign(t.Context(), dev.ID, a.ID, admin.ID, "first"); err != nil {
		t.Fatalf("Assign: %v", err)
	}
	o, err := repo.Reassign(t.Context(), dev.ID, b.ID, admin.ID, "second")
	if err != nil {
		t.Fatalf("Reassign: %v", err)
	}
	if o.OwnerID != b.ID || !o.Active() {
		t.Errorf("Reassign result wrong: %+v", o)
	}

	hist, err := repo.HistoryByDevice(t.Context(), dev.ID)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(hist) != 2 {
		t.Fatalf("expected 2 history rows, got %d", len(hist))
	}
}

func TestOwnershipRepository_ActiveDeviceIDsForOwner(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOwnershipRepository(pool)

	d1 := seedDevice(t, pool)
	d2 := seedDevice(t, pool)
	d3 := seedDevice(t, pool)
	a := seedEndUser(t, pool, "a@example.com")
	b := seedEndUser(t, pool, "b@example.com")
	admin := seedAdmin(t, pool, "admin@example.com")

	if _, err := repo.Assign(t.Context(), d1.ID, a.ID, admin.ID, ""); err != nil {
		t.Fatalf("Assign d1->a: %v", err)
	}
	if _, err := repo.Assign(t.Context(), d2.ID, a.ID, admin.ID, ""); err != nil {
		t.Fatalf("Assign d2->a: %v", err)
	}
	if _, err := repo.Assign(t.Context(), d3.ID, b.ID, admin.ID, ""); err != nil {
		t.Fatalf("Assign d3->b: %v", err)
	}

	gotA, err := repo.ActiveDeviceIDsForOwner(t.Context(), a.ID)
	if err != nil {
		t.Fatalf("ActiveDeviceIDsForOwner(a): %v", err)
	}
	if len(gotA) != 2 {
		t.Errorf("a should own 2 devices, got %d (%v)", len(gotA), gotA)
	}

	// Unassign one of A's devices and re-check.
	if err := repo.Unassign(t.Context(), d1.ID, admin.ID); err != nil {
		t.Fatalf("Unassign: %v", err)
	}
	gotA2, _ := repo.ActiveDeviceIDsForOwner(t.Context(), a.ID)
	if len(gotA2) != 1 || gotA2[0] != d2.ID {
		t.Errorf("after unassign d1, a should own only d2; got %v", gotA2)
	}
}

func TestOwnershipRepository_GetActive_NotFound(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewOwnershipRepository(pool)

	if _, err := repo.GetActive(t.Context(), uuid.New()); !errors.Is(err, ownership.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}
