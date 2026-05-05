//go:build test || integration

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func impersonate(t *testing.T, srv *httptest.Server, sess, csrf string, targetID uuid.UUID) *http.Response {
	t.Helper()
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/admin/impersonate/"+targetID.String(), nil)
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)
	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("impersonate: %v", err)
	}
	return resp
}

func stopImpersonation(t *testing.T, srv *httptest.Server, sess, csrf string) *http.Response {
	t.Helper()
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/auth/stop-impersonation", nil)
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)
	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("stop-impersonation: %v", err)
	}
	return resp
}

func TestImpersonate_HappyPath(t *testing.T) {
	srv, repo, audit, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	_ = audit
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	resp := impersonate(t, srv, sess, csrf, alice.ID)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ImpersonationStateResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.Impersonating || got.User.ID != alice.ID {
		t.Errorf("response = %+v; want impersonating=true, user=alice", got)
	}
	if got.Impersonator == nil || got.Impersonator.ID != admin.ID {
		t.Errorf("impersonator = %+v; want admin", got.Impersonator)
	}

	// /auth/me now reports alice + admin as impersonator.
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/auth/me", nil)
	r.Header.Set("Cookie", "mc_session="+sess)
	meResp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("/auth/me: %v", err)
	}
	defer meResp.Body.Close()
	var me dto.MeResponse
	if err := json.NewDecoder(meResp.Body).Decode(&me); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if me.ID != alice.ID || me.Impersonator == nil || me.Impersonator.ID != admin.ID {
		t.Errorf("/auth/me = %+v; want alice with admin impersonator", me)
	}
}

func TestImpersonate_RefusesAdminTarget(t *testing.T) {
	srv, repo, _, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	other := seedUser(t, repo, "admin2@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	resp := impersonate(t, srv, sess, csrf, other.ID)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 (admin-target refused)", resp.StatusCode)
	}
}

func TestImpersonate_RefusesSelf(t *testing.T) {
	srv, repo, _, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	resp := impersonate(t, srv, sess, csrf, admin.ID)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 (self-target refused)", resp.StatusCode)
	}
}

func TestImpersonate_404OnUnknownTarget(t *testing.T) {
	srv, repo, _, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	resp := impersonate(t, srv, sess, csrf, uuid.New())
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestStopImpersonation_NoOpWhenNotImpersonating(t *testing.T) {
	srv, repo, _, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	resp := stopImpersonation(t, srv, sess, csrf)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.ImpersonationStateResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Impersonating || got.User.ID != admin.ID {
		t.Errorf("response = %+v; want impersonating=false, user=admin", got)
	}
}

func TestImpersonate_ThenStop_Roundtrip(t *testing.T) {
	srv, repo, _, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")

	startResp := impersonate(t, srv, sess, csrf, alice.ID)
	startResp.Body.Close()
	if startResp.StatusCode != http.StatusOK {
		t.Fatalf("start: %d", startResp.StatusCode)
	}

	stopResp := stopImpersonation(t, srv, sess, csrf)
	defer stopResp.Body.Close()
	if stopResp.StatusCode != http.StatusOK {
		t.Fatalf("stop: %d", stopResp.StatusCode)
	}
	var got dto.ImpersonationStateResponse
	if err := json.NewDecoder(stopResp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Impersonating || got.User.ID != admin.ID {
		t.Errorf("post-stop response = %+v; want impersonating=false, user=admin", got)
	}
}

func TestImpersonate_PlatformPlatformAdminOnlyEndpointsBlockedDuringImpersonation(t *testing.T) {
	srv, repo, _, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	resp := impersonate(t, srv, sess, csrf, alice.ID)
	resp.Body.Close()

	// /api/v1/users is admin-only. While impersonating alice the
	// effective role is end_user → 403.
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/users", nil)
	r.Header.Set("Cookie", "mc_session="+sess)
	usersResp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET /users: %v", err)
	}
	defer usersResp.Body.Close()
	if usersResp.StatusCode != http.StatusForbidden {
		t.Errorf("GET /users while impersonating: status = %d, want 403", usersResp.StatusCode)
	}

	// And starting another impersonation also 403s — the
	// PlatformAdminOnly gate sees alice as the effective user.
	startAgainResp := impersonate(t, srv, sess, csrf, alice.ID)
	defer startAgainResp.Body.Close()
	if startAgainResp.StatusCode != http.StatusForbidden {
		t.Errorf("nested impersonate: status = %d, want 403", startAgainResp.StatusCode)
	}
}

func TestImpersonate_RejectsBareAuthRequiredCallers(t *testing.T) {
	srv, repo, _, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	end := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	other := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)

	sess, csrf, _ := login(t, srv, end.Email, "pw-pwwwwwwww")
	resp := impersonate(t, srv, sess, csrf, other.ID)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("end-user calling impersonate: status = %d, want 403", resp.StatusCode)
	}
}

