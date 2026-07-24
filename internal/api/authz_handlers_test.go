//go:build test || integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func TestListCapabilities_Authenticated(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "u@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "u@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/capabilities", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ListCapabilitiesResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Items) != 27 {
		t.Fatalf("want 27 capabilities, got %d", len(got.Items))
	}
}

func TestListOrganizationRoles_IncludesDefaults(t *testing.T) {
	srv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	org, err := server.organizations.CreateOrganization(context.Background(), organization.Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/organizations/"+org.ID.String()+"/roles", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ListRolesResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	keys := map[string]bool{}
	for _, role := range got.Items {
		keys[role.Key] = true
	}
	for _, want := range []string{"owner", "admin", "operator", "viewer"} {
		if !keys[want] {
			t.Errorf("default role %q missing from listing", want)
		}
	}
}

func TestGetMyAccess_ReflectsAssignments(t *testing.T) {
	srv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	u := seedUser(t, repo, "member@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "member@example.com", "hunter2!")

	org, err := server.organizations.CreateOrganization(context.Background(), organization.Organization{Name: "Beta"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	// Admin membership -> Admin role assignment via the harness bridge.
	if err := server.organizations.AddMember(context.Background(), u.ID, org.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("add member: %v", err)
	}

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/me/access", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.AccessResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Assignments) != 1 || got.Assignments[0].OrganizationID != org.ID {
		t.Fatalf("assignments = %+v", got.Assignments)
	}
	caps := got.EffectiveCapabilities[org.ID.String()]
	found := false
	for _, c := range caps {
		if c == authz.CapMemberAdd {
			found = true
		}
	}
	if !found {
		t.Errorf("admin at org should have %s; got %v", authz.CapMemberAdd, caps)
	}
}

func TestOrgHierarchyReads(t *testing.T) {
	srv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")
	ctx := context.Background()

	a, _ := server.organizations.CreateOrganization(ctx, organization.Organization{Name: "A"})
	b, _ := server.organizations.CreateOrganization(ctx, organization.Organization{Name: "B"})
	c, _ := server.organizations.CreateOrganization(ctx, organization.Organization{Name: "C"})
	if err := server.authz.AddEdge(ctx, a.ID, b.ID, nil); err != nil {
		t.Fatalf("edge a->b: %v", err)
	}
	if err := server.authz.AddEdge(ctx, b.ID, c.ID, nil); err != nil {
		t.Fatalf("edge b->c: %v", err)
	}

	descendants := hierarchyIDs(t, srv, session, csrf, "/api/v1/organizations/"+a.ID.String()+"/descendants")
	if !descendants[b.ID.String()] || !descendants[c.ID.String()] {
		t.Errorf("A descendants should include B and C, got %v", descendants)
	}
	ancestors := hierarchyIDs(t, srv, session, csrf, "/api/v1/organizations/"+c.ID.String()+"/ancestors")
	if !ancestors[a.ID.String()] || !ancestors[b.ID.String()] {
		t.Errorf("C ancestors should include A and B, got %v", ancestors)
	}
	children := hierarchyIDs(t, srv, session, csrf, "/api/v1/organizations/"+a.ID.String()+"/children")
	if !children[b.ID.String()] || children[c.ID.String()] {
		t.Errorf("A children should be exactly {B}, got %v", children)
	}
}

func hierarchyIDs(t *testing.T, srv *httptest.Server, session, csrf, path string) map[string]bool {
	t.Helper()
	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+path, session, csrf, nil))
	if err != nil {
		t.Fatalf("request %s: %v", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s status = %d", path, resp.StatusCode)
	}
	var got dto.OrgRelativesResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	out := map[string]bool{}
	for _, it := range got.Items {
		out[it.ID.String()] = true
	}
	return out
}
