//go:build test || integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

const rbacPW = "pw-pwwwwwwww"

// seedOrgDevice upserts an accepted device placed in the given org.
func seedOrgDevice(t *testing.T, df *device.Fake, orgID uuid.UUID) device.Device {
	t.Helper()
	d := device.Device{
		ID:                uuid.New(),
		Status:            device.StatusAccepted,
		DeviceType:        "tester",
		OrganizationID:    &orgID,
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

func doJSON(t *testing.T, srv *httptest.Server, method, path, sess, csrf string, body any) *http.Response {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	r, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, rdr)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)
	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

// TestAssignOwnership_OperatorForbidden: an Operator (no
// ownership:manage) can't assign ownership in their org.
func TestAssignOwnership_OperatorForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	operator := seedUser(t, repo, "op@example.com", rbacPW, user.RoleRegular)
	enduser := seedUser(t, repo, "end@example.com", rbacPW, user.RoleRegular)
	org := seedOrg(t, srv, "Acme")
	dev := seedOrgDevice(t, df, org.ID)
	addOrgMember(t, srv, org.ID, operator.ID, organization.RoleMember) // Operator
	addOrgMember(t, srv, org.ID, enduser.ID, organization.RoleMember)

	sess, csrf, _ := login(t, httpSrv, operator.Email, rbacPW)
	resp := doJSON(t, httpSrv, http.MethodPost, "/api/v1/ownerships", sess, csrf,
		dto.AssignOwnershipRequest{DeviceID: dev.ID, OwnerID: enduser.ID})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (Operator lacks ownership:manage)", resp.StatusCode)
	}
}

// TestOwnership_AdminAssignThenUnassign: an org Admin (has
// ownership:manage) can assign and then unassign in their org.
func TestOwnership_AdminAssignThenUnassign(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", rbacPW, user.RoleRegular)
	enduser := seedUser(t, repo, "end@example.com", rbacPW, user.RoleRegular)
	org := seedOrg(t, srv, "Acme")
	dev := seedOrgDevice(t, df, org.ID)
	addOrgMember(t, srv, org.ID, admin.ID, organization.RoleAdmin) // Admin: ownership:manage
	addOrgMember(t, srv, org.ID, enduser.ID, organization.RoleMember)

	sess, csrf, _ := login(t, httpSrv, admin.Email, rbacPW)
	resp := doJSON(t, httpSrv, http.MethodPost, "/api/v1/ownerships", sess, csrf,
		dto.AssignOwnershipRequest{DeviceID: dev.ID, OwnerID: enduser.ID})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("assign status = %d, want 201 (Admin has ownership:manage)", resp.StatusCode)
	}

	resp2 := doJSON(t, httpSrv, http.MethodDelete, "/api/v1/ownerships/by-device/"+dev.ID.String(), sess, csrf, nil)
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("unassign status = %d, want 204", resp2.StatusCode)
	}
}

// TestDeleteOrganization_AdminForbidden_OwnerAllowed: org:delete is
// held only by Owner among the defaults; an Admin is refused while an
// Owner succeeds.
func TestDeleteOrganization_AdminForbidden_OwnerAllowed(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", rbacPW, user.RoleRegular)
	owner := seedUser(t, repo, "owner@example.com", rbacPW, user.RoleRegular)

	orgA := seedOrg(t, srv, "DeleteMeA")
	addOrgMember(t, srv, orgA.ID, admin.ID, organization.RoleAdmin) // Admin: no org:delete
	sessA, csrfA, _ := login(t, httpSrv, admin.Email, rbacPW)
	respA := doJSON(t, httpSrv, http.MethodDelete, "/api/v1/organizations/"+orgA.ID.String(), sessA, csrfA, nil)
	defer respA.Body.Close()
	if respA.StatusCode != http.StatusForbidden {
		t.Fatalf("admin delete status = %d, want 403 (no org:delete)", respA.StatusCode)
	}

	orgB := seedOrg(t, srv, "DeleteMeB")
	// Owner isn't reachable through the legacy admin/member bridge, so
	// seed the Owner assignment directly on the authz fake.
	fake, ok := srv.authz.(*authz.Fake)
	if !ok {
		t.Fatalf("expected *authz.Fake, got %T", srv.authz)
	}
	fake.SeedAssignment(owner.ID, orgB.ID, authz.RoleOwnerID)
	sessB, csrfB, _ := login(t, httpSrv, owner.Email, rbacPW)
	respB := doJSON(t, httpSrv, http.MethodDelete, "/api/v1/organizations/"+orgB.ID.String(), sessB, csrfB, nil)
	defer respB.Body.Close()
	if respB.StatusCode != http.StatusNoContent {
		t.Fatalf("owner delete status = %d, want 204 (org:delete cascades)", respB.StatusCode)
	}
}

