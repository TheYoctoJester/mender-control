//go:build test || integration

package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/auth"
	"github.com/TheYoctoJester/mender-control/internal/config"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/group"
	domimage "github.com/TheYoctoJester/mender-control/internal/domain/image"
	"github.com/TheYoctoJester/mender-control/internal/domain/invitation"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/overview"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/mender"
	"github.com/TheYoctoJester/mender-control/internal/observability"
)

// errProberNotConfigured is returned by the default test prober. Test cases
// that exercise the test-mender endpoint should construct a server via
// testServerWithProber with an explicit fake.
var errProberNotConfigured = stringError("test prober not configured")

type stringError string

func (e stringError) Error() string { return string(e) }

type fakeProber struct {
	user mender.UserMe
	err  error
}

func (p *fakeProber) Probe(_ context.Context, _, _ string) (mender.UserMe, error) {
	return p.user, p.err
}

// testServer wires up a real *Server backed by an in-memory user.Fake. It
// returns the server, the underlying repo (for seed/inspect), and the audit
// fake (so tests can assert on emitted events). The mender probe defaults
// to a fake that returns ErrNotConfigured; tests that exercise it should
// use testServerWithProber.
func testServer(t *testing.T) (*httptest.Server, *user.Fake, *audit.Fake) {
	srv, repo, auditFake, _ := testServerWithProber(t, &fakeProber{err: errProberNotConfigured})
	return srv, repo, auditFake
}

func testServerWithProber(t *testing.T, prober MenderProber) (*httptest.Server, *user.Fake, *audit.Fake, *Server) {
	srv, repo, auditFake, _, _, _, server := testServerWithDevices(t, prober)
	return srv, repo, auditFake, server
}

// testServerFull is the most flexible test harness — it returns the audit
// fake, sysconfig fake, PAT-secret fake, and device fake so tests covering
// the bootstrap and device-list flows can assert on persisted state.
func testServerFull(
	t *testing.T,
	prober MenderProber,
) (*httptest.Server, *user.Fake, *audit.Fake, *sysconfig.Fake, *mender.FakePATSecretStore, *device.Fake) {
	srv, repo, auditFake, sysconfigFake, patFake, deviceFake, _ := testServerWithDevices(t, prober)
	return srv, repo, auditFake, sysconfigFake, patFake, deviceFake
}

func testServerWithDevices(
	t *testing.T,
	prober MenderProber,
) (*httptest.Server, *user.Fake, *audit.Fake, *sysconfig.Fake, *mender.FakePATSecretStore, *device.Fake, *Server) {
	t.Helper()
	repo := user.NewFake()
	auditFake := audit.NewFake()
	sysconfigFake := sysconfig.NewFake()
	patFake := mender.NewFakePATSecretStore()
	deviceFake := device.NewFake()
	ownershipFake := ownership.NewFake()
	channelFake := channel.NewFake()
	organizationFake := organization.NewFake()
	authzFake := authz.NewFake()
	// Bridge the legacy organization.Fake membership onto the authz
	// Fake so existing test setup (organizationFake.AddMember /
	// CreateOrganization) transparently populates role assignments and
	// the org closure the capability middleware now reads. admin ->
	// Admin role, member -> Operator (preserving today's behaviour,
	// matching the org_dag_rbac migration backfill).
	organizationFake.SetOnOrgCreate(func(orgID uuid.UUID) {
		_ = authzFake.SeedOrgClosure(context.Background(), orgID)
	})
	organizationFake.SetOnMemberChange(func(userID, orgID uuid.UUID, role organization.Role, removed bool) {
		authzFake.ClearAssignments(userID, orgID)
		if removed {
			return
		}
		roleID := authz.RoleOperatorID
		if role == organization.RoleAdmin {
			roleID = authz.RoleAdminID
		}
		authzFake.SeedAssignment(userID, orgID, roleID)
	})
	// Seed the Default Org so auto-add-on-create works in tests
	// the same way it does against a freshly-migrated DB. Tests
	// that want a different org can either CreateOrganization or
	// just ignore the seeded one.
	organizationFake.SeedDefault()
	groupFake := group.NewFake()
	// Wire the group fake to the device fake so the cross-org
	// AddMember branch fires correctly when tests seed devices.
	groupFake.SetDeviceOrgLookup(func(ctx context.Context, deviceID uuid.UUID) (*uuid.UUID, bool) {
		d, err := deviceFake.Get(ctx, deviceID)
		if err != nil {
			return nil, false
		}
		return d.OrganizationID, true
	})
	// Mirror the production EXISTS subquery: the device fake's
	// GroupIDs filter consults the group fake to decide whether a
	// device is in any of the requested groups.
	deviceFake.SetGroupMembershipLookup(func(deviceID uuid.UUID, groupIDs []uuid.UUID) bool {
		gs, err := groupFake.ListGroupsForDevice(context.Background(), deviceID)
		if err != nil {
			return false
		}
		for _, want := range groupIDs {
			for _, g := range gs {
				if g.ID == want {
					return true
				}
			}
		}
		return false
	})
	claimFake := claim.NewFake()
	deploymentFake := deployment.NewFake()
	releaseFake := release.NewFake()
	overviewFake := overview.NewFake()
	imageFake := domimage.NewFake()
	hasher := auth.NewBcryptHasher(4)
	identity := auth.NewBcryptIdentitySource(repo)
	sessions := auth.NewSessionStore(repo.Sessions(), repo, auth.SessionStoreConfig{
		DefaultTTL:    time.Hour,
		RememberMeTTL: 24 * time.Hour,
	})
	cfg := &config.Config{
		Env:      config.EnvTest,
		LogLevel: "info",
		Auth:     config.AuthConfig{CookieSecure: false},
	}
	logger := observability.InitLogger("test", slog.LevelError)
	auditSvc := audit.NewService(auditFake).WithLogger(logger)

	srv := NewServer(ServerDeps{
		Config:         cfg,
		Users:          repo,
		Sessions:       sessions,
		Identity:       identity,
		Hasher:         hasher,
		UserSvc:        user.NewService(repo),
		AuditSvc:       auditSvc,
		MenderProber:   prober,
		SysConfig:      sysconfigFake,
		MenderPATStore: patFake,
		Devices:        deviceFake,
		Ownerships:     ownershipFake,
		Channels:       channelFake,
		Organizations:  organizationFake,
		Authz:          authzFake,
		Invitations:    invitation.NewFake(),
		Groups:         groupFake,
		Claims:         claimFake,
		Deployments:    deploymentFake,
		Releases:       releaseFake,
		Overview:       overviewFake,
		Images:         imageFake,
		Logger:         logger,
	})
	httpSrv := httptest.NewServer(srv.Routes())
	t.Cleanup(httpSrv.Close)
	return httpSrv, repo, auditFake, sysconfigFake, patFake, deviceFake, srv
}

