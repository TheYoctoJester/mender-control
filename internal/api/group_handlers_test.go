//go:build test || integration

package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/group"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// groupFakeFromServer returns the *group.Fake registered on srv. The
// test setup wires one via the shared test harness; this helper is
// the symmetric sibling of orgFakeFromServer.
func groupFakeFromServer(t *testing.T, srv *Server) *group.Fake {
	t.Helper()
	f, ok := srv.groups.(*group.Fake)
	if !ok {
		t.Fatalf("expected *group.Fake, got %T", srv.groups)
	}
	return f
}

// seedOrgWithAdmin creates an org and makes `u` its admin so the
// caller can mount admin-gated requests against it.
func seedOrgWithAdmin(t *testing.T, srv *Server, name string, u user.User) organization.Organization {
	t.Helper()
	org, err := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: name})
	if err != nil {
		t.Fatalf("seed org %q: %v", name, err)
	}
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), u.ID, org.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("seed admin in %q: %v", name, err)
	}
	return org
}

// --- happy paths ----------------------------------------------------------

func TestCreateGroup_OrgAdminHappyPath(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	org := seedOrgWithAdmin(t, srv, "Acme", alice)

	body, _ := json.Marshal(dto.CreateGroupRequest{Name: "QA", Description: "qa fleet"})
	req := authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/organizations/"+org.ID.String()+"/groups",
		sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var got dto.GroupResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Name != "QA" {
		t.Errorf("name = %q", got.Name)
	}
	if got.OrganizationID != org.ID {
		t.Errorf("organization_id = %v, want %v", got.OrganizationID, org.ID)
	}
	if _, err := groupFakeFromServer(t, srv).GetGroup(t.Context(), got.ID); err != nil {
		t.Errorf("expected fake to have the new group: %v", err)
	}
	// Audit event was recorded.
	if _, ok := auditFake.Find(func(e audit.Event) bool {
		return e.Action == audit.ActionGroupCreate
	}); !ok {
		t.Errorf("expected %s in audit log", audit.ActionGroupCreate)
	}
}

func TestCreateGroup_RegularMemberForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	// Alice is just a member, not an admin.
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, org.ID, organization.RoleMember); err != nil {
		t.Fatalf("seed: %v", err)
	}

	body, _ := json.Marshal(dto.CreateGroupRequest{Name: "Should Fail"})
	req := authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/organizations/"+org.ID.String()+"/groups",
		sess, csrf, json.RawMessage(body))
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestCreateGroup_DuplicateNameInSameOrgConflicts(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	org := seedOrgWithAdmin(t, srv, "Acme", alice)

	body, _ := json.Marshal(dto.CreateGroupRequest{Name: "QA"})
	for i, wantStatus := range []int{http.StatusCreated, http.StatusConflict} {
		req := authedRequest(t, http.MethodPost,
			httpSrv.URL+"/api/v1/organizations/"+org.ID.String()+"/groups",
			sess, csrf, json.RawMessage(body))
		resp, _ := httpSrv.Client().Do(req)
		_ = resp.Body.Close()
		if resp.StatusCode != wantStatus {
			t.Errorf("iteration %d: status = %d, want %d", i, resp.StatusCode, wantStatus)
		}
	}
}

func TestAddGroupMember_OrgMismatch422(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	orgA, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "A"})
	orgB, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "B"})

	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: orgA.ID, Name: "QA",
	})
	// Device belongs to org B; adding to a group in org A must 422.
	dev := seedDeviceInOrg(t, srv, orgB.ID, "rpi4"); devID := dev.ID

	req := authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/groups/"+g.ID.String()+"/devices/"+devID.String(),
		sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

func TestAddGroupMember_HappyPath_Audits(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	org := seedOrgWithAdmin(t, srv, "Acme", alice)
	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: org.ID, Name: "QA",
	})
	dev := seedDeviceInOrg(t, srv, org.ID, "rpi4"); devID := dev.ID

	req := authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/groups/"+g.ID.String()+"/devices/"+devID.String(),
		sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(req)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("add status = %d, want 204", resp.StatusCode)
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionGroupMemberAdd }); !ok {
		t.Errorf("expected %s in audit log", audit.ActionGroupMemberAdd)
	}

	// Second add of the same device → 409 ErrAlreadyMember.
	req = authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/groups/"+g.ID.String()+"/devices/"+devID.String(),
		sess, csrf, nil)
	resp, _ = httpSrv.Client().Do(req)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("dup status = %d, want 409", resp.StatusCode)
	}

	// Remove + verify.
	req = authedRequest(t, http.MethodDelete,
		httpSrv.URL+"/api/v1/groups/"+g.ID.String()+"/devices/"+devID.String(),
		sess, csrf, nil)
	resp, _ = httpSrv.Client().Do(req)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove status = %d, want 204", resp.StatusCode)
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionGroupMemberRemove }); !ok {
		t.Errorf("expected %s in audit log", audit.ActionGroupMemberRemove)
	}
}

func TestGetGroup_NonMember404(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	// Alice is in NO org.
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: other.ID, Name: "QA",
	})

	req := authedRequest(t, http.MethodGet,
		httpSrv.URL+"/api/v1/groups/"+g.ID.String(), sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		// The middleware returns 403 (admin role required) when the
		// caller is not a member; the existence-leak risk is small
		// here because group ids are uuids — but 404 would be the
		// strict not-disclosing variant. Accept either to be lenient
		// to future tightening.
		t.Errorf("non-member status = %d, want 403 or 404", resp.StatusCode)
	}
}

