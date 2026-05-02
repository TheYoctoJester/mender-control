//go:build test || integration

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func seedFakeDevice(t *testing.T, df *device.Fake, status device.Status) device.Device {
	t.Helper()
	d := device.Device{
		ID:                uuid.New(),
		Status:            status,
		DeviceType:        "tester",
		LastInventorySync: time.Now().UTC(),
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
		InventoryAttrs:    map[string]any{},
		Tags:              map[string]string{},
	}
	if err := df.Upsert(t.Context(), d); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	return d
}

func TestAssignOwnership_HappyPath(t *testing.T) {
	srv, repo, _, _, _, df := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	enduser := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	dev := seedFakeDevice(t, df, device.StatusAccepted)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")

	req := dto.AssignOwnershipRequest{DeviceID: dev.ID, OwnerID: enduser.ID, Notes: "hers"}
	body, _ := json.Marshal(req)
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/ownerships", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /ownerships: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}

	var out dto.OwnershipResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.OwnerID != enduser.ID || out.DeviceID != dev.ID {
		t.Errorf("response wrong: %+v", out)
	}
}

func TestAssignOwnership_AdminTargetIsAllowed(t *testing.T) {
	// 04-domain-model.md §4.2 (revised 2026-05-01): admins can own
	// devices, intentionally. The handler still rejects disabled
	// users, exercised in TestAssignOwnership_RejectsDisabledTarget
	// below.
	srv, repo, _, _, _, df := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	otherAdmin := seedUser(t, repo, "admin2@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	dev := seedFakeDevice(t, df, device.StatusAccepted)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")

	req := dto.AssignOwnershipRequest{DeviceID: dev.ID, OwnerID: otherAdmin.ID}
	body, _ := json.Marshal(req)
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/ownerships", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /ownerships: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("status = %d, want 201", resp.StatusCode)
	}
}

func TestAssignOwnership_RejectsDisabledTarget(t *testing.T) {
	srv, repo, _, _, _, df := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	disabled := seedUser(t, repo, "disabled@example.com", "pw-pwwwwwwww", user.RoleRegular)
	// Flip the seeded user into the disabled state on the repo so
	// the handler's status check fires.
	if err := repo.SetStatus(t.Context(), disabled.ID, user.StatusDisabled); err != nil {
		t.Fatalf("disable: %v", err)
	}
	dev := seedFakeDevice(t, df, device.StatusAccepted)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")

	req := dto.AssignOwnershipRequest{DeviceID: dev.ID, OwnerID: disabled.ID}
	body, _ := json.Marshal(req)
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/ownerships", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /ownerships: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 (disabled target refused)", resp.StatusCode)
	}
}

func TestAssignOwnership_409OnDouble_200OnReassign(t *testing.T) {
	srv, repo, _, _, _, df := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	a := seedUser(t, repo, "a@example.com", "pw-pwwwwwwww", user.RoleRegular)
	b := seedUser(t, repo, "b@example.com", "pw-pwwwwwwww", user.RoleRegular)
	dev := seedFakeDevice(t, df, device.StatusAccepted)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	post := func(req dto.AssignOwnershipRequest) *http.Response {
		body, _ := json.Marshal(req)
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/ownerships", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
		r.Header.Set("X-CSRF-Token", csrf)
		resp, _ := srv.Client().Do(r)
		return resp
	}

	resp1 := post(dto.AssignOwnershipRequest{DeviceID: dev.ID, OwnerID: a.ID})
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("first: status = %d, want 201", resp1.StatusCode)
	}
	resp1.Body.Close()

	resp2 := post(dto.AssignOwnershipRequest{DeviceID: dev.ID, OwnerID: b.ID})
	if resp2.StatusCode != http.StatusConflict {
		t.Errorf("second (no reassign): status = %d, want 409", resp2.StatusCode)
	}
	resp2.Body.Close()

	resp3 := post(dto.AssignOwnershipRequest{DeviceID: dev.ID, OwnerID: b.ID, Reassign: true})
	if resp3.StatusCode != http.StatusCreated {
		t.Errorf("reassign: status = %d, want 201", resp3.StatusCode)
	}
	resp3.Body.Close()
}

func TestUnassignOwnership_204AndThen404(t *testing.T) {
	srv, repo, _, _, _, df := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	a := seedUser(t, repo, "a@example.com", "pw-pwwwwwwww", user.RoleRegular)
	dev := seedFakeDevice(t, df, device.StatusAccepted)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	body, _ := json.Marshal(dto.AssignOwnershipRequest{DeviceID: dev.ID, OwnerID: a.ID})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/ownerships", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)
	if resp, err := srv.Client().Do(r); err != nil {
		t.Fatalf("seed assign do: %v", err)
	} else if resp.StatusCode != http.StatusCreated {
		_ = resp.Body.Close()
		t.Fatalf("seed assign: status = %d", resp.StatusCode)
	} else {
		_ = resp.Body.Close()
	}

	del := func() int {
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, srv.URL+"/api/v1/ownerships/by-device/"+dev.ID.String(), nil)
		r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
		r.Header.Set("X-CSRF-Token", csrf)
		resp, _ := srv.Client().Do(r)
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := del(); got != http.StatusNoContent {
		t.Errorf("first DELETE: status = %d, want 204", got)
	}
	if got := del(); got != http.StatusNotFound {
		t.Errorf("second DELETE: status = %d, want 404", got)
	}
}

func TestListMyDevices_FiltersByCallerOwnership(t *testing.T) {
	srv, repo, _, _, _, df := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	d1 := seedFakeDevice(t, df, device.StatusAccepted)
	d2 := seedFakeDevice(t, df, device.StatusAccepted)
	_ = seedFakeDevice(t, df, device.StatusAccepted) // unowned

	// Wire ownerships into the device fake (the fake's owner table is
	// independent of the ownership fake). Reproduce the equivalent
	// state on both: the ownership fake for any direct repo lookups,
	// and the device fake's owners map for List filtering.
	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	assign := func(deviceID, ownerID uuid.UUID) {
		body, _ := json.Marshal(dto.AssignOwnershipRequest{DeviceID: deviceID, OwnerID: ownerID})
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/ownerships", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
		r.Header.Set("X-CSRF-Token", csrf)
		resp, _ := srv.Client().Do(r)
		resp.Body.Close()
		df.SetActiveOwner(deviceID, ownerID)
	}
	assign(d1.ID, alice.ID)
	assign(d2.ID, bob.ID)

	// Alice logs in and reads /me/devices.
	aliceSess, aliceCSRF, _ := login(t, srv, alice.Email, "pw-pwwwwwwww")
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/me/devices", nil)
	r.Header.Set("Cookie", "mc_session="+aliceSess+"; mc_csrf="+aliceCSRF)
	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET /me/devices: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var page dto.ListDevicesResponse
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("alice should see 1 device, got %d (%v)", len(page.Items), page.Items)
	}
	if page.Items[0].ID != d1.ID {
		t.Errorf("expected d1 (%s), got %s", d1.ID, page.Items[0].ID)
	}
	if page.Items[0].ActiveOwnerID == nil || *page.Items[0].ActiveOwnerID != alice.ID {
		t.Errorf("expected active_owner_id == alice.ID; got %v", page.Items[0].ActiveOwnerID)
	}
}