// seedUser writes a fully-formed user (with bcrypt password) into the fake.
func seedUser(t *testing.T, repo *user.Fake, email, password string, role user.Role) user.User {
	t.Helper()
	hasher := auth.NewBcryptHasher(4)
	hash, err := hasher.Hash(password)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	u := user.User{
		ID:           uuid.New(),
		Email:        user.NormalizeEmail(email),
		DisplayName:  email,
		Role:         role,
		Status:       user.StatusActive,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := repo.Create(t.Context(), u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}

func login(t *testing.T, srv *httptest.Server, email, password string) (sessionCookie, csrfCookie string, body dto.LoginResponse) {
	t.Helper()
	payload, _ := json.Marshal(dto.LoginRequest{Email: email, Password: password})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/auth/login", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, want 200", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode login resp: %v", err)
	}
	for _, c := range resp.Cookies() {
		switch c.Name {
		case auth.CookieName:
			sessionCookie = c.Value
		case auth.CSRFCookieName:
			csrfCookie = c.Value
		}
	}
	if sessionCookie == "" || csrfCookie == "" {
		t.Fatalf("missing cookies in login response: session=%q csrf=%q", sessionCookie, csrfCookie)
	}
	return sessionCookie, csrfCookie, body
}

func authedRequest(t *testing.T, method, url string, sessionCookie, csrfCookie string, body any) *http.Request {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rdr = bytes.NewReader(raw)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, _ := http.NewRequestWithContext(t.Context(), method, url, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sessionCookie})
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrfCookie})
	if csrfCookie != "" {
		req.Header.Set(auth.CSRFHeaderName, csrfCookie)
	}
	return req
}

// --- Login ------------------------------------------------------------------

func TestLogin_HappyPath(t *testing.T) {
	srv, repo, _ := testServer(t)
	u := seedUser(t, repo, "alice@example.com", "hunter2!", user.RoleRegular)

	sessionCookie, csrfCookie, body := login(t, srv, "Alice@Example.com", "hunter2!")

	if body.User.ID != u.ID {
		t.Errorf("user.id mismatch: %v want %v", body.User.ID, u.ID)
	}
	if body.User.Role != string(user.RoleRegular) {
		t.Errorf("role = %q, want regular", body.User.Role)
	}
	if sessionCookie == "" || csrfCookie == "" {
		t.Errorf("cookies missing")
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "bob@example.com", "hunter2!", user.RoleRegular)

	resp := postJSON(t, srv, "/api/v1/auth/login", dto.LoginRequest{Email: "bob@example.com", Password: "wrong!!!"})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeUnauthenticated)
}

func TestLogin_UnknownUser(t *testing.T) {
	srv, _, _ := testServer(t)
	resp := postJSON(t, srv, "/api/v1/auth/login", dto.LoginRequest{Email: "missing@example.com", Password: "hunter2!"})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeUnauthenticated)
}

func TestLogin_DisabledUser(t *testing.T) {
	srv, repo, _ := testServer(t)
	u := seedUser(t, repo, "carol@example.com", "hunter2!", user.RoleRegular)
	if err := repo.SetStatus(t.Context(), u.ID, user.StatusDisabled); err != nil {
		t.Fatalf("disable: %v", err)
	}
	// Disabled-account login MUST return 401 invalid_credentials
	// (NOT 403) so the response is indistinguishable from a wrong-
	// password attempt against an active account. Distinguishing
	// disabled accounts on the wire turns login into an account-
	// enumeration oracle.
	resp := postJSON(t, srv, "/api/v1/auth/login", dto.LoginRequest{Email: "carol@example.com", Password: "hunter2!"})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeUnauthenticated)
}

// --- Logout, Me, CSRF -------------------------------------------------------

func TestLogout_HappyPath(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "dan@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "dan@example.com", "hunter2!")

	req := authedRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/logout", session, csrf, nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("logout: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("logout status = %d, want 204", resp.StatusCode)
	}

	// Subsequent /me with the now-revoked session must 401.
	meReq := authedRequest(t, http.MethodGet, srv.URL+"/api/v1/auth/me", session, csrf, nil)
	meResp, err := srv.Client().Do(meReq)
	if err != nil {
		t.Fatalf("me after logout: %v", err)
	}
	defer meResp.Body.Close()
	if meResp.StatusCode != http.StatusUnauthorized {
		t.Errorf("me-after-logout status = %d, want 401", meResp.StatusCode)
	}
}

