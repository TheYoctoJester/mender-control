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
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// seedDeviceInOrg primes the device fake with a row in a specific
// org. The handler tests reach through srv to grab the fake instead
// of going through the worker sync path.
func seedDeviceInOrg(t *testing.T, srv *Server, orgID uuid.UUID, devType string) device.Device {
	t.Helper()
	d := device.Device{
		ID:                uuid.New(),
		Name:              "test-" + devType,
		Status:            device.StatusAccepted,
		DeviceType:        devType,
		LastInventorySync: time.Now().UTC(),
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
		OrganizationID:    &orgID,
		InventoryAttrs:    map[string]any{},
		Tags:              map[string]string{},
	}
	if err := srv.devices.Upsert(t.Context(), d); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	return d
}

func TestListDevices_OrgAdminScopedToOwnOrgs(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleAdmin)

	mine := seedDeviceInOrg(t, srv, acme.ID, "raspberrypi4")
	_ = seedDeviceInOrg(t, srv, other.ID, "raspberrypi4")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/devices", sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ListDevicesResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].ID != mine.ID {
		t.Errorf("expected only acme device, got %d items: %+v", len(got.Items), got.Items)
	}
}

func TestListDeviceTypes_OrgScopedAndDistinct(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleAdmin)

	// Acme has rpi4 and nuc; Other has the leaked-device-type. Bob
	// must only see rpi4 + nuc (deduped, sorted).
	seedDeviceInOrg(t, srv, acme.ID, "raspberrypi4")
	seedDeviceInOrg(t, srv, acme.ID, "raspberrypi4") // dupe device_type
	seedDeviceInOrg(t, srv, acme.ID, "nuc")
	seedDeviceInOrg(t, srv, other.ID, "leaked-device-type")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/devices/device-types", sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ListDeviceTypesResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := []string{"nuc", "raspberrypi4"}
	if len(got.Items) != len(want) || got.Items[0] != want[0] || got.Items[1] != want[1] {
		t.Errorf("expected %v, got %v", want, got.Items)
	}
}

func TestListDeviceTypes_RegularUserForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, "alice@example.com", "pw-pwwwwwwww")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/devices/device-types", sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestListDevices_RegularUserForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, "alice@example.com", "pw-pwwwwwwww")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/devices", sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestGetDevice_OrgAdminCannotSeeOtherOrgsDevice(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleAdmin)

	otherDev := seedDeviceInOrg(t, srv, other.ID, "raspberrypi4")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/devices/"+otherDev.ID.String(), sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestAssignOwnership_CrossOrgGuard(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	// bob is in Other, not Acme. Device is in Acme.
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, other.ID, organization.RoleMember)
	dev := seedDeviceInOrg(t, srv, acme.ID, "raspberrypi4")

	body, _ := json.Marshal(dto.AssignOwnershipRequest{
		DeviceID: dev.ID, OwnerID: bob.ID,
	})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/ownerships", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 (cross-org guard)", resp.StatusCode)
	}

	// Now make bob a member of Acme too; the same call should succeed.
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleMember)
	req2, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/ownerships", bytes.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req2.Header.Set("X-CSRF-Token", csrf)
	resp2, err := httpSrv.Client().Do(req2)
	if err != nil {
		t.Fatalf("POST 2: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusCreated {
		t.Errorf("status after share = %d, want 201", resp2.StatusCode)
	}
}

// TestMyDevices_OwnedOnly pins the post-by-key-rework visibility:
// /me/devices is strictly the caller's owned devices. Unassigned
// org peers (formerly broadened by slice 11) are no longer
// visible — a member discovers an unowned device by holding its
// claim key, not by browsing the org's pool.
func TestMyDevices_OwnedOnly(t *testing.T) {
	httpSrv, repo, _, _, _, devFake, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleMember)

	owned := seedDeviceInOrg(t, srv, acme.ID, "raspberrypi4")
	devFake.SetActiveOwner(owned.ID, bob.ID)
	unassignedAcme := seedDeviceInOrg(t, srv, acme.ID, "imx93")
	unassignedOther := seedDeviceInOrg(t, srv, other.ID, "raspberrypi4")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/devices", sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ListDevicesResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}

	visible := map[uuid.UUID]bool{}
	for _, d := range got.Items {
		visible[d.ID] = true
	}
	if !visible[owned.ID] {
		t.Errorf("expected owned device visible")
	}
	if visible[unassignedAcme.ID] {
		t.Errorf("unassigned device in bob's org must NOT be visible anymore: %v", unassignedAcme.ID)
	}
	if visible[unassignedOther.ID] {
		t.Errorf("device in unrelated org must NOT be visible: %v", unassignedOther.ID)
	}
	if len(got.Items) != 1 {
		t.Errorf("expected exactly 1 visible device (the owned one), got %d", len(got.Items))
	}
}

func TestMoveDevice_PlatformAdminOnly(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	dev := seedDeviceInOrg(t, srv, acme.ID, "raspberrypi4")

	otherID := other.ID
	body, _ := json.Marshal(dto.MoveDeviceRequest{OrganizationID: &otherID})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch, httpSrv.URL+"/api/v1/devices/"+dev.ID.String()+"/organization", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d", resp.StatusCode)
	}
	got, err := srv.devices.Get(t.Context(), dev.ID)
	if err != nil {
		t.Fatalf("get after move: %v", err)
	}
	if got.OrganizationID == nil || *got.OrganizationID != other.ID {
		t.Errorf("after move org = %v, want %s", got.OrganizationID, other.ID)
	}
}

func TestListDevices_OrgSwitcherNarrowsForPlatformAdmin(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	a, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "A"})
	b, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "B"})
	da := seedDeviceInOrg(t, srv, a.ID, "raspberrypi4")
	_ = seedDeviceInOrg(t, srv, b.ID, "raspberrypi4")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet,
		httpSrv.URL+"/api/v1/devices?organization_id="+a.ID.String(), sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var page struct {
		Items []struct {
			ID uuid.UUID `json:"id"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != da.ID {
		t.Fatalf("org filter should return only org A's device, got %+v", page.Items)
	}
}

func TestListDevices_OrgSwitcherRejectsOutOfScopeOrg(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleAdmin)

	// Asking for an org bob can't see is a 403, not a silent full list.
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodGet,
		httpSrv.URL+"/api/v1/devices?organization_id="+other.ID.String(), sess, csrf, nil))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}
