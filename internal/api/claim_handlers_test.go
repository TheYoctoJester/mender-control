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
	// Metadata key naming locked in: organization_id (not the
	// pre-fix legacy "organization") matches every other claim
	// audit event and the rest of the audit pipeline.
	if _, ok := e.Metadata["organization_id"]; !ok {
		t.Errorf("audit metadata missing organization_id; got keys: %v", keysOf(e.Metadata))
	}
	if _, badKey := e.Metadata["organization"]; badKey {
		t.Errorf("audit metadata still has legacy 'organization' key; should be 'organization_id'")
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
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

func TestAcceptClaim_HappyPath(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	c, err := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	if err != nil {
		t.Fatalf("seed claim: %v", err)
	}
	josef := seedUser(t, repo, "josef@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), josef.ID, orgID, organization.RoleAdmin); err != nil {
		t.Fatalf("add admin: %v", err)
	}
	sess, csrf, _ := login(t, httpSrv, josef.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.ResolveClaimRequest{Note: "approved"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/claims/"+c.ID.String()+"/accept", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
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
	var got dto.AcceptClaimResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Claim.Status != "accepted" {
		t.Errorf("claim status = %q", got.Claim.Status)
	}
	if got.Ownership.OwnerID != alice.ID {
		t.Errorf("ownership owner = %s, want %s", got.Ownership.OwnerID, alice.ID)
	}
	if _, err := srv.ownerships.GetActive(t.Context(), deviceID); err != nil {
		t.Errorf("ownership not persisted: %v", err)
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionClaimAccept }); !ok {
		t.Errorf("expected claim.accept audit event")
	}
}

func TestAcceptClaim_RejectsSelfAccept(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	if err := orgFakeFromServer(t, srv).UpdateMemberRole(t.Context(), alice.ID, orgID, organization.RoleAdmin); err != nil {
		t.Fatalf("promote alice: %v", err)
	}
	c, err := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	if err != nil {
		t.Fatalf("seed claim: %v", err)
	}
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.ResolveClaimRequest{})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/claims/"+c.ID.String()+"/accept", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 (self-accept blocked)", resp.StatusCode)
	}
}

func TestAcceptClaim_AutoRejectsSiblings(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, orgID, organization.RoleMember); err != nil {
		t.Fatalf("add bob: %v", err)
	}
	josef := seedUser(t, repo, "josef@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), josef.ID, orgID, organization.RoleAdmin); err != nil {
		t.Fatalf("add josef admin: %v", err)
	}
	aClaim, _ := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	bClaim, _ := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: bob.ID,
	})
	sess, csrf, _ := login(t, httpSrv, josef.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.ResolveClaimRequest{})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/claims/"+aClaim.ID.String()+"/accept", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	a, _ := claimFakeFromServer(t, srv).Get(t.Context(), aClaim.ID)
	b, _ := claimFakeFromServer(t, srv).Get(t.Context(), bClaim.ID)
	if a.Status != claim.StatusAccepted {
		t.Errorf("a.status = %q, want accepted", a.Status)
	}
	if b.Status != claim.StatusAutoRejected {
		t.Errorf("b.status = %q, want auto_rejected", b.Status)
	}
	if b.ResolutionNote != string(claim.ReasonSiblingAccepted) {
		t.Errorf("b.note = %q, want sibling_accepted", b.ResolutionNote)
	}
}

func TestRejectClaim_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	c, err := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	josef := seedUser(t, repo, "josef@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), josef.ID, orgID, organization.RoleAdmin); err != nil {
		t.Fatalf("add josef: %v", err)
	}
	sess, csrf, _ := login(t, httpSrv, josef.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.ResolveClaimRequest{Note: "we have other plans"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/claims/"+c.ID.String()+"/reject", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d", resp.StatusCode)
	}
	got, _ := claimFakeFromServer(t, srv).Get(t.Context(), c.ID)
	if got.Status != claim.StatusRejected {
		t.Errorf("status = %q", got.Status)
	}
	if got.ResolutionNote != "we have other plans" {
		t.Errorf("note = %q", got.ResolutionNote)
	}
}

