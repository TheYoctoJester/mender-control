//go:build test || integration

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// orgFakeFromServer pulls the *organization.Fake out of a *Server
// so tests can pre-seed orgs without going through the HTTP layer.
func orgFakeFromServer(t *testing.T, srv *Server) *organization.Fake {
	t.Helper()
	f, ok := srv.organizations.(*organization.Fake)
	if !ok {
		t.Fatalf("expected *organization.Fake, got %T", srv.organizations)
	}
	return f
}

func TestCreateOrganization_PlatformAdminHappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateOrganizationRequest{
		Name: "Acme Corp", Description: "test",
	})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/organizations", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var got dto.OrganizationResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Name != "Acme Corp" {
		t.Errorf("name = %q", got.Name)
	}
	// Verify Fake actually has the row.
	if _, err := orgFakeFromServer(t, srv).GetOrganization(t.Context(), got.ID); err != nil {
		t.Errorf("expected fake to have the new org: %v", err)
	}
}

func TestCreateOrganization_RegularUserForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, "alice@example.com", "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateOrganizationRequest{Name: "Should Fail"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/organizations", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, _ := httpSrv.Client().Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestOrganizationMember_AddRemoveRoleChange(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	org, err := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("seed org: %v", err)
	}
	if err := orgFakeFromServer(t, srv).AddMember(t.Context(), admin.ID, org.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("seed admin membership: %v", err)
	}

	// Add bob as a member.
	body, _ := json.Marshal(dto.AddOrganizationMemberRequest{UserID: bob.ID, Role: "member"})
	req := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/organizations/"+org.ID.String()+"/members", sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST member: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("add status = %d, want 204", resp.StatusCode)
	}

	// Promote bob to admin.
	body, _ = json.Marshal(dto.UpdateOrganizationMemberRequest{Role: "admin"})
	req = authedRequest(t, http.MethodPatch, httpSrv.URL+"/api/v1/organizations/"+org.ID.String()+"/members/"+bob.ID.String(), sess, csrf, json.RawMessage(body))
	resp, err = httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH member: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("promote status = %d, want 204", resp.StatusCode)
	}

	// Remove the original admin (admin@example.com) — bob is now the admin, so allowed.
	req = authedRequest(t, http.MethodDelete, httpSrv.URL+"/api/v1/organizations/"+org.ID.String()+"/members/"+admin.ID.String(), sess, csrf, nil)
	resp, err = httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("DELETE admin: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove admin status = %d, want 204", resp.StatusCode)
	}

	// Trying to remove bob now must 422 (only admin left).
	req = authedRequest(t, http.MethodDelete, httpSrv.URL+"/api/v1/organizations/"+org.ID.String()+"/members/"+bob.ID.String(), sess, csrf, nil)
	resp, err = httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("DELETE bob: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("remove last admin status = %d, want 422", resp.StatusCode)
	}
}

// Adding a user that's already a member must 409 with the
// "already a member" message — not the org-name-conflict copy
// the handler used to surface (writeOrganizationError mapped
// both cases through ErrAlreadyExists).
func TestAddOrganizationMember_DuplicateGetsAlreadyMemberMessage(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	org, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), admin.ID, org.ID, organization.RoleAdmin)
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, org.ID, organization.RoleMember)

	body, _ := json.Marshal(dto.AddOrganizationMemberRequest{UserID: bob.ID, Role: "member"})
	req := authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/organizations/"+org.ID.String()+"/members",
		sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	var got struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.Contains(got.Error.Message, "already a member") {
		t.Errorf("message = %q, want it to mention 'already a member'", got.Error.Message)
	}
	if strings.Contains(got.Error.Message, "name already exists") {
		t.Errorf("message must not surface the org-name-conflict copy: %q", got.Error.Message)
	}
}

func TestOrganization_OrgAdminCanUpdateOwnOrg(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleAdmin)

	rename := "Acme Corporation"
	body, _ := json.Marshal(dto.UpdateOrganizationRequest{Name: &rename})
	req := authedRequest(t, http.MethodPatch, httpSrv.URL+"/api/v1/organizations/"+acme.ID.String(), sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestOrganization_OrgAdminCannotUpdateOtherOrg(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleAdmin)

	rename := "Other Renamed"
	body, _ := json.Marshal(dto.UpdateOrganizationRequest{Name: &rename})
	req := authedRequest(t, http.MethodPatch, httpSrv.URL+"/api/v1/organizations/"+other.ID.String(), sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestMyOrganizations(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")

	acme, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	other, _ := orgFakeFromServer(t, srv).CreateOrganization(t.Context(), organization.Organization{Name: "Other"})
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, acme.ID, organization.RoleAdmin)
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), bob.ID, other.ID, organization.RoleMember)

	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/organizations", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var out dto.MyOrganizationsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Items) != 2 {
		t.Errorf("got %d memberships, want 2", len(out.Items))
	}
}

// TestOrganizationAuditSubjectTypes pins down that organization.*
// events emit subject_type="organization" and that membership events
// keep the user id in metadata, not in subject.id.
func TestOrganizationAuditSubjectTypes(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	createBody, _ := json.Marshal(dto.CreateOrganizationRequest{Name: "Acme"})
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/organizations", sess, csrf, json.RawMessage(createBody)))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var created dto.OrganizationResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()

	// Seed admin membership so the org-admin gate accepts the
	// follow-up calls (the platform admin is implicitly an admin
	// of every org per middleware, so this is redundant — but
	// kept for parity with the live flow).
	_ = orgFakeFromServer(t, srv).AddMember(t.Context(), admin.ID, created.ID, organization.RoleAdmin)

	addBody, _ := json.Marshal(dto.AddOrganizationMemberRequest{UserID: bob.ID, Role: "member"})
	resp, _ = httpSrv.Client().Do(authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/organizations/"+created.ID.String()+"/members", sess, csrf, json.RawMessage(addBody)))
	resp.Body.Close()

	rename := "Acme Renamed"
	patchBody, _ := json.Marshal(dto.UpdateOrganizationRequest{Name: &rename})
	resp, _ = httpSrv.Client().Do(authedRequest(t, http.MethodPatch, httpSrv.URL+"/api/v1/organizations/"+created.ID.String(), sess, csrf, json.RawMessage(patchBody)))
	resp.Body.Close()

	// Verify each event.
	cases := []struct {
		action      string
		wantSubject string
	}{
		{audit.ActionOrgCreate, created.ID.String()},
		{audit.ActionOrgUpdate, created.ID.String()},
		{audit.ActionOrgMemberAdd, created.ID.String()},
	}
	for _, c := range cases {
		t.Run(c.action, func(t *testing.T) {
			e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == c.action })
			if !ok {
				t.Fatalf("no audit event with action=%q", c.action)
			}
			if e.Subject.Type != audit.SubjectOrganization {
				t.Errorf("subject.type = %q, want %q", e.Subject.Type, audit.SubjectOrganization)
			}
			if e.Subject.ID != c.wantSubject {
				t.Errorf("subject.id = %q, want %q", e.Subject.ID, c.wantSubject)
			}
		})
	}

	// member.add should put bob's id in metadata, not subject.id.
	if e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionOrgMemberAdd }); ok {
		if got := e.Metadata["user_id"]; got != bob.ID.String() {
			t.Errorf("member.add metadata.user_id = %v, want %s", got, bob.ID)
		}
	}
}

// authedRequest from handlers_test.go takes an `any` body but
// expects unparsed objects, not pre-marshalled bytes. Use a small
// adapter so the new tests can hand it raw JSON without re-encoding.
var _ = uuid.UUID{}
