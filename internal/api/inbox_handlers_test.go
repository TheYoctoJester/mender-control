//go:build test || integration

package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func TestInbox_PlatformAdminSeesAllPending(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	if _, err := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	}); err != nil {
		t.Fatalf("seed claim: %v", err)
	}
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/inbox", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.InboxResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.PendingClaimsCount != 1 {
		t.Errorf("count = %d, want 1", got.PendingClaimsCount)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(got.Items))
	}
	if got.Items[0].Type != "device_claim" {
		t.Errorf("item.type = %q, want device_claim", got.Items[0].Type)
	}
}

func TestInbox_OrgAdminScopedToOwnOrgs(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	// Acme has a pending claim; Other has one too.
	acmeOrg, acmeDev, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	otherOrg, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	otherDev := seedDeviceInOrg(t, srv, otherOrg.ID, "raspberrypi4")
	stranger := seedUser(t, repo, "stranger@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), stranger.ID, otherOrg.ID, organization.RoleMember); err != nil {
		t.Fatalf("add stranger: %v", err)
	}
	_, _ = claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: acmeDev, OrganizationID: acmeOrg, ClaimantID: alice.ID,
	})
	_, _ = claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: otherDev.ID, OrganizationID: otherOrg.ID, ClaimantID: stranger.ID,
	})

	josef := seedUser(t, repo, "josef@example.com", "pw-pwwwwwwww", user.RoleRegular)
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), josef.ID, acmeOrg, organization.RoleAdmin); err != nil {
		t.Fatalf("add josef: %v", err)
	}
	sess, csrf, _ := login(t, httpSrv, josef.Email, "pw-pwwwwwwww")

	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/inbox", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.InboxResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.PendingClaimsCount != 1 {
		t.Errorf("count = %d, want 1 (only Acme)", got.PendingClaimsCount)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(got.Items))
	}
	// Make sure it's the Acme one, not the Other one.
	if got.Items[0].Claim.OrganizationID != acmeOrg {
		t.Errorf("got org = %s, want %s", got.Items[0].Claim.OrganizationID, acmeOrg)
	}
}

func TestInbox_RegularUserSeesEmpty(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	if _, err := claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// alice is just a member, no admin orgs.
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/inbox", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.InboxResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.PendingClaimsCount != 0 || len(got.Items) != 0 {
		t.Errorf("regular user got count=%d items=%d, want both 0",
			got.PendingClaimsCount, len(got.Items))
	}
}

func TestInbox_SummaryOnlySkipsItems(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	orgID, deviceID, alice := seedClaimContext(t, srv, repo, "Acme", "raspberrypi4")
	_, _ = claimFakeFromServer(t, srv).Create(t.Context(), claim.Claim{
		DeviceID: deviceID, OrganizationID: orgID, ClaimantID: alice.ID,
	})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/inbox?summary=true", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	var got dto.InboxResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.PendingClaimsCount != 1 {
		t.Errorf("count = %d, want 1", got.PendingClaimsCount)
	}
	if len(got.Items) != 0 {
		t.Errorf("summary returned %d items, want 0", len(got.Items))
	}
}
