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
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// patchString and patchPtr are tiny helpers so the test bodies
// stay readable when populating the *string fields on
// dto.UpdateUserRequest.
func patchString(s string) *string { return &s }

func TestGetUser_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/users/"+target.ID.String(), sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ListUserItem
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Email != target.Email {
		t.Errorf("email = %q", got.Email)
	}
}

func TestGetUser_NotFound(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	req := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/users/"+uuid.New().String(), sess, csrf, nil)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestUpdateUser_DisplayNameAndRole(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{
		DisplayName: patchString("Alice Renamed"),
		Role:        patchString(string(user.RolePlatformAdmin)),
	})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+target.ID.String(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.ListUserItem
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.DisplayName != "Alice Renamed" {
		t.Errorf("display_name = %q", got.DisplayName)
	}
	if got.Role != string(user.RolePlatformAdmin) {
		t.Errorf("role = %q", got.Role)
	}
	// Audit: a single user.update event with a changes map.
	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserUpdate })
	if !ok {
		t.Fatalf("missing user.update audit event")
	}
	if e.Subject.Type != audit.SubjectUser || e.Subject.ID != target.ID.String() {
		t.Errorf("audit subject = %+v", e.Subject)
	}
	changes, ok := e.Metadata["changes"].(map[string]any)
	if !ok {
		t.Fatalf("metadata.changes missing or not a map: %#v", e.Metadata["changes"])
	}
	if _, ok := changes["display_name"]; !ok {
		t.Errorf("changes lacks display_name: %v", changes)
	}
	if _, ok := changes["role"]; !ok {
		t.Errorf("changes lacks role: %v", changes)
	}
}

func TestUpdateUser_StatusFlipEmitsDisableEnable(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	disableBody, _ := json.Marshal(dto.UpdateUserRequest{Status: patchString("disabled")})
	r := authedRequest(t, http.MethodPatch, httpSrv.URL+"/api/v1/users/"+target.ID.String(), sess, csrf, json.RawMessage(disableBody))
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("disable PATCH: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable status = %d", resp.StatusCode)
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserDisable }); !ok {
		t.Errorf("expected user.disable audit event")
	}

	enableBody, _ := json.Marshal(dto.UpdateUserRequest{Status: patchString("active")})
	r2 := authedRequest(t, http.MethodPatch, httpSrv.URL+"/api/v1/users/"+target.ID.String(), sess, csrf, json.RawMessage(enableBody))
	resp2, err := httpSrv.Client().Do(r2)
	if err != nil {
		t.Fatalf("enable PATCH: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("enable status = %d", resp2.StatusCode)
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserEnable }); !ok {
		t.Errorf("expected user.enable audit event")
	}
}

func TestUpdateUser_EmailConflict409(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{Email: patchString("bob@example.com")})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+target.ID.String(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status = %d, want 409", resp.StatusCode)
	}
}

func TestUpdateUser_NoOpReturns200(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{
		DisplayName: patchString(target.DisplayName), // same value
		Role:        patchString(string(target.Role)),
	})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+target.ID.String(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	// Crucially: a no-op PATCH must NOT emit an audit event.
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserUpdate }); ok {
		t.Errorf("no-op PATCH should not emit user.update")
	}
}

func TestResetUserPassword_HappyPath(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.ResetUserPasswordRequest{NewPassword: "freshpass-123!"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/users/"+target.ID.String()+"/password", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserPasswordReset }); !ok {
		t.Errorf("expected user.password_reset audit event")
	}
	// New password actually works.
	if _, _, _ = login(t, httpSrv, target.Email, "freshpass-123!"); true {
		// login() t.Fatals on failure; reaching here means success.
	}
}

func TestResetUserPassword_RejectsShortPassword(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.ResetUserPasswordRequest{NewPassword: "short"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost,
		httpSrv.URL+"/api/v1/users/"+target.ID.String()+"/password", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (validation)", resp.StatusCode)
	}
}

func TestUpdateUser_EmailChangeRevokesSessions(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	// Open a session for the target user — that's the one we expect
	// to vanish after the admin renames their email.
	targetSess, _, _ := login(t, httpSrv, target.Email, "pw-pwwwwwwww")
	if _, err := repo.GetSession(t.Context(), targetSess); err != nil {
		t.Fatalf("seed session not found: %v", err)
	}
	adminSess, adminCsrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{Email: patchString("alice2@example.com")})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+target.ID.String(), adminSess, adminCsrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	// The target's session is gone.
	if _, err := repo.GetSession(t.Context(), targetSess); err == nil {
		t.Errorf("target session still present after email change; expected revocation")
	}
	// The admin's own session survives.
	if _, err := repo.GetSession(t.Context(), adminSess); err != nil {
		t.Errorf("admin session was revoked; expected it to survive: %v", err)
	}
}