func TestListMyGroups_FiltersByMembership(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	mine, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Mine"})
	yours, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Yours"})
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, mine.ID, organization.RoleMember); err != nil {
		t.Fatalf("seed mine member: %v", err)
	}

	if _, err := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: mine.ID, Name: "MineGroup",
	}); err != nil {
		t.Fatalf("seed mine group: %v", err)
	}
	if _, err := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: yours.ID, Name: "YoursGroup",
	}); err != nil {
		t.Fatalf("seed yours group: %v", err)
	}

	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/groups", sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ListGroupsResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(got.Items))
	}
	if got.Items[0].Name != "MineGroup" {
		t.Errorf("got %q, want MineGroup", got.Items[0].Name)
	}
}

func TestListMyGroups_PlatformAdminSeesEverything(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	a, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "A"})
	b, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "B"})
	_, _ = groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{OrganizationID: a.ID, Name: "GA"})
	_, _ = groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{OrganizationID: b.ID, Name: "GB"})

	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/groups", sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	var got dto.ListGroupsResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 2 {
		t.Errorf("platform admin saw %d groups, want 2", len(got.Items))
	}
}

func TestUpdateGroup_OrgAdminRenames(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	org := seedOrgWithAdmin(t, srv, "Acme", alice)
	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: org.ID, Name: "Old",
	})

	newName := "New name"
	body, _ := json.Marshal(dto.UpdateGroupRequest{Name: &newName})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/groups/"+g.ID.String(), sess, csrf, json.RawMessage(body))
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.GroupResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Name != "New name" {
		t.Errorf("name after rename = %q", got.Name)
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionGroupUpdate }); !ok {
		t.Errorf("expected %s in audit log", audit.ActionGroupUpdate)
	}
}

func TestDeleteGroup_OrgAdminAudits(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	org := seedOrgWithAdmin(t, srv, "Acme", alice)
	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: org.ID, Name: "Doomed",
	})

	req := authedRequest(t, http.MethodDelete,
		httpSrv.URL+"/api/v1/groups/"+g.ID.String(), sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(req)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if _, err := groupFakeFromServer(t, srv).GetGroup(t.Context(), g.ID); err == nil {
		t.Errorf("group still exists after delete")
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionGroupDelete }); !ok {
		t.Errorf("expected %s in audit log", audit.ActionGroupDelete)
	}
}

func TestListOrganizationGroups_OrgMemberCanRead(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), alice.ID, org.ID, organization.RoleMember); err != nil {
		t.Fatalf("seed: %v", err)
	}
	_, _ = groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{OrganizationID: org.ID, Name: "G1"})
	_, _ = groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{OrganizationID: org.ID, Name: "G2"})

	req := authedRequest(t, http.MethodGet,
		httpSrv.URL+"/api/v1/organizations/"+org.ID.String()+"/groups", sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ListGroupsResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 2 {
		t.Errorf("items = %d, want 2", len(got.Items))
	}
}

func TestListGroupDevices_ReturnsDeviceItems(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	org := seedOrgWithAdmin(t, srv, "Acme", alice)

	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: org.ID, Name: "QA",
	})
	dev := seedDeviceInOrg(t, srv, org.ID, "rpi4"); devID := dev.ID
	// Stamp a non-empty claim_key so the projection assertion below
	// is meaningful: an OrgMember-gated handler must never echo it.
	dev.ClaimKey = "secret-claim-key"
	if err := srv.devices.Upsert(t.Context(), dev); err != nil {
		t.Fatalf("re-seed with claim key: %v", err)
	}
	if _, err := groupFakeFromServer(t, srv).AddMember(t.Context(), g.ID, devID, &alice.ID); err != nil {
		t.Fatalf("seed member: %v", err)
	}

	req := authedRequest(t, http.MethodGet,
		httpSrv.URL+"/api/v1/groups/"+g.ID.String()+"/devices", sess, csrf, nil)
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ListDevicesResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].ID != devID {
		t.Errorf("items = %+v, want 1 with id %v", got.Items, devID)
	}
	if got.Items[0].ClaimKey != "" {
		t.Errorf("claim_key leaked to OrgMember caller: %q", got.Items[0].ClaimKey)
	}
}

func TestGroupImage_UploadAndClear(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	org := seedOrgWithAdmin(t, srv, "Acme", alice)
	g, _ := groupFakeFromServer(t, srv).CreateGroup(t.Context(), group.Group{
		OrganizationID: org.ID, Name: "QA",
	})

	// Build a multipart body with a small PNG via the shared
	// tinyPNG/buildImageMultipart helpers from image_handlers_test.go.
	body, contentType := buildImageMultipart(t, "group.png", tinyPNG(t))
	resp := uploadImage(t, httpSrv.URL, http.MethodPut,
		"/api/v1/groups/"+g.ID.String()+"/image", sess, csrf, body, contentType)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionGroupImageSet }); !ok {
		t.Errorf("expected %s in audit log", audit.ActionGroupImageSet)
	}

	// Clear.
	req := authedRequest(t, http.MethodDelete,
		httpSrv.URL+"/api/v1/groups/"+g.ID.String()+"/image", sess, csrf, nil)
	resp, _ = httpSrv.Client().Do(req)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("clear status = %d, want 204", resp.StatusCode)
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionGroupImageClear }); !ok {
		t.Errorf("expected %s in audit log", audit.ActionGroupImageClear)
	}
}