func TestMe_HappyPath(t *testing.T) {
	srv, repo, _ := testServer(t)
	u := seedUser(t, repo, "eve@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "eve@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/auth/me", session, csrf, nil))
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me status = %d", resp.StatusCode)
	}
	var got dto.MeResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if got.ID != u.ID {
		t.Errorf("id mismatch: %v vs %v", got.ID, u.ID)
	}
	if got.LastLoginAt == nil {
		t.Error("expected last_login_at to be set after login")
	}
}

func TestMe_Unauthenticated(t *testing.T) {
	srv, _, _ := testServer(t)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/auth/me", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestCSRF_RefreshEndpoint(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "frank@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "frank@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/auth/csrf", session, csrf, nil))
	if err != nil {
		t.Fatalf("csrf: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("csrf status = %d", resp.StatusCode)
	}
	var got dto.CSRFResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.CSRFToken == "" || got.CSRFToken == csrf {
		t.Errorf("expected fresh csrf token, got %q (vs %q)", got.CSRFToken, csrf)
	}
}

// --- CSRF enforcement -------------------------------------------------------

func TestCSRF_RejectsMissingHeaderOnPost(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "gail@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "gail@example.com", "hunter2!")

	// Build a POST without the X-CSRF-Token header.
	body, _ := json.Marshal(dto.CreateUserRequest{Email: "new@example.com", DisplayName: "n", Role: "regular", InitialPassword: "hunter22!"})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/users", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeCSRFInvalid)
}

// --- Users (admin) ----------------------------------------------------------

func TestListUsers_PlatformAdminOnly(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "enduser@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "enduser@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/users", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403 for end_user listing users", resp.StatusCode)
	}
}

func TestListUsers_HappyPath(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	seedUser(t, repo, "u1@example.com", "hunter2!", user.RoleRegular)
	seedUser(t, repo, "u2@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/users", session, csrf, nil))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var page dto.ListUsersResponse
	if decErr := json.NewDecoder(resp.Body).Decode(&page); decErr != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(page.Items) != 3 {
		t.Errorf("got %d users, want 3", len(page.Items))
	}
}

func TestCreateUser_HappyPath(t *testing.T) {
	srv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	body := dto.CreateUserRequest{
		Email:           "fresh@example.com",
		DisplayName:     "Fresh",
		Role:            string(user.RoleRegular),
		InitialPassword: "fresh-pass-1!",
	}
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost, srv.URL+"/api/v1/users", session, csrf, body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var got dto.CreateUserResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Email != "fresh@example.com" {
		t.Errorf("email mismatch: %q", got.Email)
	}
	if got.Status != string(user.StatusActive) {
		t.Errorf("status mismatch: %q", got.Status)
	}
	// New users are no longer auto-joined to any organization; org
	// access is granted explicitly or via an invitation.
	if _, mErr := server.organizations.MembershipFor(t.Context(), got.ID, organization.DefaultOrganizationID); mErr == nil {
		t.Error("new user should not be auto-added to the Default Organization")
	}
}

func TestCreateUser_PlatformAdminNoAutoJoin(t *testing.T) {
	srv, repo, _, _, _, _, server := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	body := dto.CreateUserRequest{
		Email:           "second-admin@example.com",
		DisplayName:     "Second Admin",
		Role:            string(user.RolePlatformAdmin),
		InitialPassword: "second-admin-1!",
	}
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost, srv.URL+"/api/v1/users", session, csrf, body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.CreateUserResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// A platform admin needs no org membership (the global role
	// bypasses org gates), and is no longer auto-joined.
	if _, mErr := server.organizations.MembershipFor(t.Context(), got.ID, organization.DefaultOrganizationID); mErr == nil {
		t.Error("platform admin should not be auto-added to the Default Organization")
	}
}

func TestCreateUser_DuplicateConflict(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	body := dto.CreateUserRequest{Email: "admin@example.com", DisplayName: "X", Role: "regular", InitialPassword: "hunter22!"}
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost, srv.URL+"/api/v1/users", session, csrf, body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status = %d, want 409", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeConflict)
}

func TestCreateUser_UnknownFields(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	raw := []byte(`{"email":"x@y.co","display_name":"X","role":"regular","initial_password":"hunter22!","extra":"nope"}`)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/v1/users", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	req.Header.Set(auth.CSRFHeaderName, csrf)

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeUnknownFields)
}

// --- helpers ----------------------------------------------------------------

func postJSON(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	return resp
}

func expectErrorCode(t *testing.T, resp *http.Response, want string) {
	t.Helper()
	var env ErrorEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if env.Error.Code != want {
		t.Errorf("error code = %q, want %q", env.Error.Code, want)
	}
}

// --- Audit emission --------------------------------------------------------

func TestAudit_LoginSucceededEmitsEvent(t *testing.T) {
	srv, repo, auditFake := testServer(t)
	u := seedUser(t, repo, "audit-login@example.com", "hunter2!", user.RoleRegular)

	login(t, srv, "audit-login@example.com", "hunter2!")

	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserLogin })
	if !ok {
		t.Fatalf("expected user.login event; events=%+v", auditFake.Snapshot())
	}
	if e.ActorID == nil || *e.ActorID != u.ID {
		t.Errorf("actor id mismatch: %v", e.ActorID)
	}
	if e.ActorEmail != u.Email {
		t.Errorf("actor email = %q, want %q", e.ActorEmail, u.Email)
	}
	if e.Subject.Type != audit.SubjectUser || e.Subject.ID != u.ID.String() {
		t.Errorf("subject = %+v", e.Subject)
	}
	if e.Severity != audit.SeverityInfo {
		t.Errorf("severity = %q", e.Severity)
	}
}

