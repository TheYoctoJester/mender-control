//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

func mustDevice(t *testing.T, name, deviceType string, status device.Status, when time.Time) device.Device {
	t.Helper()
	return device.Device{
		ID:                uuid.New(),
		Name:              name,
		Status:            status,
		DeviceType:        deviceType,
		InstalledArtifact: "v1.0.0",
		LastInventorySync: when.UTC().Truncate(time.Microsecond),
		InventoryAttrs:    map[string]any{"region": "eu-west", "model": deviceType},
		Tags:              map[string]string{"env": "production"},
		CreatedAt:         when.UTC().Truncate(time.Microsecond),
		UpdatedAt:         when.UTC().Truncate(time.Microsecond),
	}
}

func TestDeviceRepository_ListDeviceTypes(t *testing.T) {
	pool := startContainer(t)
	if _, err := pool.Exec(t.Context(), `TRUNCATE devices CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewDeviceRepository(pool)
	now := time.Now()

	// Seed three devices in the Default Org with two distinct
	// device types (one duplicated). One device with empty
	// device_type is ignored. All land in the Default Org by
	// default; the org-scoping branch is exercised by the unit
	// test in internal/api.
	for _, d := range []device.Device{
		mustDevice(t, "a", "raspberrypi4", device.StatusAccepted, now),
		mustDevice(t, "b", "raspberrypi4", device.StatusAccepted, now),
		mustDevice(t, "c", "nuc", device.StatusAccepted, now),
	} {
		if err := repo.Upsert(t.Context(), d); err != nil {
			t.Fatalf("upsert: %v", err)
		}
	}
	// Empty device_type — must be filtered out.
	empty := mustDevice(t, "d", "", device.StatusAccepted, now)
	if err := repo.Upsert(t.Context(), empty); err != nil {
		t.Fatalf("upsert empty: %v", err)
	}

	// nil scope means platform-admin (no filter).
	got, err := repo.ListDeviceTypes(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListDeviceTypes: %v", err)
	}
	want := []string{"nuc", "raspberrypi4"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("expected %v, got %v", want, got)
	}

	// A scope with only an unrelated org id returns nothing.
	other := uuid.New()
	got2, err := repo.ListDeviceTypes(t.Context(), []uuid.UUID{other})
	if err != nil {
		t.Fatalf("ListDeviceTypes scoped: %v", err)
	}
	if len(got2) != 0 {
		t.Errorf("expected empty, got %v", got2)
	}
}

func TestDeviceRepository_UpsertAndGet(t *testing.T) {
	pool := startContainer(t)
	if _, err := pool.Exec(t.Context(), `TRUNCATE devices CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewDeviceRepository(pool)
	ctx := t.Context()

	d := mustDevice(t, "rpi-001", "raspberrypi4", device.StatusAccepted, time.Now())
	if err := repo.Upsert(ctx, d); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	got, err := repo.Get(ctx, d.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != d.Name || got.Status != d.Status || got.DeviceType != d.DeviceType {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	if got.InventoryAttrs["region"] != "eu-west" {
		t.Errorf("inventory_attrs not preserved: %+v", got.InventoryAttrs)
	}
	if got.Tags["env"] != "production" {
		t.Errorf("tags not preserved: %+v", got.Tags)
	}
}

// TestDeviceRepository_UpsertZeroCreatedAtDefaults pins the
// regression where SyncDevices crashed on Mender inventory rows that
// omit `updated_ts`. The InventoryDevice→Device mapping leaves both
// timestamps zero in that case, and the devices table NOT NULLs
// created_at — Upsert defaults the value to now() before issuing the
// INSERT so the worker doesn't get stuck in a retry loop.
func TestDeviceRepository_UpsertZeroCreatedAtDefaults(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewDeviceRepository(pool)
	ctx := t.Context()

	d := device.Device{
		ID:                uuid.New(),
		Status:            device.StatusPending,
		DeviceType:        "raspberrypi4",
		LastInventorySync: time.Now().UTC(),
		InventoryAttrs:    map[string]any{},
		Tags:              map[string]string{},
		// CreatedAt + UpdatedAt left zero deliberately.
	}
	if err := repo.Upsert(ctx, d); err != nil {
		t.Fatalf("Upsert with zero timestamps: %v", err)
	}
	got, err := repo.Get(ctx, d.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.CreatedAt.IsZero() {
		t.Errorf("CreatedAt should be defaulted to now, got zero")
	}
}

func TestDeviceRepository_UpsertReplaces(t *testing.T) {
	pool := startContainer(t)
	if _, err := pool.Exec(t.Context(), `TRUNCATE devices CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewDeviceRepository(pool)
	ctx := t.Context()

	d := mustDevice(t, "rpi-001", "raspberrypi4", device.StatusPending, time.Now())
	if err := repo.Upsert(ctx, d); err != nil {
		t.Fatalf("first upsert: %v", err)
	}

	// Same ID, different status. Upsert should replace.
	d.Status = device.StatusAccepted
	d.Name = "rpi-renamed"
	d.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
	if err := repo.Upsert(ctx, d); err != nil {
		t.Fatalf("second upsert: %v", err)
	}

	got, err := repo.Get(ctx, d.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != device.StatusAccepted {
		t.Errorf("status not updated: %q", got.Status)
	}
	if got.Name != "rpi-renamed" {
		t.Errorf("name not updated: %q", got.Name)
	}
}

func TestDeviceRepository_Delete(t *testing.T) {
	pool := startContainer(t)
	if _, err := pool.Exec(t.Context(), `TRUNCATE devices CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewDeviceRepository(pool)
	ctx := t.Context()

	d := mustDevice(t, "rpi-001", "raspberrypi4", device.StatusAccepted, time.Now())
	if err := repo.Upsert(ctx, d); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := repo.Delete(ctx, d.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := repo.Get(ctx, d.ID); !errors.Is(err, device.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestDeviceRepository_ListFilters(t *testing.T) {
	pool := startContainer(t)
	if _, err := pool.Exec(t.Context(), `TRUNCATE devices CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewDeviceRepository(pool)
	ctx := t.Context()

	now := time.Now().UTC().Truncate(time.Second)
	for i, spec := range []struct {
		name, dt string
		st       device.Status
	}{
		{"rpi-001", "raspberrypi4", device.StatusAccepted},
		{"rpi-002", "raspberrypi4", device.StatusAccepted},
		{"rpi-003", "raspberrypi5", device.StatusPending},
		{"imx-001", "imx8mp", device.StatusRejected},
	} {
		d := mustDevice(t, spec.name, spec.dt, spec.st, now.Add(time.Duration(i)*time.Second))
		if err := repo.Upsert(ctx, d); err != nil {
			t.Fatalf("upsert %s: %v", spec.name, err)
		}
	}

	// All four
	page, err := repo.List(ctx, device.ListFilter{PageRequest: pagination.PageRequest{PageSize: 50}})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if got := len(page.Items); got != 4 {
		t.Errorf("unfiltered = %d, want 4", got)
	}

	// Status accepted
	accepted := device.StatusAccepted
	page, err = repo.List(ctx, device.ListFilter{
		Status:      &accepted,
		PageRequest: pagination.PageRequest{PageSize: 50},
	})
	if err != nil {
		t.Fatalf("list status: %v", err)
	}
	if got := len(page.Items); got != 2 {
		t.Errorf("status accepted = %d, want 2", got)
	}

	// device_type
	page, err = repo.List(ctx, device.ListFilter{
		DeviceType:  "raspberrypi4",
		PageRequest: pagination.PageRequest{PageSize: 50},
	})
	if err != nil {
		t.Fatalf("list device_type: %v", err)
	}
	if got := len(page.Items); got != 2 {
		t.Errorf("device_type rpi4 = %d, want 2", got)
	}

	// search via search_text
	page, err = repo.List(ctx, device.ListFilter{
		Search:      "imx",
		PageRequest: pagination.PageRequest{PageSize: 50},
	})
	if err != nil {
		t.Fatalf("list search: %v", err)
	}
	if got := len(page.Items); got != 1 {
		t.Errorf("search 'imx' = %d, want 1", got)
	}
}

func TestDeviceRepository_Pagination(t *testing.T) {
	pool := startContainer(t)
	if _, err := pool.Exec(t.Context(), `TRUNCATE devices CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewDeviceRepository(pool)
	ctx := t.Context()

	now := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 7; i++ {
		d := mustDevice(t, "dev", "rpi4", device.StatusAccepted, now.Add(time.Duration(i)*time.Second))
		if err := repo.Upsert(ctx, d); err != nil {
			t.Fatalf("upsert %d: %v", i, err)
		}
	}

	page1, err := repo.List(ctx, device.ListFilter{PageRequest: pagination.PageRequest{PageSize: 3}})
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if len(page1.Items) != 3 {
		t.Errorf("page1 = %d, want 3", len(page1.Items))
	}
	if page1.NextCursor == "" {
		t.Fatal("expected next_cursor on partial page")
	}

	page2, err := repo.List(ctx, device.ListFilter{PageRequest: pagination.PageRequest{Cursor: page1.NextCursor, PageSize: 3}})
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if len(page2.Items) != 3 {
		t.Errorf("page2 = %d, want 3", len(page2.Items))
	}

	page3, err := repo.List(ctx, device.ListFilter{PageRequest: pagination.PageRequest{Cursor: page2.NextCursor, PageSize: 3}})
	if err != nil {
		t.Fatalf("page3: %v", err)
	}
	if len(page3.Items) != 1 {
		t.Errorf("page3 = %d, want 1", len(page3.Items))
	}
	if page3.NextCursor != "" {
		t.Errorf("page3 should have empty next_cursor, got %q", page3.NextCursor)
	}
}