// TestImpersonate_AuditAttributesActorToImpersonator pins the
// invariant that an action taken DURING impersonation is recorded
// in the audit log against the impersonator (the real human),
// not the effective (impersonated) user. Without this, an admin
// can impersonate a user, do something destructive, and the audit
// trail will frame the user.
func TestImpersonate_AuditAttributesActorToImpersonator(t *testing.T) {
	srv, repo, auditFake, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)

	sess, csrf, _ := login(t, srv, admin.Email, "pw-pwwwwwwww")
	if r := impersonate(t, srv, sess, csrf, alice.ID); r.StatusCode != http.StatusOK {
		t.Fatalf("impersonate setup: %d", r.StatusCode)
	}

	// Take a self-update action while impersonating. The handler
	// is gated by the AuthRequired group only, so an effective-end-
	// user (impersonated alice) can reach it.
	body, _ := json.Marshal(map[string]any{"display_name": "Alice via Admin"})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch, srv.URL+"/api/v1/me", bytes.NewReader(body))
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)
	r.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(r)
	if err != nil {
		t.Fatalf("PATCH /me: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /me status = %d", resp.StatusCode)
	}

	// Find the user.update audit event written for alice.
	ev, ok := auditFake.Find(func(e audit.Event) bool {
		return e.Action == "user.update" && e.Subject.ID == alice.ID.String()
	})
	if !ok {
		t.Fatal("no user.update audit event recorded")
	}
	if ev.ActorID == nil || *ev.ActorID != admin.ID {
		t.Errorf("actor_id = %v; want admin %v", ev.ActorID, admin.ID)
	}
	if ev.ActorEmail != admin.Email {
		t.Errorf("actor_email = %q; want admin %q", ev.ActorEmail, admin.Email)
	}
	if got, want := ev.Metadata["effective_user_id"], alice.ID.String(); got != want {
		t.Errorf("effective_user_id = %v; want alice %s", got, want)
	}
	if got, want := ev.Metadata["effective_user_email"], alice.Email; got != want {
		t.Errorf("effective_user_email = %v; want alice %s", got, want)
	}
}

// TestImpersonate_ResponseCarriesAdminOrganizationIDs pins the
// invariant that the impersonate response surfaces the EFFECTIVE
// user's admin orgs, not the impersonator's. The SPA reads this
// to navigate to the correct post-impersonation home (an org
// admin's /devices vs a plain regular user's /me/devices)
// without a follow-up /auth/me round-trip.
func TestImpersonate_ResponseCarriesAdminOrganizationIDs(t *testing.T) {
	httpSrv, repo, _, srv := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)

	// Make alice an org admin of one freshly-created org; bob stays
	// a plain regular user.
	orgFake := orgFakeFromServer(t, srv)
	acme, _ := orgFake.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err := orgFake.AddMember(t.Context(), alice.ID, acme.ID, organization.RoleAdmin); err != nil {
		t.Fatalf("AddMember alice: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	// Impersonating alice → response includes acme's id.
	resp := impersonate(t, httpSrv, sess, csrf, alice.ID)
	defer resp.Body.Close()
	var got dto.ImpersonationStateResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.AdminOrganizationIDs) != 1 || got.AdminOrganizationIDs[0] != acme.ID {
		t.Errorf("alice impersonation admin_organization_ids = %v; want [%v]",
			got.AdminOrganizationIDs, acme.ID)
	}

	// Stop impersonation → response includes the impersonator's
	// (admin's) admin orgs. Platform admins have no membership rows
	// (they're admins of every org implicitly), so the field is
	// empty rather than enumerating every org.
	stopResp := stopImpersonation(t, httpSrv, sess, csrf)
	defer stopResp.Body.Close()
	var stopGot dto.ImpersonationStateResponse
	if err := json.NewDecoder(stopResp.Body).Decode(&stopGot); err != nil {
		t.Fatalf("decode stop: %v", err)
	}
	if len(stopGot.AdminOrganizationIDs) != 0 {
		t.Errorf("stop admin_organization_ids = %v; want empty for platform admin",
			stopGot.AdminOrganizationIDs)
	}

	// And impersonating bob (a plain regular user) returns an empty
	// list — no admin memberships.
	bobResp := impersonate(t, httpSrv, sess, csrf, bob.ID)
	defer bobResp.Body.Close()
	var bobGot dto.ImpersonationStateResponse
	if err := json.NewDecoder(bobResp.Body).Decode(&bobGot); err != nil {
		t.Fatalf("decode bob: %v", err)
	}
	if len(bobGot.AdminOrganizationIDs) != 0 {
		t.Errorf("bob impersonation admin_organization_ids = %v; want empty",
			bobGot.AdminOrganizationIDs)
	}
}

// Suppress an unused import if any subtest is removed.
var _ = bytes.NewBuffer
