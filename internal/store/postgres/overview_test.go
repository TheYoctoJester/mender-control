//go:build integration

package postgres

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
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
