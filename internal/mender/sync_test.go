//go:build test || integration

package mender

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
)

func TestListInventoryDevices_Replay(t *testing.T) {
	httpClient := withRecorder(t, "inventory_devices")
	cfg := liveConfig(t, httpClient)
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	devices, err := c.ListInventoryDevices(t.Context(), 1, 5)
	if err != nil {
		t.Fatalf("ListInventoryDevices: %v", err)
	}
	if len(devices) == 0 {
		t.Fatalf("expected at least one device in the replay cassette")
	}
	for _, d := range devices {
		if d.ID.String() == "00000000-0000-0000-0000-000000000000" {
			t.Errorf("device id is zero: %+v", d)
		}
		if len(d.Attributes) == 0 {
			t.Errorf("device %s has zero attributes (cassette might be stale)", d.ID)
		}
	}
}

func TestInventoryDevice_ToDomain_ExtractsFields(t *testing.T) {
	in := InventoryDevice{
		ID: uuid.MustParse("7ec4e5e2-c105-4f72-92b3-483e67173e98"),
		Attributes: []InventoryAttribute{
			{Scope: "identity", Name: "status", Value: "accepted"},
			{Scope: "identity", Name: "mac", Value: "90:a9:f7:80:3a:31"},
			{Scope: "inventory", Name: "device_type", Value: "raspberrypi4"},
			{Scope: "inventory", Name: "artifact_name", Value: "edgelock-v2.2"},
			{Scope: "system", Name: "check_in_time", Value: "2026-04-29T10:20:57.969Z"},
			{Scope: "tags", Name: "env", Value: "production"},
		},
	}

	d := in.ToDomain()
	if d.Status != device.StatusAccepted {
		t.Errorf("status = %q, want accepted", d.Status)
	}
	if d.DeviceType != "raspberrypi4" {
		t.Errorf("device_type = %q", d.DeviceType)
	}
	if d.InstalledArtifact != "edgelock-v2.2" {
		t.Errorf("artifact = %q", d.InstalledArtifact)
	}
	if d.LastSeenAt == nil || d.LastSeenAt.Year() != 2026 {
		t.Errorf("last_seen_at not parsed: %+v", d.LastSeenAt)
	}
	if d.Tags["env"] != "production" {
		t.Errorf("tags missing env: %+v", d.Tags)
	}
	// All scoped attributes preserved.
	if d.InventoryAttrs["identity.mac"] != "90:a9:f7:80:3a:31" {
		t.Errorf("inventory_attrs missing identity.mac: %+v", d.InventoryAttrs)
	}
}

func TestSyncDevices_Replay(t *testing.T) {
	httpClient := withRecorder(t, "inventory_devices")
	cfg := liveConfig(t, httpClient)
	cfg.MaxRetries = 1 // fast fail in replay mode
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	repo := device.NewFake()
	res, err := SyncDevices(t.Context(), c, repo, 5)
	if err != nil {
		t.Fatalf("SyncDevices: %v", err)
	}
	if res.DevicesFetched == 0 {
		t.Fatalf("expected at least one device fetched")
	}
	if res.DevicesUpserted != res.DevicesFetched {
		t.Errorf("upserted (%d) != fetched (%d)", res.DevicesUpserted, res.DevicesFetched)
	}
}

func TestIsAuthCategory(t *testing.T) {
	if !IsAuthCategory(&Error{Cat: CategoryAuthInvalid}) {
		t.Error("auth_invalid should be auth category")
	}
	if !IsAuthCategory(&Error{Cat: CategoryAuthForbidden}) {
		t.Error("auth_forbidden should be auth category")
	}
	if IsAuthCategory(&Error{Cat: CategoryTransientNetwork}) {
		t.Error("transient_network is not auth category")
	}
	if IsAuthCategory(context.Canceled) {
		t.Error("context.Canceled is not a *mender.Error")
	}
}