// TestMoveDevice_ReassignCapability: reassigning a device between two
// orgs needs device:reassign-org in both. An Operator is refused; an
// Admin of both orgs succeeds.
func TestMoveDevice_ReassignCapability(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	operator := seedUser(t, repo, "op@example.com", rbacPW, user.RoleRegular)
	admin := seedUser(t, repo, "admin@example.com", rbacPW, user.RoleRegular)
	src := seedOrg(t, srv, "Src")
	dst := seedOrg(t, srv, "Dst")

	// Operator in both orgs (no device:reassign-org) → 403.
	addOrgMember(t, srv, src.ID, operator.ID, organization.RoleMember)
	addOrgMember(t, srv, dst.ID, operator.ID, organization.RoleMember)
	devA := seedOrgDevice(t, df, src.ID)
	sessO, csrfO, _ := login(t, httpSrv, operator.Email, rbacPW)
	respO := doJSON(t, httpSrv, http.MethodPatch, "/api/v1/devices/"+devA.ID.String()+"/organization",
		sessO, csrfO, dto.MoveDeviceRequest{OrganizationID: &dst.ID})
	defer respO.Body.Close()
	if respO.StatusCode != http.StatusForbidden {
		t.Fatalf("operator move status = %d, want 403 (no device:reassign-org)", respO.StatusCode)
	}

	// Admin in both orgs (has device:reassign-org) → 200.
	addOrgMember(t, srv, src.ID, admin.ID, organization.RoleAdmin)
	addOrgMember(t, srv, dst.ID, admin.ID, organization.RoleAdmin)
	devB := seedOrgDevice(t, df, src.ID)
	sessA, csrfA, _ := login(t, httpSrv, admin.Email, rbacPW)
	respA := doJSON(t, httpSrv, http.MethodPatch, "/api/v1/devices/"+devB.ID.String()+"/organization",
		sessA, csrfA, dto.MoveDeviceRequest{OrganizationID: &dst.ID})
	defer respA.Body.Close()
	if respA.StatusCode != http.StatusOK {
		t.Fatalf("admin move status = %d, want 200 (device:reassign-org in both orgs)", respA.StatusCode)
	}
}

// TestCreateDeployment_OperatorCanDeployToOrgDevice: an Operator holds
// device:deploy, so they can target a device in their org they don't
// own, as long as the listing is visible to them.
func TestCreateDeployment_OperatorCanDeployToOrgDevice(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	operator := seedUser(t, repo, "op@example.com", rbacPW, user.RoleRegular)
	org := seedOrg(t, srv, "Acme")
	addOrgMember(t, srv, org.ID, operator.ID, organization.RoleMember) // Operator: device:deploy
	dev := seedOrgDevice(t, df, org.ID)                                // not owned by operator
	cat := seedPublishedListing(t, srv, "WidgetOS 1.0", "widgetos-1.0", []string{"tester"})
	subscribeToListingFor(t, srv, cat.ID, operator.ID)

	sess, csrf, _ := login(t, httpSrv, operator.Email, rbacPW)
	resp := doJSON(t, httpSrv, http.MethodPost, "/api/v1/deployments", sess, csrf,
		dto.CreateDeploymentRequest{Name: "op-rollout", ReleaseID: cat.ID, DeviceIDs: []uuid.UUID{dev.ID}})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (Operator has device:deploy in the org)", resp.StatusCode)
	}
}

// TestCreateDeployment_NoDeployCapForbidden: a user who can see the
// listing but neither owns the device nor holds device:deploy in its
// org is refused at target scoping.
func TestCreateDeployment_NoDeployCapForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	outsider := seedUser(t, repo, "out@example.com", rbacPW, user.RoleRegular) // no org membership
	org := seedOrg(t, srv, "Acme")
	dev := seedOrgDevice(t, df, org.ID)
	cat := seedPublishedListing(t, srv, "WidgetOS 1.0", "widgetos-1.0", []string{"tester"})
	subscribeToListingFor(t, srv, cat.ID, outsider.ID) // listing visible, so we reach target scoping

	sess, csrf, _ := login(t, httpSrv, outsider.Email, rbacPW)
	resp := doJSON(t, httpSrv, http.MethodPost, "/api/v1/deployments", sess, csrf,
		dto.CreateDeploymentRequest{Name: "nope", ReleaseID: cat.ID, DeviceIDs: []uuid.UUID{dev.ID}})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (no ownership, no device:deploy)", resp.StatusCode)
	}
}

// TestListAudit_ScopedToAuditReadOrgs: a non-platform admin (audit:read
// via the Admin role) sees only audit events stamped with their org.
func TestListAudit_ScopedToAuditReadOrgs(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", rbacPW, user.RoleRegular)
	orgA := seedOrg(t, srv, "A")
	orgB := seedOrg(t, srv, "B")
	addOrgMember(t, srv, orgA.ID, admin.ID, organization.RoleAdmin) // Admin: audit:read in A

	oa, ob := orgA.ID, orgB.ID
	mustAppendAudit(t, auditFake, "org.update", orgA.ID, &oa)
	mustAppendAudit(t, auditFake, "org.update", orgB.ID, &ob)

	sess, csrf, _ := login(t, httpSrv, admin.Email, rbacPW)
	resp := doJSON(t, httpSrv, http.MethodGet, "/api/v1/audit", sess, csrf, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out dto.ListAuditResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Items) != 1 {
		t.Fatalf("items = %d, want 1 (only org A is in the caller's audit:read scope)", len(out.Items))
	}
	if out.Items[0].Subject.ID != orgA.ID.String() {
		t.Errorf("subject = %s, want org A", out.Items[0].Subject.ID)
	}
}

