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

// Suppress an unused import if any subtest is removed.
var _ = bytes.NewBuffer