func TestAudit_LoginFailedEmitsWarning(t *testing.T) {
	srv, repo, auditFake := testServer(t)
	seedUser(t, repo, "audit-fail@example.com", "hunter2!", user.RoleRegular)

	resp := postJSON(t, srv, "/api/v1/auth/login", dto.LoginRequest{
		Email: "audit-fail@example.com", Password: "wrongpassword!",
	})
	resp.Body.Close()

	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserLoginFailed })
	if !ok {
		t.Fatalf("expected user.login_failed event; got %+v", auditFake.Snapshot())
	}
	if e.Severity != audit.SeverityWarning {
		t.Errorf("severity = %q, want warning", e.Severity)
	}
	if e.Subject.Type != audit.SubjectSystem {
		t.Errorf("subject type = %q, want system", e.Subject.Type)
	}
	if got := e.Metadata["email_attempted"]; got != "audit-fail@example.com" {
		t.Errorf("metadata.email_attempted = %v", got)
	}
}

func TestAudit_LoginFailed_UnknownUserEmits(t *testing.T) {
	srv, _, auditFake := testServer(t)

	resp := postJSON(t, srv, "/api/v1/auth/login", dto.LoginRequest{
		Email: "ghost@example.com", Password: "hunter2!",
	})
	resp.Body.Close()

	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserLoginFailed })
	if !ok {
		t.Fatal("expected user.login_failed event for unknown email")
	}
	if e.ActorID != nil {
		t.Errorf("expected nil actor for unknown user, got %v", e.ActorID)
	}
}

func TestAudit_LogoutEmitsEvent(t *testing.T) {
	srv, repo, auditFake := testServer(t)
	u := seedUser(t, repo, "audit-logout@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "audit-logout@example.com", "hunter2!")

	req := authedRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/logout", session, csrf, nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("logout: %v", err)
	}
	resp.Body.Close()

	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserLogout })
	if !ok {
		t.Fatal("expected user.logout event")
	}
	if e.ActorID == nil || *e.ActorID != u.ID {
		t.Errorf("actor id mismatch: %v", e.ActorID)
	}
}

// --- Audit read endpoint ---------------------------------------------------

// TestListAudit_RegularUserScoped: the audit log is now capability
// scoped rather than platform-admin-only. A regular user with no
// audit:read anywhere reaches the endpoint but sees an empty feed
// (200), rather than a 403.
func TestListAudit_RegularUserScoped(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "enduser-audit@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "enduser-audit@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/audit", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (scoped, empty)", resp.StatusCode)
	}
	var out dto.ListAuditResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Items) != 0 {
		t.Errorf("items = %d, want 0 (no audit:read scope)", len(out.Items))
	}
}

func TestListAudit_ReturnsEvents(t *testing.T) {
	srv, repo, _ := testServer(t)
	admin := seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/audit", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var page dto.ListAuditResponse
	if decErr := json.NewDecoder(resp.Body).Decode(&page); decErr != nil {
		t.Fatalf("decode: %v", err)
	}
	// At minimum, the admin's own login event should be present.
	if len(page.Items) < 1 {
		t.Fatalf("expected at least 1 audit event, got %d", len(page.Items))
	}
	var loginEvent *dto.AuditEventItem
	for i := range page.Items {
		if page.Items[i].Action == audit.ActionUserLogin {
			loginEvent = &page.Items[i]
			break
		}
	}
	if loginEvent == nil {
		t.Fatalf("user.login event missing; got %+v", page.Items)
	}
	if loginEvent.Actor == nil {
		t.Errorf("expected resolved actor for user.login")
	}
	if loginEvent.Actor != nil && loginEvent.Actor.DisplayName != admin.DisplayName {
		t.Errorf("actor display_name = %q, want %q", loginEvent.Actor.DisplayName, admin.DisplayName)
	}
}

func TestListAudit_FilterByAction(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	// Create an end user to seed user.create + user.login events.
	createBody := dto.CreateUserRequest{Email: "second@example.com", DisplayName: "S", Role: "regular", InitialPassword: "secondpass1!"}
	if resp, err := srv.Client().Do(authedRequest(t, http.MethodPost, srv.URL+"/api/v1/users", session, csrf, createBody)); err != nil {
		t.Fatalf("create: %v", err)
	} else {
		resp.Body.Close()
	}

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/audit?action=user.create", session, csrf, nil))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	defer resp.Body.Close()
	var page dto.ListAuditResponse
	if decErr := json.NewDecoder(resp.Body).Decode(&page); decErr != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(page.Items) != 1 {
		t.Errorf("filter by user.create returned %d, want 1", len(page.Items))
	}
	for _, item := range page.Items {
		if item.Action != audit.ActionUserCreate {
			t.Errorf("non-matching action present: %q", item.Action)
		}
	}
}

func TestListAudit_RejectsTooWideDateRange(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	from := time.Now().UTC().Add(-200 * 24 * time.Hour).Format(time.RFC3339)
	to := time.Now().UTC().Format(time.RFC3339)
	url := srv.URL + "/api/v1/audit?from=" + from + "&to=" + to
	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, url, session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 for >90-day range", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeValidationFailed)
}

// --- System / Mender test probe -------------------------------------------