func TestAcceptClaim_RejectsCrossOrgAdmin(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	c, _ := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	otherOrg, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	stranger := seedUser(t, repo, "stranger@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), stranger.ID, otherOrg.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("add stranger admin: %v", err)
	}
	sess, csrf, _ := login(t, httpSrv, stranger.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.ResolveClaimRequest{})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/claims/"+c.ID.String()+"/accept", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	// Cross-org admins must NOT be able to distinguish "claim
	// exists in another org" from "no such claim id". 404, not 403,
	// keeps claim ids opaque to callers without authority over the
	// claim's organization.
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (cross-org admin)", resp.StatusCode)
	}
}

func TestCascade_DirectAssignAutoRejectsClaim(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, orgID, organization.RoleMember); err != nil {
		t.Fatalf("add bob: %v", err)
	}
	c, _ := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})

	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	body, _ := json.Marshal(dto.AssignOwnershipRequest{DeviceID: deviceID, OwnerID: bob.ID})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/ownerships", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	got, _ := claimFakeFromServer(t, srv).Get(t.Context(), c.ID)
	if got.Status != claim.StatusAutoRejected {
		t.Errorf("status = %q, want auto_rejected", got.Status)
	}
	if got.ResolutionNote != string(claim.ReasonDeviceAssigned) {
		t.Errorf("note = %q, want device_assigned", got.ResolutionNote)
	}
}

func TestCascade_DeviceMoveAutoRejectsClaim(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	otherOrg, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	c, _ := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	body, _ := json.Marshal(dto.MoveDeviceRequest{OrganizationID: otherOrg.ID})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch,
		httpSrv.URL+"/api/v1/devices/"+deviceID.String()+"/organization", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	got, _ := claimFakeFromServer(t, srv).Get(t.Context(), c.ID)
	if got.Status != claim.StatusAutoRejected {
		t.Errorf("status = %q, want auto_rejected", got.Status)
	}
	if got.ResolutionNote != string(claim.ReasonDeviceMoved) {
		t.Errorf("note = %q, want device_moved", got.ResolutionNote)
	}
}

func TestCascade_MemberRemovedAutoRejectsTheirClaims(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	c, _ := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete,
		httpSrv.URL+"/api/v1/organizations/"+orgID.String()+"/members/"+alice.ID.String(), nil)
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("DELETE: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	got, _ := claimFakeFromServer(t, srv).Get(t.Context(), c.ID)
	if got.Status != claim.StatusAutoRejected {
		t.Errorf("status = %q, want auto_rejected", got.Status)
	}
	if got.ResolutionNote != string(claim.ReasonMemberRemoved) {
		t.Errorf("note = %q, want member_removed", got.ResolutionNote)
	}
}

func TestCascade_DisableUserAutoRejectsTheirClaims(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	c, _ := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{Status: patchString("disabled")})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+alice.ID.String(), sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	got, _ := claimFakeFromServer(t, srv).Get(t.Context(), c.ID)
	if got.Status != claim.StatusAutoRejected {
		t.Errorf("status = %q, want auto_rejected", got.Status)
	}
	if got.ResolutionNote != string(claim.ReasonClaimantDisabled) {
		t.Errorf("note = %q, want claimant_disabled", got.ResolutionNote)
	}
}

func TestAcceptClaim_RefusesDisabledClaimant(t *testing.T) {
	// Defense-in-depth: even if the disable cascade did not run
	// (e.g. older claim row pre-dating the cascade), the accept
	// handler must refuse to write an ownership row pointing at a
	// disabled user.
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	c, _ := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	// Flip alice to disabled directly via the repo (simulating an
	// older row that pre-dates the cascade) so the pending claim
	// survives.
	if err := repo.SetStatus(t.Context(), alice.ID, user.StatusDisabled); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}

	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	body, _ := json.Marshal(dto.ResolveClaimRequest{Note: ""})
	req := authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/claims/"+c.ID.String()+"/accept", sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST accept: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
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