func TestUpdateUser_DisplayNameOnlyKeepsSessions(t *testing.T) {
	// The "revoke on email change" hook keys on the email diff;
	// a display-name-only edit must NOT revoke.
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	targetSess, _, _ := login(t, httpSrv, target.Email, "pw-pwwwwwwww")
	adminSess, adminCsrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{DisplayName: patchString("Alice II")})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+target.ID.String(), adminSess, adminCsrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	if _, err := repo.GetSession(t.Context(), targetSess); err != nil {
		t.Errorf("target session was revoked on display-name edit: %v", err)
	}
}

func TestUpdateUser_LastAdminCannotDemoteSelf(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	// Sole platform admin in the system.
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{Role: patchString(string(user.RoleRegular))})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+admin.ID.String(), sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
	// And the role on disk did not change.
	got, _ := repo.Get(t.Context(), admin.ID)
	if got.Role != user.RolePlatformAdmin {
		t.Errorf("role = %q, want platform_admin (rejected save should not have written)", got.Role)
	}
}

func TestUpdateUser_LastAdminCannotDisableSelf(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{Status: patchString("disabled")})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+admin.ID.String(), sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

func TestUpdateUser_DemoteWithSecondAdminAllowed(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	other := seedUser(t, repo, "second-admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	// Demote `other` (the non-actor admin) → fine, two active admins
	// before the call so one remains afterwards.
	body, _ := json.Marshal(dto.UpdateUserRequest{Role: patchString(string(user.RoleRegular))})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+other.ID.String(), sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestUpdateUser_DemoteAlreadyRegularStaysOK(t *testing.T) {
	// Edge case: admin sends role=regular for someone who is already
	// regular. This is a no-op for the role, so the last-admin guard
	// must NOT trip even if there are zero platform admins.
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	target := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{
		Role:        patchString(string(user.RoleRegular)),
		DisplayName: patchString("Alice 2"),
	})
	req := authedRequest(t, http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+target.ID.String(), sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestUpdateUser_RegularUserForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	target := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.UpdateUserRequest{DisplayName: patchString("hacker")})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch,
		httpSrv.URL+"/api/v1/users/"+target.ID.String(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

// --- Self-service /me edits --------------------------------------------------

func TestSelfUpdate_DisplayName(t *testing.T) {
	httpSrv, repo, auditFake, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.SelfUpdateRequest{DisplayName: patchString("Alice II")})
	req := authedRequest(t, http.MethodPatch, httpSrv.URL+"/api/v1/me", sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	got, _ := repo.Get(t.Context(), alice.ID)
	if got.DisplayName != "Alice II" {
		t.Errorf("display_name = %q", got.DisplayName)
	}
	// Audit emits user.update with self=true marker.
	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserUpdate })
	if !ok {
		t.Fatalf("missing user.update audit event")
	}
	if got, _ := e.Metadata["self"].(bool); !got {
		t.Errorf("audit metadata.self = %v, want true", e.Metadata["self"])
	}
}

func TestSelfPassword_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.SelfPasswordRequest{
		CurrentPassword: "pw-pwwwwwwww",
		NewPassword:     "freshpassword123!",
	})
	req := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/me/password", sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	// Caller's session was revoked — login under the new password.
	if _, _, _ = login(t, httpSrv, alice.Email, "freshpassword123!"); true {
		// login() t.Fatals on failure; reaching here is success.
	}
	if _, err := repo.GetSession(t.Context(), sess); err == nil {
		t.Errorf("self-password-change did not revoke caller's own session")
	}
}

func TestSelfPassword_RejectsWrongCurrent(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.SelfPasswordRequest{
		CurrentPassword: "WRONG-pwwwwww",
		NewPassword:     "freshpassword123!",
	})
	req := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/me/password", sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
	// Session must NOT be revoked on a failed verification.
	if _, err := repo.GetSession(t.Context(), sess); err != nil {
		t.Errorf("session revoked on bad current-password: %v", err)
	}
}

func TestSelfPassword_RejectsShortNew(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.SelfPasswordRequest{
		CurrentPassword: "pw-pwwwwwwww",
		NewPassword:     "tooshort",
	})
	req := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/me/password", sess, csrf, json.RawMessage(body))
	resp, err := httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}