func mustAppendAudit(t *testing.T, f *audit.Fake, action string, subjectID uuid.UUID, orgID *uuid.UUID) {
	t.Helper()
	err := f.Append(context.Background(), audit.Event{
		ID:             uuid.New(),
		OccurredAt:     time.Now().UTC(),
		Action:         action,
		Subject:        audit.Subject{Type: audit.SubjectOrganization, ID: subjectID.String()},
		Severity:       audit.SeverityInfo,
		OrganizationID: orgID,
	})
	if err != nil {
		t.Fatalf("append audit: %v", err)
	}
}

// TestListDeployments_ScopedToDeploymentReadOrgs: an Operator sees only
// deployments stamped with an org where they hold deployment:read.
func TestListDeployments_ScopedToDeploymentReadOrgs(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	operator := seedUser(t, repo, "op@example.com", rbacPW, user.RoleRegular)
	platform := seedUser(t, repo, "plat@example.com", rbacPW, user.RolePlatformAdmin)
	orgA := seedOrg(t, srv, "A")
	orgB := seedOrg(t, srv, "B")
	addOrgMember(t, srv, orgA.ID, operator.ID, organization.RoleMember) // Operator: deployment:read in A

	// Operator creates a deployment against an org-A device.
	devA := seedOrgDevice(t, df, orgA.ID)
	catA := seedPublishedListing(t, srv, "A-OS", "a-os", []string{"tester"})
	subscribeToListingFor(t, srv, catA.ID, operator.ID)
	sessOp, csrfOp, _ := login(t, httpSrv, operator.Email, rbacPW)
	c1 := doJSON(t, httpSrv, http.MethodPost, "/api/v1/deployments", sessOp, csrfOp,
		dto.CreateDeploymentRequest{Name: "a-rollout", ReleaseID: catA.ID, DeviceIDs: []uuid.UUID{devA.ID}})
	c1.Body.Close()
	if c1.StatusCode != http.StatusCreated {
		t.Fatalf("operator create = %d, want 201", c1.StatusCode)
	}

	// Platform admin creates one against an org-B device.
	devB := seedOrgDevice(t, df, orgB.ID)
	catB := seedPublishedListing(t, srv, "B-OS", "b-os", []string{"tester"})
	sessPl, csrfPl, _ := login(t, httpSrv, platform.Email, rbacPW)
	c2 := doJSON(t, httpSrv, http.MethodPost, "/api/v1/deployments", sessPl, csrfPl,
		dto.CreateDeploymentRequest{Name: "b-rollout", ReleaseID: catB.ID, DeviceIDs: []uuid.UUID{devB.ID}})
	c2.Body.Close()
	if c2.StatusCode != http.StatusCreated {
		t.Fatalf("platform create = %d, want 201", c2.StatusCode)
	}

	// Operator's list is scoped to org A only.
	resp := doJSON(t, httpSrv, http.MethodGet, "/api/v1/deployments", sessOp, csrfOp, nil)
	defer resp.Body.Close()
	var out dto.ListDeploymentsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Items) != 1 {
		t.Fatalf("operator sees %d deployments, want 1 (org A only)", len(out.Items))
	}
	if out.Items[0].Name != "a-rollout" {
		t.Errorf("got %q, want a-rollout", out.Items[0].Name)
	}
}

// TestDisableUser_BlockedWhenSoleOrgAdmin: disabling a regular user who
// is the only effective admin of an org is refused (org last-admin
// invariant on the disable path); adding a second admin unblocks it.
func TestDisableUser_BlockedWhenSoleOrgAdmin(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	platform := seedUser(t, repo, "plat@example.com", rbacPW, user.RolePlatformAdmin)
	owner := seedUser(t, repo, "owner@example.com", rbacPW, user.RoleRegular)
	org := seedOrg(t, srv, "Acme")
	fake := srv.authz.(*authz.Fake)
	fake.SeedAssignment(owner.ID, org.ID, authz.RoleOwnerID) // sole Owner

	sess, csrf, _ := login(t, httpSrv, platform.Email, rbacPW)
	disabled := "disabled"
	resp := doJSON(t, httpSrv, http.MethodPatch, "/api/v1/users/"+owner.ID.String(), sess, csrf,
		dto.UpdateUserRequest{Status: &disabled})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("disable sole admin status = %d, want 422", resp.StatusCode)
	}

	// Add a second admin, then disabling the first is allowed.
	second := seedUser(t, repo, "admin2@example.com", rbacPW, user.RoleRegular)
	addOrgMember(t, srv, org.ID, second.ID, organization.RoleAdmin)
	resp2 := doJSON(t, httpSrv, http.MethodPatch, "/api/v1/users/"+owner.ID.String(), sess, csrf,
		dto.UpdateUserRequest{Status: &disabled})
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("disable with a second admin present = %d, want 200", resp2.StatusCode)
	}
}
