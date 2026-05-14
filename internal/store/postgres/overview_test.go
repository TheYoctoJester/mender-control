//go:build integration

package postgres

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
)

func TestOverviewRepository_Snapshot(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)

	deviceRepo := NewDeviceRepository(pool)
	channelRepo := NewChannelRepository(pool)
	overviewRepo := NewOverviewRepository(pool)

	// Seed: 1 admin, 2 end users (one subscribed, one not), 3
	// devices in mixed states, 1 channel + 1 listing + 1 subscriber.
	admin := seedAdmin(t, pool, "admin@example.com")
	alice := seedEndUser(t, pool, "alice@example.com")
	_ = seedEndUser(t, pool, "bob@example.com") // not subscribed

	for i, status := range []device.Status{
		device.StatusAccepted,
		device.StatusAccepted,
		device.StatusPending,
	} {
		d := device.Device{
			ID:                uuid.New(),
			Status:            status,
			DeviceType:        "tester",
			LastInventorySync: time.Now().UTC(),
			InventoryAttrs:    map[string]any{},
			Tags:              map[string]string{},
		}
		_ = i
		if err := deviceRepo.Upsert(t.Context(), d); err != nil {
			t.Fatalf("seed device: %v", err)
		}
	}

	cat, err := channelRepo.CreateChannel(t.Context(), channel.Channel{Name: "Industrial", Visible: true})
	if err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	rel, err := channelRepo.CreateListing(t.Context(), channel.Listing{
		Name:              "WidgetOS 1.0",
		MenderReleaseName: "widgetos-1.0",
	})
	if err != nil {
		t.Fatalf("seed listing: %v", err)
	}
	if attErr := channelRepo.AttachListing(t.Context(), cat.ID, rel.ID, &admin.ID); attErr != nil {
		t.Fatalf("attach: %v", attErr)
	}
	if subErr := channelRepo.AddSubscriber(t.Context(), cat.ID, alice.ID, &admin.ID); subErr != nil {
		t.Fatalf("subscribe: %v", subErr)
	}

	snap, err := overviewRepo.Snapshot(t.Context())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snap.Devices.Total != 3 || snap.Devices.Accepted != 2 || snap.Devices.Pending != 1 {
		t.Errorf("device counts wrong: %+v", snap.Devices)
	}
	if snap.Channels.Channels != 1 || snap.Channels.VisibleChannels != 1 {
		t.Errorf("channel counts wrong: %+v", snap.Channels)
	}
	if snap.Channels.Listings != 1 {
		t.Errorf("listings count = %d, want 1", snap.Channels.Listings)
	}
	if snap.Channels.SubscribedUsers != 1 {
		t.Errorf("subscribed users = %d, want 1 (alice only)", snap.Channels.SubscribedUsers)
	}
	if snap.Deployments.Total != 0 {
		t.Errorf("deployment total = %d, want 0 (nothing seeded)", snap.Deployments.Total)
	}
	if snap.GeneratedAt.IsZero() {
		t.Errorf("GeneratedAt should be populated")
	}
}

func TestOverviewRepository_SnapshotForOrgs(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)

	orgRepo := NewOrganizationRepository(pool)
	deviceRepo := NewDeviceRepository(pool)
	overviewRepo := NewOverviewRepository(pool)

	acme, err := orgRepo.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	other, err := orgRepo.CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	if err != nil {
		t.Fatalf("create other org: %v", err)
	}

	// 3 devices in Acme (2 accepted rpi4, 1 pending nuc), 1 device
	// in Other org (accepted rpi4 — should NOT count). One
	// uncategorized device (should not count either).
	seedDevice := func(orgID *uuid.UUID, status device.Status, deviceType string) {
		t.Helper()
		d := device.Device{
			ID:                uuid.New(),
			Status:            status,
			DeviceType:        deviceType,
			OrganizationID:    orgID,
			LastInventorySync: time.Now().UTC(),
			InventoryAttrs:    map[string]any{},
			Tags:              map[string]string{},
		}
		if err := deviceRepo.Upsert(t.Context(), d); err != nil {
			t.Fatalf("seed device: %v", err)
		}
	}
	acmeID, otherID := acme.ID, other.ID
	seedDevice(&acmeID, device.StatusAccepted, "raspberrypi4")
	seedDevice(&acmeID, device.StatusAccepted, "raspberrypi4")
	seedDevice(&acmeID, device.StatusPending, "nuc")
	seedDevice(&otherID, device.StatusAccepted, "raspberrypi4")
	seedDevice(nil, device.StatusAccepted, "raspberrypi4")

	snap, err := overviewRepo.SnapshotForOrgs(t.Context(), []uuid.UUID{acme.ID})
	if err != nil {
		t.Fatalf("SnapshotForOrgs: %v", err)
	}
	if snap.Devices.Total != 3 || snap.Devices.Accepted != 2 || snap.Devices.Pending != 1 {
		t.Errorf("device counts wrong: %+v", snap.Devices)
	}
	if len(snap.DeviceTypes) != 2 {
		t.Fatalf("device-type rows = %d, want 2", len(snap.DeviceTypes))
	}
	// Ordering: rpi4 (count 2) before nuc (count 1).
	if snap.DeviceTypes[0].DeviceType != "raspberrypi4" || snap.DeviceTypes[0].Count != 2 {
		t.Errorf("first device-type row = %+v, want {raspberrypi4, 2}", snap.DeviceTypes[0])
	}
	if snap.DeviceTypes[1].DeviceType != "nuc" || snap.DeviceTypes[1].Count != 1 {
		t.Errorf("second device-type row = %+v, want {nuc, 1}", snap.DeviceTypes[1])
	}
}

