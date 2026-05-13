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
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// seedUncategorizedDevice primes the device fake with a row that
// has no organization_id, mirroring how the worker now syncs new
// devices from Mender Server.
func seedUncategorizedDevice(t *testing.T, srv *Server, devType string) device.Device {
	t.Helper()
	d := device.Device{
		ID:                uuid.New(),
		Name:              "uncat-" + devType,
		Status:            device.StatusAccepted,
		DeviceType:        devType,
		LastInventorySync: time.Now().UTC(),
		CreatedAt:         time.Now().UTC(),
		UpdatedAt:         time.Now().UTC(),
		InventoryAttrs:    map[string]any{},
		Tags:              map[string]string{},
	}
	if err := srv.devices.Upsert(t.Context(), d); err != nil {
		t.Fatalf("seed uncategorized device: %v", err)
	}
	return d
}

func TestClaimByKey_Uncategorized_SingleOrgAutoPlaceOnAccept(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, acme.ID, organization.RoleMember); err != nil {
		t.Fatalf("add alice: %v", err)
	}
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("add bob: %v", err)
	}
	dev := seedUncategorizedDevice(t, srv, "raspberrypi4")
	key := fetchDeviceClaimKey(t, srv, dev.ID)

	// Alice submits the key. Single-org member → no body org_id needed.
	aliceSess, aliceCSRF, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	body, _ := json.Marshal(dto.CreateClaimByKeyRequest{Key: key})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/me/claims/by-key", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+aliceSess+"; mc_csrf="+aliceCSRF)
	req.Header.Set("X-CSRF-Token", aliceCSRF)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		resp.Body.Close()
		t.Fatalf("submit status = %d", resp.StatusCode)
	}
	var created dto.ClaimResponse
	if decErr := json.NewDecoder(resp.Body).Decode(&created); decErr != nil {
		resp.Body.Close()
		t.Fatalf("decode: %v", decErr)
	}
	resp.Body.Close()
	if created.OrganizationID != acme.ID {
		t.Errorf("submitted claim org_id = %s, want %s", created.OrganizationID, acme.ID)
	}

	// Bob (org admin) accepts. Device should auto-place into Acme.
	bobSess, bobCSRF, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")
	acceptBody, _ := json.Marshal(dto.ResolveClaimRequest{Note: "lgtm"})
	req2, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/claims/"+created.ID.String()+"/accept", bytes.NewReader(acceptBody))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Cookie", "mc_session="+bobSess+"; mc_csrf="+bobCSRF)
	req2.Header.Set("X-CSRF-Token", bobCSRF)
	resp2, err := httpSrv.Client().Do(req2)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("accept status = %d", resp2.StatusCode)
	}

	got, err := srv.devices.Get(t.Context(), dev.ID)
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	if got.OrganizationID == nil {
		t.Fatalf("device still uncategorized after accept")
	}
	if *got.OrganizationID != acme.ID {
		t.Errorf("device org = %s, want %s", *got.OrganizationID, acme.ID)
	}

	// device.organization_set audit event emitted.
	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionDeviceOrganizationSet })
	if !ok {
		t.Fatalf("missing device.organization_set audit event")
	}
	if e.Subject.ID != dev.ID.String() {
		t.Errorf("subject = %+v", e.Subject)
	}
	if reason := e.Metadata["reason"]; reason != "claim_accept" {
		t.Errorf("reason = %v, want claim_accept", reason)
	}
}

func TestClaimByKey_Uncategorized_ZeroOrg422(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	// Alice is not a member of any org.
	dev := seedUncategorizedDevice(t, srv, "raspberrypi4")
	key := fetchDeviceClaimKey(t, srv, dev.ID)

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	body, _ := json.Marshal(dto.CreateClaimByKeyRequest{Key: key})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/me/claims/by-key", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

func TestClaimByKey_Uncategorized_MultiOrgWithoutPick422(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, acme.ID, organization.RoleMember)
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, other.ID, organization.RoleMember)
	dev := seedUncategorizedDevice(t, srv, "raspberrypi4")
	key := fetchDeviceClaimKey(t, srv, dev.ID)

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	body, _ := json.Marshal(dto.CreateClaimByKeyRequest{Key: key})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/me/claims/by-key", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

func TestClaimByKey_Uncategorized_MultiOrgWithPickHappy(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, acme.ID, organization.RoleMember)
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, other.ID, organization.RoleMember)
	dev := seedUncategorizedDevice(t, srv, "raspberrypi4")
	key := fetchDeviceClaimKey(t, srv, dev.ID)

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	otherID := other.ID
	body, _ := json.Marshal(dto.CreateClaimByKeyRequest{Key: key, OrganizationID: &otherID})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/me/claims/by-key", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ClaimResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.OrganizationID != other.ID {
		t.Errorf("claim org = %s, want %s", got.OrganizationID, other.ID)
	}
}

func TestPatchDeviceOrganization_NullUncategorizes(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	dev := seedDeviceInOrg(t, srv, acme.ID, "raspberrypi4")

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	body, _ := json.Marshal(dto.MoveDeviceRequest{OrganizationID: nil})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch,
		httpSrv.URL+"/api/v1/devices/"+dev.ID.String()+"/organization", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	got, err := srv.devices.Get(t.Context(), dev.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.OrganizationID != nil {
		t.Errorf("device org = %v, want nil", got.OrganizationID)
	}

	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionDeviceOrganizationSet })
	if !ok {
		t.Fatalf("missing device.organization_set audit event")
	}
	if reason := e.Metadata["reason"]; reason != "admin_patch" {
		t.Errorf("reason = %v, want admin_patch", reason)
	}
	if newOrg := e.Metadata["new_org_id"]; newOrg != nil {
		t.Errorf("new_org_id = %v, want nil", newOrg)
	}
}