const samplePATEnterprise = "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0." +
	// {"mender.plan":"enterprise","mender.tenant":"000000000000000000000000","sub":"ae23",
	//  "iss":"hosted.mender.io","exp":9999999999,"iat":1,
	//  "mender.addons":[{"name":"troubleshoot","enabled":true}]}
	"eyJtZW5kZXIucGxhbiI6ImVudGVycHJpc2UiLCJtZW5kZXIudGVuYW50IjoiMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwIiwic3ViIjoiYWUyMyIsImlzcyI6Imhvc3RlZC5tZW5kZXIuaW8iLCJleHAiOjk5OTk5OTk5OTksImlhdCI6MSwibWVuZGVyLmFkZG9ucyI6W3sibmFtZSI6InRyb3VibGVzaG9vdCIsImVuYWJsZWQiOnRydWV9XX0." +
	"sig"

func TestSystemMenderTest_PlatformAdminOnly(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "enduser-system@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "enduser-system@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost,
		srv.URL+"/api/v1/system/mender/test", session, csrf,
		dto.TestMenderRequest{ServerURL: "https://hosted.mender.io", PAT: samplePATEnterprise}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestSystemMenderTest_HappyPath(t *testing.T) {
	prober := &fakeProber{
		user: mender.UserMe{
			ID:       "00000000-0000-0000-0000-000000000000",
			Email:    "josef@example.com",
			TenantID: "000000000000000000000000",
		},
	}
	srv, repo, _, _ := testServerWithProber(t, prober)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost,
		srv.URL+"/api/v1/system/mender/test", session, csrf,
		dto.TestMenderRequest{ServerURL: "https://hosted.mender.io", PAT: samplePATEnterprise}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	var body dto.TestMenderResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !body.Reachable {
		t.Errorf("expected reachable")
	}
	if body.Identity == nil || body.Identity.Email != "josef@example.com" {
		t.Errorf("identity mismatch: %+v", body.Identity)
	}
	if body.Plan != "enterprise" {
		t.Errorf("plan = %q, want enterprise", body.Plan)
	}
	if body.TenantID != "000000000000000000000000" {
		t.Errorf("tenant id mismatch: %q", body.TenantID)
	}
	if len(body.Addons) != 1 || body.Addons[0] != "troubleshoot" {
		t.Errorf("addons = %v", body.Addons)
	}
	if len(body.Errors) != 0 {
		t.Errorf("expected no errors, got %v", body.Errors)
	}
}

func TestSystemMenderTest_BadPATFromMender(t *testing.T) {
	prober := &fakeProber{
		err: &mender.Error{Cat: mender.CategoryAuthInvalid, Status: 401, Method: "GET", Path: "/api/management/v1/useradm/users/me"},
	}
	srv, repo, _, _ := testServerWithProber(t, prober)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost,
		srv.URL+"/api/v1/system/mender/test", session, csrf,
		dto.TestMenderRequest{ServerURL: "https://hosted.mender.io", PAT: samplePATEnterprise}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d (probe failures still return 200 with errors[])", resp.StatusCode)
	}

	var body dto.TestMenderResponse
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body.Reachable {
		t.Error("expected reachable=false on 401")
	}
	if body.Identity != nil {
		t.Errorf("expected nil identity, got %+v", body.Identity)
	}
	if len(body.Errors) == 0 {
		t.Error("expected at least one error message")
	}
}

func TestPutMenderPAT_HappyPath(t *testing.T) {
	prober := &fakeProber{
		user: mender.UserMe{ID: "ae23", Email: "josef@example.com", TenantID: "tenant-1"},
	}
	srv, repo, auditFake, sysconfigFake, patFake, _ := testServerFull(t, prober)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	// PAT with jti=becee and exp=9999999999.
	patWithJTI := makeTestPAT(t, map[string]any{
		"jti":           "becee-test-jti",
		"mender.plan":   "enterprise",
		"mender.tenant": "tenant-1",
		"sub":           "ae23",
		"iss":           "hosted.mender.io",
		"exp":           9999999999,
		"iat":           1,
	})

	body := dto.PutMenderPATRequest{PAT: patWithJTI, ServerURL: "https://hosted.mender.io"}
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPut, srv.URL+"/api/v1/system/mender/pat", session, csrf, body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	var out dto.PutMenderPATResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.PATState != string(sysconfig.PATStateValid) {
		t.Errorf("pat_state = %q, want valid", out.PATState)
	}
	if out.PATExpiresAt.IsZero() {
		t.Error("expires_at zero")
	}
	if out.PATLastVerifiedAt.IsZero() {
		t.Error("last_verified_at zero")
	}

	// PAT was persisted.
	got, ok := patFake.Snapshot()
	if !ok {
		t.Fatal("PAT not persisted")
	}
	if got.PATID != "becee-test-jti" {
		t.Errorf("pat id mismatch: %q", got.PATID)
	}
	if got.Token != patWithJTI {
		t.Error("PAT token not persisted")
	}

	// system_config was updated.
	cfg := sysconfigFake.Snapshot()
	if cfg.MenderServerURL != "https://hosted.mender.io" {
		t.Errorf("server url = %q", cfg.MenderServerURL)
	}
	if cfg.MenderPATState != sysconfig.PATStateValid {
		t.Errorf("state = %q", cfg.MenderPATState)
	}

	// Audit event emitted.
	if _, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == "pat.configure" }); !ok {
		t.Error("expected pat.configure audit event")
	}
}