func TestOverviewRepository_SnapshotForOrgs_EmptySliceIsZero(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	overviewRepo := NewOverviewRepository(pool)

	snap, err := overviewRepo.SnapshotForOrgs(t.Context(), nil)
	if err != nil {
		t.Fatalf("SnapshotForOrgs(nil): %v", err)
	}
	if snap.Devices.Total != 0 {
		t.Errorf("empty-orgs total = %d, want 0", snap.Devices.Total)
	}
	if len(snap.DeviceTypes) != 0 {
		t.Errorf("empty-orgs DeviceTypes = %v, want empty", snap.DeviceTypes)
	}
}

func TestOverviewRepository_SnapshotForOwner(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)

	deviceRepo := NewDeviceRepository(pool)
	overviewRepo := NewOverviewRepository(pool)
	ownershipRepo := NewOwnershipRepository(pool)
	alice := seedEndUser(t, pool, "alice@example.com")
	admin := seedAdmin(t, pool, "admin@example.com")

	// Three devices. Alice owns the first two (one accepted, one
	// pending); the third has no owner.
	d1 := device.Device{ID: uuid.New(), Status: device.StatusAccepted, DeviceType: "rpi4", LastInventorySync: time.Now().UTC(), InventoryAttrs: map[string]any{}, Tags: map[string]string{}}
	d2 := device.Device{ID: uuid.New(), Status: device.StatusPending, DeviceType: "rpi4", LastInventorySync: time.Now().UTC(), InventoryAttrs: map[string]any{}, Tags: map[string]string{}}
	d3 := device.Device{ID: uuid.New(), Status: device.StatusAccepted, DeviceType: "nuc", LastInventorySync: time.Now().UTC(), InventoryAttrs: map[string]any{}, Tags: map[string]string{}}
	for _, d := range []device.Device{d1, d2, d3} {
		if err := deviceRepo.Upsert(t.Context(), d); err != nil {
			t.Fatalf("seed device: %v", err)
		}
	}
	if _, err := ownershipRepo.Assign(t.Context(), d1.ID, alice.ID, admin.ID, ""); err != nil {
		t.Fatalf("assign d1: %v", err)
	}
	if _, err := ownershipRepo.Assign(t.Context(), d2.ID, alice.ID, admin.ID, ""); err != nil {
		t.Fatalf("assign d2: %v", err)
	}

	snap, err := overviewRepo.SnapshotForOwner(t.Context(), alice.ID)
	if err != nil {
		t.Fatalf("SnapshotForOwner: %v", err)
	}
	if snap.Devices.Total != 2 || snap.Devices.Accepted != 1 || snap.Devices.Pending != 1 {
		t.Errorf("alice counts wrong: %+v", snap.Devices)
	}

	// A user with no owned devices gets a zero snapshot (not an error).
	zero, err := overviewRepo.SnapshotForOwner(t.Context(), admin.ID)
	if err != nil {
		t.Fatalf("SnapshotForOwner(admin): %v", err)
	}
	if zero.Devices.Total != 0 {
		t.Errorf("admin owns no devices; total = %d, want 0", zero.Devices.Total)
	}
}
