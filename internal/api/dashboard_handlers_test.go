//go:build test || integration

package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	domoverview "github.com/TheYoctoJester/mender-control/internal/domain/overview"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// overviewFakeFromServer pulls the overview.Fake out of the test
// server so individual tests can seed the per-org / per-owner
// snapshots the dashboard handlers will assemble.
func overviewFakeFromServer(t *testing.T, srv *Server) *domoverview.Fake {
	t.Helper()
	f, ok := srv.overview.(*domoverview.Fake)
	if !ok {
		t.Fatalf("expected *overview.Fake, got %T", srv.overview)
	}
	return f
}

func getJSON[T any](t *testing.T, httpSrv string, path, session, csrf string) T {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, httpSrv+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.AddCookie(&http.Cookie{Name: "mc_session", Value: session})
	req.AddCookie(&http.Cookie{Name: "mc_csrf", Value: csrf})
	req.Header.Set("X-CSRF-Token", csrf)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", path, resp.StatusCode)
	}
	var out T
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func TestOrgOverview_AggregatesAcrossAdminOrgs(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "hunter2!", user.RoleRegular)
	a := seedOrg(t, srv, "Acme")
	b := seedOrg(t, srv, "Beta")
	addOrgMember(t, srv, a.ID, admin.ID, organization.RoleAdmin)
	addOrgMember(t, srv, b.ID, admin.ID, organization.RoleAdmin)

	overviewFakeFromServer(t, srv).SetForOrg(a.ID, domoverview.OrgSnapshot{
		Devices: domoverview.DeviceCounts{Total: 4, Accepted: 3, Pending: 1},
		DeviceTypes: []domoverview.TypeCount{
			{DeviceType: "raspberrypi4", Count: 3},
			{DeviceType: "nuc", Count: 1},
		},
	})
	overviewFakeFromServer(t, srv).SetForOrg(b.ID, domoverview.OrgSnapshot{
		Devices: domoverview.DeviceCounts{Total: 2, Accepted: 2},
		DeviceTypes: []domoverview.TypeCount{
			{DeviceType: "raspberrypi4", Count: 1},
			{DeviceType: "esp32", Count: 1},
		},
	})

	session, csrf, _ := login(t, httpSrv, "admin@example.com", "hunter2!")
	got := getJSON[dto.OrgOverviewResponse](t, httpSrv.URL, "/api/v1/org-overview", session, csrf)

	if got.AdminOrgCount != 2 {
		t.Errorf("AdminOrgCount = %d, want 2", got.AdminOrgCount)
	}
	if got.Devices.Total != 6 || got.Devices.Accepted != 5 || got.Devices.Pending != 1 {
		t.Errorf("merged counts wrong: %+v", got.Devices)
	}
	byType := map[string]int{}
	for _, t := range got.DeviceTypes {
		byType[t.DeviceType] = t.Count
	}
	if byType["raspberrypi4"] != 4 || byType["nuc"] != 1 || byType["esp32"] != 1 {
		t.Errorf("device-type merge wrong: %v", byType)
	}
}

func TestOrgOverview_NoAdminScopeReturnsEmpty(t *testing.T) {
	httpSrv, repo, _ := testServer(t)
	seedUser(t, repo, "rando@example.com", "hunter2!", user.RoleRegular)

	session, csrf, _ := login(t, httpSrv, "rando@example.com", "hunter2!")
	got := getJSON[dto.OrgOverviewResponse](t, httpSrv.URL, "/api/v1/org-overview", session, csrf)

	if got.AdminOrgCount != 0 {
		t.Errorf("AdminOrgCount = %d, want 0", got.AdminOrgCount)
	}
	if got.Devices.Total != 0 {
		t.Errorf("Devices.Total = %d, want 0", got.Devices.Total)
	}
	if len(got.DeviceTypes) != 0 {
		t.Errorf("DeviceTypes = %v, want empty", got.DeviceTypes)
	}
}

func TestOrgOverview_PlatformAdminSeesEveryOrg(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "platform@example.com", "hunter2!", user.RolePlatformAdmin)
	a := seedOrg(t, srv, "Acme")
	b := seedOrg(t, srv, "Beta")

	overviewFakeFromServer(t, srv).SetForOrg(a.ID, domoverview.OrgSnapshot{
		Devices: domoverview.DeviceCounts{Total: 1, Accepted: 1},
	})
	overviewFakeFromServer(t, srv).SetForOrg(b.ID, domoverview.OrgSnapshot{
		Devices: domoverview.DeviceCounts{Total: 1, Accepted: 1},
	})

	session, csrf, _ := login(t, httpSrv, "platform@example.com", "hunter2!")
	got := getJSON[dto.OrgOverviewResponse](t, httpSrv.URL, "/api/v1/org-overview", session, csrf)

	// Platform admin's adminOrgIDsForCaller returns every org +
	// the seeded Default Org. So both seeded orgs + the default
	// = 3, but only Acme and Beta have seeded snapshots. The
	// default org's contribution is zero (the fake returns zero
	// for unset orgs), so the totals should still be 2.
	if got.AdminOrgCount < 2 {
		t.Errorf("AdminOrgCount = %d, want >= 2", got.AdminOrgCount)
	}
	if got.Devices.Total != 2 {
		t.Errorf("Devices.Total = %d, want 2", got.Devices.Total)
	}
}

func TestMyOverview_OwnerScopedCounts(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "hunter2!", user.RoleRegular)

	overviewFakeFromServer(t, srv).SetForOwner(alice.ID, domoverview.OwnerSnapshot{
		Devices: domoverview.DeviceCounts{Total: 3, Accepted: 2, Pending: 1},
	})

	session, csrf, _ := login(t, httpSrv, "alice@example.com", "hunter2!")
	got := getJSON[dto.MyOverviewResponse](t, httpSrv.URL, "/api/v1/me/overview", session, csrf)

	if got.Devices.Total != 3 || got.Devices.Accepted != 2 || got.Devices.Pending != 1 {
		t.Errorf("alice counts wrong: %+v", got.Devices)
	}
	if got.PendingClaimsCount != 0 {
		t.Errorf("PendingClaimsCount = %d, want 0", got.PendingClaimsCount)
	}
}

func TestMyOverview_UnknownUserGetsZero(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	seedUser(t, repo, "newcomer@example.com", "hunter2!", user.RoleRegular)
	_ = srv // not used but keeps the testServerWithDevices signature

	session, csrf, _ := login(t, httpSrv, "newcomer@example.com", "hunter2!")
	got := getJSON[dto.MyOverviewResponse](t, httpSrv.URL, "/api/v1/me/overview", session, csrf)

	if got.Devices.Total != 0 {
		t.Errorf("Devices.Total = %d, want 0", got.Devices.Total)
	}
}

func TestOrgOverview_RequiresAuth(t *testing.T) {
	httpSrv, _, _ := testServer(t)
	resp, err := http.Get(httpSrv.URL + "/api/v1/org-overview")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestMyOverview_RequiresAuth(t *testing.T) {
	httpSrv, _, _ := testServer(t)
	resp, err := http.Get(httpSrv.URL + "/api/v1/me/overview")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

// _ ensures uuid import isn't pruned when this file evolves.
var _ = uuid.Nil
