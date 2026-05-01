//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/catalog"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

func newCatalogEntry(name, releaseName string, channel catalog.Channel, deviceTypes []string) catalog.CatalogEntry {
	return catalog.CatalogEntry{
		Name:              name,
		MenderReleaseName: releaseName,
		Description:       "desc",
		Changelog:         "log",
		Channel:           channel,
		Visible:           true,
		DeviceTypes:       deviceTypes,
	}
}

func seedDeviceWithType(t *testing.T, pool *pgxpool.Pool, deviceType string) device.Device {
	t.Helper()
	repo := NewDeviceRepository(pool)
	d := device.Device{
		ID:                uuid.New(),
		Status:            device.StatusAccepted,
		DeviceType:        deviceType,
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

func TestCatalogRepository_CreateAndGet(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewCatalogRepository(pool)

	created, err := repo.Create(t.Context(), newCatalogEntry("WidgetOS 3.2.1", "widgetos-3.2.1", catalog.ChannelStable, []string{"raspberrypi4"}))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == uuid.Nil {
		t.Errorf("Create returned zero ID")
	}

	got, err := repo.Get(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != created.Name || got.MenderReleaseName != created.MenderReleaseName {
		t.Errorf("Get round-trip mismatch: %+v vs %+v", got, created)
	}
	if len(got.DeviceTypes) != 1 || got.DeviceTypes[0] != "raspberrypi4" {
		t.Errorf("DeviceTypes did not round-trip: %v", got.DeviceTypes)
	}
}

func TestCatalogRepository_DuplicateReleaseName(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewCatalogRepository(pool)

	if _, err := repo.Create(t.Context(), newCatalogEntry("First", "rel-1", catalog.ChannelStable, nil)); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	_, err := repo.Create(t.Context(), newCatalogEntry("Second", "rel-1", catalog.ChannelBeta, nil))
	if !errors.Is(err, catalog.ErrAlreadyExists) {
		t.Errorf("want ErrAlreadyExists, got %v", err)
	}
}

func TestCatalogRepository_UpdateAndDelete(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewCatalogRepository(pool)

	created, err := repo.Create(t.Context(), newCatalogEntry("v1", "rel-x", catalog.ChannelStable, []string{"a"}))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	created.Name = "v1.1"
	created.DeviceTypes = []string{"a", "b"}
	created.Visible = false
	updated, err := repo.Update(t.Context(), created)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Name != "v1.1" || updated.Visible || len(updated.DeviceTypes) != 2 {
		t.Errorf("Update did not apply: %+v", updated)
	}

	if err := repo.Delete(t.Context(), updated.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.Get(t.Context(), updated.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("post-Delete Get: want ErrNotFound, got %v", err)
	}
}

func TestCatalogRepository_AdminListFilters(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewCatalogRepository(pool)

	mustCreate := func(e catalog.CatalogEntry) {
		if _, err := repo.Create(t.Context(), e); err != nil {
			t.Fatalf("Create %s: %v", e.MenderReleaseName, err)
		}
	}
	mustCreate(newCatalogEntry("Alpha", "alpha", catalog.ChannelStable, []string{"pi"}))
	mustCreate(newCatalogEntry("Beta", "beta", catalog.ChannelBeta, []string{"pi"}))
	mustCreate(newCatalogEntry("Internal", "internal", catalog.ChannelInternal, []string{"pi"}))
	hidden := catalog.CatalogEntry{
		Name: "Hidden", MenderReleaseName: "hidden", Channel: catalog.ChannelStable,
		Visible: false, DeviceTypes: []string{"pi"},
	}
	mustCreate(hidden)

	stable := catalog.ChannelStable
	pageStable, err := repo.List(t.Context(), catalog.ListFilter{Channel: &stable, PageRequest: pagination.PageRequest{}})
	if err != nil {
		t.Fatalf("List(stable): %v", err)
	}
	if len(pageStable.Items) != 2 {
		t.Errorf("expected 2 stable entries, got %d", len(pageStable.Items))
	}

	yes := true
	pageVisible, err := repo.List(t.Context(), catalog.ListFilter{Visible: &yes, PageRequest: pagination.PageRequest{}})
	if err != nil {
		t.Fatalf("List(visible): %v", err)
	}
	if len(pageVisible.Items) != 3 {
		t.Errorf("expected 3 visible entries (stable+beta+internal), got %d", len(pageVisible.Items))
	}
}

func TestCatalogRepository_ListForEndUser_FiltersByOwnedDeviceTypes(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	cat := NewCatalogRepository(pool)
	owns := NewOwnershipRepository(pool)

	// User alice owns a pi, bob owns nothing.
	alice := seedEndUser(t, pool, "alice@example.com")
	bob := seedEndUser(t, pool, "bob@example.com")
	admin := seedAdmin(t, pool, "admin@example.com")
	pi := seedDeviceWithType(t, pool, "raspberrypi4")
	if _, err := owns.Assign(t.Context(), pi.ID, alice.ID, admin.ID, ""); err != nil {
		t.Fatalf("assign pi to alice: %v", err)
	}

	// Three catalog rows, only one is end-user-eligible for alice:
	// - "for-pi": stable, visible, published, device_types=["raspberrypi4"]
	// - "draft": stable, visible, NOT published — drafts are admin-only
	// - "internal": internal channel — never end-user visible
	// - "for-other": stable, visible, published, device_types=["nuc"] — no overlap
	now := time.Now().UTC()
	publish := func(e catalog.CatalogEntry) catalog.CatalogEntry {
		ts := now
		by := admin.ID
		e.PublishedAt = &ts
		e.PublishedBy = &by
		return e
	}
	mustCreate := func(e catalog.CatalogEntry) {
		if _, err := cat.Create(t.Context(), e); err != nil {
			t.Fatalf("Create %s: %v", e.MenderReleaseName, err)
		}
	}
	mustCreate(publish(newCatalogEntry("Pi", "for-pi", catalog.ChannelStable, []string{"raspberrypi4"})))
	mustCreate(newCatalogEntry("Draft", "draft", catalog.ChannelStable, []string{"raspberrypi4"}))
	mustCreate(publish(newCatalogEntry("Internal", "internal", catalog.ChannelInternal, []string{"raspberrypi4"})))
	mustCreate(publish(newCatalogEntry("Other", "for-other", catalog.ChannelStable, []string{"nuc"})))

	page, err := cat.ListForEndUser(t.Context(), alice.ID, catalog.ListFilter{})
	if err != nil {
		t.Fatalf("ListForEndUser(alice): %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].MenderReleaseName != "for-pi" {
		t.Errorf("alice should see only 'for-pi'; got %+v", page.Items)
	}

	pageBob, err := cat.ListForEndUser(t.Context(), bob.ID, catalog.ListFilter{})
	if err != nil {
		t.Fatalf("ListForEndUser(bob): %v", err)
	}
	if len(pageBob.Items) != 0 {
		t.Errorf("bob owns nothing, should see 0 entries; got %d", len(pageBob.Items))
	}
}

func TestCatalogRepository_DeleteUnknown(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewCatalogRepository(pool)
	if err := repo.Delete(t.Context(), uuid.New()); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}
