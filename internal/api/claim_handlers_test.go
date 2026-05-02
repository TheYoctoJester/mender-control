//go:build test || integration

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// claimFakeFromServer pulls the *claim.Fake out of a *Server so
// tests can pre-seed claims without going through HTTP.
func claimFakeFromServer(t *testing.T, srv *Server) *claim.Fake {
	t.Helper()
	f, ok := srv.claims.(*claim.Fake)
	if !ok {
		t.Fatalf("expected *claim.Fake, got %T", srv.claims)
	}
	return f
}

// seedClaimContext stages: an org, a member-user, and a device in
// that org. Returns the ids the test uses.
func seedClaimContext(t *testing.T, srv *Server, repo *user.Fake, orgName, deviceType string) (orgID, deviceID uuid.UUID, member user.User) {
	t.Helper()
	org, err := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: orgName})
	if err != nil {
		t.Fatalf("seed org: %v", err)
	}
	member = seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), member.ID, org.ID, organization.RoleMember); err != nil {
		t.Fatalf("add member: %v", err)
	}
	d := seedDeviceInOrg(t, srv, org.ID, deviceType)
	return org.ID, d.ID, member
}

func TestCreateClaim_HappyPath(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	_, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateClaimRequest{Note: "I want this"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/devices/"+deviceID.String()+"/claim", bytes.NewReader(body))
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
	if got.Status != "pending" {
		t.Errorf("status = %q", got.Status)
	}
	if got.Note != "I want this" {
		t.Errorf("note = %q", got.Note)
	}
	// Audit event.
	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionClaimCreate })
	if !ok {
		t.Fatalf("missing claim.create audit event")
	}
	if e.Subject.Type != audit.SubjectDevice || e.Subject.ID != deviceID.String() {
		t.Errorf("audit subject = %+v", e.Subject)
	}
}

func TestCreateClaim_RejectsPlatformAdmin(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	d := seedDeviceInOrg(t, srv, org.ID, "raspberrypi4")
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateClaimRequest{})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/devices/"+d.ID.String()+"/claim", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 (platform admin should not claim)", resp.StatusCode)
	}
}

func TestCreateClaim_RejectsNonMember(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	// bob is NOT a member of any org. Acme exists with the device.
	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	d := seedDeviceInOrg(t, srv, org.ID, "raspberrypi4")
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateClaimRequest{})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/devices/"+d.ID.String()+"/claim", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (non-member should see no device)", resp.StatusCode)
	}
}

func TestCreateClaim_RejectsAlreadyOwned(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	_, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	if _, err := srv.ownerships.Assign(t.Context(), deviceID, alice.ID, alice.ID, "seed"); err != nil {
		t.Fatalf("seed ownership: %v", err)
	}
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateClaimRequest{})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/devices/"+deviceID.String()+"/claim", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 (already owned)", resp.StatusCode)
	}
}

func TestCreateClaim_DuplicatePending409(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	_, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateClaimRequest{})
	mk := func() *http.Request {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
			httpSrv.URL+"/api/v1/devices/"+deviceID.String()+"/claim", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
		req.Header.Set("X-CSRF-Token", csrf)
		return req
	}
	r1, _ := httpSrv.Client().Do(mk())
	r1.Body.Close()
	r2, _ := httpSrv.Client().Do(mk())
	r2.Body.Close()
	if r2.StatusCode != http.StatusConflict {
		t.Errorf("dup pending status = %d, want 409", r2.StatusCode)
	}
}

func TestCancelClaim_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	if _, err := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	}); err != nil {
		t.Fatalf("seed claim: %v", err)
	}
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete,
		httpSrv.URL+"/api/v1/devices/"+deviceID.String()+"/claim", nil)
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.StatusCode)
	}
}

func TestListMyClaims(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	if _, err := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	}); err != nil {
		t.Fatalf("seed claim: %v", err)
	}
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/claims", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ListClaimsResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 1 {
		t.Errorf("got %d claims, want 1", len(got.Items))
	}
}

func TestListDeviceClaims_AdminOnly(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	if _, err := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	}); err != nil {
		t.Fatalf("seed claim: %v", err)
	}

	// Regular member tries: 403.
	sessA, csrfA, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/devices/"+deviceID.String()+"/claims", sessA, csrfA, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("regular-user status = %d, want 403", resp.StatusCode)
	}

	// Org admin: 200 with the pending claim.
	josef := seedUser(t, repo, "josef@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), josef.ID, orgID, organization.RoleAdmin); err != nil {
		t.Fatalf("add josef admin: %v", err)
	}
	sessJ, csrfJ, _ := login(t, httpSrv, josef.Email, "pw-pwwwwwwww")
	r2 := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/devices/"+deviceID.String()+"/claims", sessJ, csrfJ, nil)
	resp2, err := httpSrv.Client().Do(r2)
	if err != nil {
		t.Fatalf("GET2: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("admin status = %d", resp2.StatusCode)
	}
	var got dto.ListClaimsResponse
	if err := json.NewDecoder(resp2.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 1 {
		t.Errorf("admin got %d claims, want 1", len(got.Items))
	}
}