func TestPutMenderPAT_ProbeFailure_422(t *testing.T) {
	prober := &fakeProber{err: &mender.Error{Cat: mender.CategoryAuthInvalid, Status: 401, Method: "GET", Path: "/x"}}
	srv, repo, _, _, patFake, _ := testServerFull(t, prober)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodPut, srv.URL+"/api/v1/system/mender/pat", session, csrf,
		dto.PutMenderPATRequest{PAT: samplePATEnterprise, ServerURL: "https://hosted.mender.io"}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeUnprocessableEntity)

	// PAT must NOT have been persisted on probe failure.
	if _, ok := patFake.Snapshot(); ok {
		t.Error("PAT was persisted despite probe failure")
	}
}

func TestPutMenderPAT_RejectsPATWithoutJTI(t *testing.T) {
	prober := &fakeProber{user: mender.UserMe{ID: "x", Email: "x@y.co"}}
	srv, repo, _, _, _, _ := testServerFull(t, prober)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	patNoJTI := makeTestPAT(t, map[string]any{
		"mender.plan": "enterprise",
		"sub":         "ae23",
		"exp":         9999999999,
	})
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPut, srv.URL+"/api/v1/system/mender/pat", session, csrf,
		dto.PutMenderPATRequest{PAT: patNoJTI, ServerURL: "https://hosted.mender.io"}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422 for missing jti", resp.StatusCode)
	}
}

func TestPutMenderPAT_EnqueuesImmediateDeviceSync(t *testing.T) {
	prober := &fakeProber{
		user: mender.UserMe{ID: "ae23", Email: "josef@example.com", TenantID: "tenant-1"},
	}
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, prober)
	ins := installFakeInserter(srv)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")

	patWithJTI := makeTestPAT(t, map[string]any{
		"jti": "becee-test-jti",
		"sub": "ae23",
		"exp": 9999999999,
	})
	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodPut, httpSrv.URL+"/api/v1/system/mender/pat",
		session, csrf,
		dto.PutMenderPATRequest{PAT: patWithJTI, ServerURL: "https://hosted.mender.io"}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	// PAT persist now fires an immediate device_sync so the cache
	// populates without waiting up to one full sync interval.
	if got := ins.deviceSyncs; got != 1 {
		t.Errorf("device_sync enqueues = %d, want 1", got)
	}
}

func TestSyncDevicesNow_HappyPath(t *testing.T) {
	httpSrv, repo, _, scFake, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	ins := installFakeInserter(srv)
	// PAT must be valid for the manual sync to be allowed.
	cfg := scFake.Snapshot()
	cfg.MenderPATState = sysconfig.PATStateValid
	cfg.MenderServerURL = "https://hosted.mender.io"
	if err := scFake.Update(t.Context(), cfg); err != nil {
		t.Fatalf("seed sysconfig: %v", err)
	}
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/system/mender/sync-devices", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}
	if got := ins.deviceSyncs; got != 1 {
		t.Errorf("device_sync enqueues = %d, want 1", got)
	}
}

func TestSyncDevicesNow_RefusesUnconfiguredPAT(t *testing.T) {
	// Default sysconfig has pat_state=unconfigured.
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	ins := installFakeInserter(srv)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/system/mender/sync-devices", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
	if ins.deviceSyncs != 0 {
		t.Errorf("expected no enqueue when PAT is unconfigured, got %d", ins.deviceSyncs)
	}
}

