//go:build test || integration

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// fetchDeviceClaimKey is a unit-test helper that pulls the
// auto-derived claim key out of the device fake so callers don't
// hard-code the UUID slice in every test.
func fetchDeviceClaimKey(t *testing.T, srv *Server, deviceID uuid.UUID) string {
	t.Helper()
	d, err := srv.devices.Get(t.Context(), deviceID)
	if err != nil {
		t.Fatalf("device get: %v", err)
	}
	return d.ClaimKey
}

func TestCreateClaimByKey_HappyPath(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	_, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	key := fetchDeviceClaimKey(t, srv, deviceID)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateClaimByKeyRequest{Key: key, Note: "via key"})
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
	if got.DeviceID != deviceID {
		t.Errorf("device_id = %v, want %v", got.DeviceID, deviceID)
	}
	if got.Status != "pending" {
		t.Errorf("status = %q", got.Status)
	}
	// Audit: reuses claim.create with method=by_key in metadata.
	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionClaimCreate })
	if !ok {
		t.Fatalf("missing claim.create audit event")
	}
	if m := e.Metadata["method"]; m != "by_key" {
		t.Errorf("audit metadata.method = %v, want by_key", m)
	}
}

func TestCreateClaimByKey_UnknownKey404(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	_, _, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateClaimByKeyRequest{Key: "deadbeef"})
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
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestCreateClaimByKey_CrossOrg404(t *testing.T) {
	// Alice is a member of "Acme"; the device sits in "Other".
	// She should not be able to claim, and the response must
	// collapse to 404 (existence not disclosed) — not 422 / 403,
	// either of which would let her enumerate keys across orgs.
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, acme.ID, organization.RoleMember); err != nil {
		t.Fatalf("add member: %v", err)
	}
	d := seedDeviceInOrg(t, srv, other.ID, "raspberrypi4")
	key := fetchDeviceClaimKey(t, srv, d.ID)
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
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestCreateClaimByKey_AlreadyOwned404(t *testing.T) {
	// Existence not disclosed when the device is already taken,
	// same as the cross-org case. Owner is a different alice; the
	// caller, bob, is a member of the same org but can't see the
	// key resolution outcome.
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, acme.ID, organization.RoleMember); err != nil {
		t.Fatalf("add alice: %v", err)
	}
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleMember); err != nil {
		t.Fatalf("add bob: %v", err)
	}
	d := seedDeviceInOrg(t, srv, acme.ID, "raspberrypi4")
	// Pre-assign the device to alice via the ownership fake so
	// the by-key path sees a populated active owner.
	if _, err := srv.ownerships.Assign(t.Context(), d.ID, alice.ID, alice.ID, ""); err != nil {
		t.Fatalf("seed ownership: %v", err)
	}
	key := fetchDeviceClaimKey(t, srv, d.ID)
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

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
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestCreateClaimByKey_RejectsPlatformAdmin(t *testing.T) {
	// Platform admins have direct-assign powers and the
	// two-person check doesn't apply; the by-key path 422s them
	// the same way the device-id path does.
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	d := seedDeviceInOrg(t, srv, org.ID, "raspberrypi4")
	key := fetchDeviceClaimKey(t, srv, d.ID)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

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
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
}

func TestRegenerateClaimKey_HappyPath(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	// Set up: an org admin in the device's org regenerates the key.
	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	orgAdmin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), orgAdmin.ID, org.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("add admin: %v", err)
	}
	d := seedDeviceInOrg(t, srv, org.ID, "raspberrypi4")
	oldKey := fetchDeviceClaimKey(t, srv, d.ID)
	sess, csrf, _ := login(t, httpSrv, orgAdmin.Email, "pw-pwwwwwwww")

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/devices/"+d.ID.String()+"/claim-key/regenerate", nil)
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.RegenerateClaimKeyResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ClaimKey == "" || got.ClaimKey == oldKey {
		t.Fatalf("claim_key = %q (old = %q); want fresh value", got.ClaimKey, oldKey)
	}
	if len(got.ClaimKey) != 8 {
		t.Errorf("claim_key length = %d, want 8", len(got.ClaimKey))
	}
	// The persisted value matches.
	now := fetchDeviceClaimKey(t, srv, d.ID)
	if now != got.ClaimKey {
		t.Errorf("persisted key = %q, response = %q", now, got.ClaimKey)
	}
	// Old key no longer resolves.
	if _, err := srv.devices.GetByClaimKey(t.Context(), oldKey); err == nil {
		t.Errorf("old key still resolves to a device; want ErrNotFound")
	} else if !errors.Is(err, device.ErrNotFound) {
		t.Errorf("old-key error = %v, want ErrNotFound", err)
	}
	// Audit event emitted at warning severity.
	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionClaimKeyRegenerate })
	if !ok {
		t.Fatalf("missing claim.key_regenerate audit event")
	}
	if e.Severity != audit.SeverityWarning {
		t.Errorf("severity = %v, want warning", e.Severity)
	}
	if e.Subject.Type != audit.SubjectDevice || e.Subject.ID != d.ID.String() {
		t.Errorf("subject = %+v", e.Subject)
	}
}

func TestRegenerateClaimKey_RegularMemberForbidden(t *testing.T) {
	// A regular org member (not an org admin) can't rotate the
	// key. The OrgAdminOnly gate refuses.
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	_, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/devices/"+deviceID.String()+"/claim-key/regenerate", nil)
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}
