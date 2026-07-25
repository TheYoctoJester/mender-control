//go:build test || integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// createInvite has the platform admin invite email/role to org and
// returns the raw token from the create response.
func createInvite(t *testing.T, srv *httptest.Server, session, csrf string, orgID, email string, roleID uuid.UUID) dto.InvitationResponse {
	t.Helper()
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost,
		srv.URL+"/api/v1/organizations/"+orgID+"/invitations", session, csrf,
		dto.CreateInvitationRequest{Email: email, RoleID: roleID}))
	if err != nil {
		t.Fatalf("create invite: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create invite status = %d", resp.StatusCode)
	}
	var out dto.InvitationResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Token == "" {
		t.Fatal("create invite response missing token")
	}
	return out
}

// acceptInvite posts to the public accept endpoint (no auth).
func acceptInvite(t *testing.T, srv *httptest.Server, token string, body *dto.AcceptInvitationRequest) *http.Response {
	t.Helper()
	var rdr *bytes.Reader
	req := (*http.Request)(nil)
	if body != nil {
		raw, _ := json.Marshal(body)
		rdr = bytes.NewReader(raw)
		req, _ = http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/invitations/"+token+"/accept", rdr)
		req.Header.Set("Content-Type", "application/json")
	} else {
		req, _ = http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/invitations/"+token+"/accept", nil)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	return resp
}

func TestInvitation_ExistingUserAccepts(t *testing.T) {
	srv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	invitee := seedUser(t, repo, "invitee@example.com", "hunter2!!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	org, _ := server.organizations.CreateOrganization(context.Background(), organization.Organization{Name: "Acme"})
	inv := createInvite(t, srv, session, csrf, org.ID.String(), "invitee@example.com", authz.RoleOperatorID)

	resp := acceptInvite(t, srv, inv.Token, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("accept status = %d, want 200", resp.StatusCode)
	}
	var out dto.AcceptInvitationResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.AccountCreated {
		t.Error("existing user should not have an account created")
	}
	if ok, _ := server.authz.HasCapabilityAt(context.Background(), invitee.ID, org.ID, authz.CapDeviceRead); !ok {
		t.Error("invitee should have org access after accept")
	}

	// Token is single-use: a second accept is rejected.
	resp2 := acceptInvite(t, srv, inv.Token, nil)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusConflict {
		t.Errorf("second accept status = %d, want 409", resp2.StatusCode)
	}
}

func TestInvitation_NewUserAcceptsWithPassword(t *testing.T) {
	srv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	org, _ := server.organizations.CreateOrganization(context.Background(), organization.Organization{Name: "Beta"})
	inv := createInvite(t, srv, session, csrf, org.ID.String(), "newbie@example.com", authz.RoleOperatorID)

	// No password -> 422.
	noPass := acceptInvite(t, srv, inv.Token, &dto.AcceptInvitationRequest{})
	noPass.Body.Close()
	if noPass.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("accept without password status = %d, want 422", noPass.StatusCode)
	}

	resp := acceptInvite(t, srv, inv.Token, &dto.AcceptInvitationRequest{Password: "brand-new-pass-1!", DisplayName: "Newbie"})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("accept status = %d, want 200", resp.StatusCode)
	}
	var out dto.AcceptInvitationResponse
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if !out.AccountCreated {
		t.Error("expected a new account to be created")
	}
	created, err := repo.GetByEmail(context.Background(), "newbie@example.com")
	if err != nil {
		t.Fatalf("new account not found: %v", err)
	}
	if ok, _ := server.authz.HasCapabilityAt(context.Background(), created.ID, org.ID, authz.CapDeviceRead); !ok {
		t.Error("new user should have org access after accept")
	}
	// The new account can log in with the password it set.
	login(t, srv, "newbie@example.com", "brand-new-pass-1!")
}

func TestInvitation_RevokeThenAcceptFails(t *testing.T) {
	srv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	seedUser(t, repo, "invitee@example.com", "hunter2!!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	org, _ := server.organizations.CreateOrganization(context.Background(), organization.Organization{Name: "Gamma"})
	inv := createInvite(t, srv, session, csrf, org.ID.String(), "invitee@example.com", authz.RoleOperatorID)

	// List shows the pending invite, without a token.
	listResp, _ := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/organizations/"+org.ID.String()+"/invitations", session, csrf, nil))
	var list dto.ListInvitationsResponse
	_ = json.NewDecoder(listResp.Body).Decode(&list)
	listResp.Body.Close()
	if len(list.Items) != 1 || list.Items[0].Token != "" {
		t.Fatalf("list invitations = %+v (token should be empty)", list.Items)
	}

	// Revoke.
	revResp, _ := srv.Client().Do(authedRequest(t, http.MethodDelete,
		srv.URL+"/api/v1/organizations/"+org.ID.String()+"/invitations/"+inv.ID.String(), session, csrf, nil))
	revResp.Body.Close()
	if revResp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke status = %d, want 204", revResp.StatusCode)
	}

	// Accept now fails.
	acc := acceptInvite(t, srv, inv.Token, nil)
	acc.Body.Close()
	if acc.StatusCode != http.StatusConflict {
		t.Errorf("accept after revoke status = %d, want 409", acc.StatusCode)
	}
}

func TestInvitation_MyInvitations(t *testing.T) {
	srv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	seedUser(t, repo, "invitee@example.com", "hunter2!!", user.RoleRegular)
	adminSession, adminCSRF, _ := login(t, srv, "admin@example.com", "hunter2!")

	org, _ := server.organizations.CreateOrganization(context.Background(), organization.Organization{Name: "Delta"})
	createInvite(t, srv, adminSession, adminCSRF, org.ID.String(), "invitee@example.com", authz.RoleOperatorID)

	inviteeSession, inviteeCSRF, _ := login(t, srv, "invitee@example.com", "hunter2!!")
	resp, _ := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/me/invitations", inviteeSession, inviteeCSRF, nil))
	defer resp.Body.Close()
	var mine dto.MyInvitationsResponse
	if err := json.NewDecoder(resp.Body).Decode(&mine); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(mine.Items) != 1 || mine.Items[0].OrganizationName != "Delta" {
		t.Fatalf("my invitations = %+v", mine.Items)
	}
}