func TestSyncDevicesNow_PlatformAdminOnly(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	seedUser(t, repo, "user@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, httpSrv, "user@example.com", "hunter2!")

	resp, err := httpSrv.Client().Do(authedRequest(t, http.MethodPost,
		httpSrv.URL+"/api/v1/system/mender/sync-devices", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestPutMenderPAT_RejectsHTTPInProduction(t *testing.T) {
	prober := &fakeProber{user: mender.UserMe{ID: "x", Email: "x@y.co"}}
	srv, repo, _, _, patFake, _, server := testServerWithDevices(t, prober)
	// Flip env to production after the test server is up; the
	// guard reads server.cfg.Env at request time, not at boot.
	server.cfg.Env = config.EnvProduction
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodPut, srv.URL+"/api/v1/system/mender/pat", session, csrf,
		dto.PutMenderPATRequest{PAT: samplePATEnterprise, ServerURL: "http://hosted.mender.io"}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeUnprocessableEntity)
	if _, ok := patFake.Snapshot(); ok {
		t.Error("PAT was persisted despite plaintext URL rejection")
	}
}

func TestTestMender_RejectsHTTPInProduction(t *testing.T) {
	prober := &fakeProber{user: mender.UserMe{ID: "x", Email: "x@y.co"}}
	srv, repo, _, _, _, _, server := testServerWithDevices(t, prober)
	server.cfg.Env = config.EnvProduction
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost, srv.URL+"/api/v1/system/mender/test", session, csrf,
		dto.TestMenderRequest{ServerURL: "http://hosted.mender.io", PAT: samplePATEnterprise}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeUnprocessableEntity)
}

func TestPutMenderPAT_PlatformAdminOnly(t *testing.T) {
	srv, repo, _, _, _, _ := testServerFull(t, &fakeProber{user: mender.UserMe{ID: "x", Email: "x@y.co"}})
	seedUser(t, repo, "enduser@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "enduser@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodPut, srv.URL+"/api/v1/system/mender/pat", session, csrf,
		dto.PutMenderPATRequest{PAT: samplePATEnterprise, ServerURL: "https://hosted.mender.io"}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

// makeTestPAT assembles a structurally-valid (unsigned) JWT used in PAT tests.
func makeTestPAT(t *testing.T, body map[string]any) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	bodyJSON, _ := json.Marshal(body)
	bodyEnc := base64.RawURLEncoding.EncodeToString(bodyJSON)
	return header + "." + bodyEnc + ".sig"
}

// --- Devices list ----------------------------------------------------------

func TestListDevices_PlatformAdminOnly(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "enduser-dev@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "enduser-dev@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/devices", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestListDevices_EmptyCache(t *testing.T) {
	srv, repo, _, _, _, _ := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/devices", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var page dto.ListDevicesResponse
	if decErr := json.NewDecoder(resp.Body).Decode(&page); decErr != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(page.Items) != 0 {
		t.Errorf("expected 0 devices in empty cache, got %d", len(page.Items))
	}
	if page.NextCursor != "" {
		t.Errorf("expected empty cursor, got %q", page.NextCursor)
	}
}

func TestListDevices_PopulatedAndFilters(t *testing.T) {
	srv, repo, _, _, _, deviceFake, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	now := time.Now().UTC().Truncate(time.Second)
	for i, spec := range []struct {
		status     device.Status
		deviceType string
		name       string
	}{
		{device.StatusAccepted, "raspberrypi4", "rpi-001"},
		{device.StatusAccepted, "raspberrypi5", "rpi-002"},
		{device.StatusPending, "raspberrypi4", "rpi-003"},
		{device.StatusRejected, "imx8mp", "imx-001"},
	} {
		d := device.Device{
			ID:                uuid.New(),
			Name:              spec.name,
			Status:            spec.status,
			DeviceType:        spec.deviceType,
			InstalledArtifact: "v1.0.0",
			LastInventorySync: now.Add(time.Duration(i) * time.Second),
			CreatedAt:         now.Add(time.Duration(i) * time.Second),
			UpdatedAt:         now.Add(time.Duration(i) * time.Second),
		}
		if err := deviceFake.Upsert(t.Context(), d); err != nil {
			t.Fatalf("upsert: %v", err)
		}
	}

	// Unfiltered: 4 devices.
	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/devices", session, csrf, nil))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var page dto.ListDevicesResponse
	if decErr := json.NewDecoder(resp.Body).Decode(&page); decErr != nil {
		t.Fatalf("decode: %v", decErr)
	}
	resp.Body.Close()
	if len(page.Items) != 4 {
		t.Errorf("unfiltered = %d, want 4", len(page.Items))
	}

	// Filter by status=accepted.
	resp, err = srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/devices?status=accepted", session, csrf, nil))
	if err != nil {
		t.Fatalf("list status: %v", err)
	}
	if decErr := json.NewDecoder(resp.Body).Decode(&page); decErr != nil {
		t.Fatalf("decode: %v", decErr)
	}
	resp.Body.Close()
	if got := len(page.Items); got != 2 {
		t.Errorf("status=accepted = %d, want 2", got)
	}

	// Filter by device_type.
	resp, err = srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/devices?device_type=raspberrypi4", session, csrf, nil))
	if err != nil {
		t.Fatalf("list device_type: %v", err)
	}
	if decErr := json.NewDecoder(resp.Body).Decode(&page); decErr != nil {
		t.Fatalf("decode: %v", decErr)
	}
	resp.Body.Close()
	if got := len(page.Items); got != 2 {
		t.Errorf("device_type=raspberrypi4 = %d, want 2", got)
	}

	// Search.
	resp, err = srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/devices?q=imx", session, csrf, nil))
	if err != nil {
		t.Fatalf("list q: %v", err)
	}
	if decErr := json.NewDecoder(resp.Body).Decode(&page); decErr != nil {
		t.Fatalf("decode: %v", decErr)
	}
	resp.Body.Close()
	if got := len(page.Items); got != 1 {
		t.Errorf("q=imx = %d, want 1", got)
	}
}

func TestListDevices_RejectsBadStatus(t *testing.T) {
	srv, repo, _, _, _, _ := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/devices?status=bogus", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeValidationFailed)
}

// --- System config GET / PATCH ---------------------------------------------

func TestGetSystemConfig_PlatformAdminOnly(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "enduser-cfg@example.com", "hunter2!", user.RoleRegular)
	session, csrf, _ := login(t, srv, "enduser-cfg@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/system/config", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestGetSystemConfig_DefaultsAndMasking(t *testing.T) {
	srv, repo, _, _, _, _ := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodGet, srv.URL+"/api/v1/system/config", session, csrf, nil))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.SystemConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if got.Mender.PATState != "unconfigured" {
		t.Errorf("default pat state = %q", got.Mender.PATState)
	}
	if got.Mender.WebhookConfigured {
		t.Errorf("expected webhook_configured = false on default")
	}
	if got.Branding.PrimaryColor != "#921267" {
		t.Errorf("default primary color = %q, want mender magenta", got.Branding.PrimaryColor)
	}
	if got.Branding.SecondaryColor != "#01869E" {
		t.Errorf("default secondary color = %q, want mender teal", got.Branding.SecondaryColor)
	}
	if got.Branding.ProductName != "Mender Control" {
		t.Errorf("default product = %q", got.Branding.ProductName)
	}
	if got.Operational.PollBaseIntervalSeconds != 30 {
		t.Errorf("default poll = %d", got.Operational.PollBaseIntervalSeconds)
	}
	// Response body should not mention PAT/webhook secret values.
	rawBody, _ := json.Marshal(got)
	for _, leaked := range []string{"webhook_secret", "encrypted_token", "pat_token"} {
		if bytes.Contains(rawBody, []byte(leaked)) {
			t.Errorf("masked field leaked in response: %s", leaked)
		}
	}
}

func TestPatchSystemConfig_BrandingAndOperational(t *testing.T) {
	srv, repo, auditFake, sysconfigFake, _, _ := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	color := "#1a2b3c"
	secondary := "#74c385"
	product := "Mendertron 9000"
	poll := 45
	body := dto.PatchSystemConfigRequest{
		Branding: &dto.PatchBranding{
			PrimaryColor:   &color,
			SecondaryColor: &secondary,
			ProductName:    &product,
		},
		Operational: &dto.PatchOperational{PollBaseIntervalSeconds: &poll},
	}
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPatch, srv.URL+"/api/v1/system/config", session, csrf, body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got dto.SystemConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Branding.PrimaryColor != color {
		t.Errorf("color = %q, want %q", got.Branding.PrimaryColor, color)
	}
	if got.Branding.SecondaryColor != secondary {
		t.Errorf("secondary = %q, want %q", got.Branding.SecondaryColor, secondary)
	}
	if got.Branding.ProductName != product {
		t.Errorf("product = %q, want %q", got.Branding.ProductName, product)
	}
	if got.Operational.PollBaseIntervalSeconds != poll {
		t.Errorf("poll = %d, want %d", got.Operational.PollBaseIntervalSeconds, poll)
	}
	if got.UpdatedBy == nil || got.UpdatedBy.ID != admin.ID {
		t.Errorf("expected updated_by to resolve to admin, got %+v", got.UpdatedBy)
	}

	stored := sysconfigFake.Snapshot()
	if stored.BrandingPrimaryColor != color {
		t.Errorf("color not persisted: %q", stored.BrandingPrimaryColor)
	}
	if stored.BrandingSecondaryColor != secondary {
		t.Errorf("secondary not persisted: %q", stored.BrandingSecondaryColor)
	}

	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == "system.config_change" })
	if !ok {
		t.Fatal("expected system.config_change audit event")
	}
	if changed, ok := e.Metadata["changed"].(map[string]any); !ok {
		t.Errorf("metadata.changed missing or wrong type: %T", e.Metadata["changed"])
	} else if changed["primary_color"] != color {
		t.Errorf("audit metadata mismatch: %+v", changed)
	}
}

func TestPatchSystemConfig_NoBodyFields_400(t *testing.T) {
	srv, repo, _, _, _, _ := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodPatch, srv.URL+"/api/v1/system/config", session, csrf,
		dto.PatchSystemConfigRequest{}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestPatchSystemConfig_RejectsBadColor(t *testing.T) {
	srv, repo, _, _, _, _ := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	bad := "not-a-color"
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPatch, srv.URL+"/api/v1/system/config", session, csrf,
		dto.PatchSystemConfigRequest{Branding: &dto.PatchBranding{PrimaryColor: &bad}}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestPatchSystemConfig_RejectsTooSmallInterval(t *testing.T) {
	srv, repo, _, _, _, _ := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	tiny := 1
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPatch, srv.URL+"/api/v1/system/config", session, csrf,
		dto.PatchSystemConfigRequest{Operational: &dto.PatchOperational{PollBaseIntervalSeconds: &tiny}}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

// Empty product_name is intentionally allowed so admins can clear
// the brand name and let the bundled Mender logo stand alone. Lock
// that contract in — a future PR retightening the validator to
// `min=1` would silently break the "logo-only" branding flow.
func TestPatchSystemConfig_AcceptsEmptyProductName(t *testing.T) {
	srv, repo, _, sysconfigFake, _, _ := testServerFull(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	empty := ""
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPatch, srv.URL+"/api/v1/system/config", session, csrf,
		dto.PatchSystemConfigRequest{Branding: &dto.PatchBranding{ProductName: &empty}}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.SystemConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Branding.ProductName != "" {
		t.Errorf("response product_name = %q, want empty string", got.Branding.ProductName)
	}
	stored := sysconfigFake.Snapshot()
	if stored.BrandingProductName != "" {
		t.Errorf("persisted product_name = %q, want empty string", stored.BrandingProductName)
	}
}

func TestSystemMenderTest_RequiresBody(t *testing.T) {
	srv, repo, _ := testServer(t)
	seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost,
		srv.URL+"/api/v1/system/mender/test", session, csrf,
		dto.TestMenderRequest{}))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
	expectErrorCode(t, resp, CodeUnprocessableEntity)
}

func TestAudit_UserCreateEmitsEvent(t *testing.T) {
	srv, repo, auditFake := testServer(t)
	admin := seedUser(t, repo, "admin@example.com", "hunter2!", user.RolePlatformAdmin)
	session, csrf, _ := login(t, srv, "admin@example.com", "hunter2!")

	body := dto.CreateUserRequest{
		Email:           "audit-new@example.com",
		DisplayName:     "Audit New",
		Role:            string(user.RoleRegular),
		InitialPassword: "auditnewpass1!",
	}
	resp, err := srv.Client().Do(authedRequest(t, http.MethodPost, srv.URL+"/api/v1/users", session, csrf, body))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	resp.Body.Close()

	e, ok := auditFake.Find(func(e audit.Event) bool { return e.Action == audit.ActionUserCreate })
	if !ok {
		t.Fatalf("expected user.create event; got %+v", auditFake.Snapshot())
	}
	if e.ActorID == nil || *e.ActorID != admin.ID {
		t.Errorf("actor id (admin) mismatch: %v", e.ActorID)
	}
	if e.ActorEmail != admin.Email {
		t.Errorf("actor email = %q", e.ActorEmail)
	}
	if e.Subject.Type != audit.SubjectUser {
		t.Errorf("subject type = %q", e.Subject.Type)
	}
	if got := e.Metadata["role"]; got != "regular" {
		t.Errorf("metadata.role = %v, want regular", got)
	}
}
