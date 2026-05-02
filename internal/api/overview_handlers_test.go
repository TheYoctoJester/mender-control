//go:build test || integration

package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/overview"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func TestAdminOverview_PlatformAdminOnly(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/admin/overview", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET overview: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestAdminOverview_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)

	// Seed the overview fake with a known snapshot. The handler
	// merges sysconfig (PAT health) on top, so the fake doesn't
	// need to fabricate that side.
	overviewFake, ok := srv.overview.(*overview.Fake)
	if !ok {
		t.Fatalf("expected *overview.Fake, got %T", srv.overview)
	}
	overviewFake.Set(overview.Snapshot{
		Devices: overview.DeviceCounts{
			Total: 12, Accepted: 7, Pending: 3, Rejected: 1, Preauthorized: 1,
		},
		Deployments: overview.DeploymentCounts{
			Total: 5, InProgress: 1, Finished: 3, Failed: 1,
		},
		Channels: overview.ChannelCounts{
			Channels: 2, VisibleChannels: 2, Listings: 4, SubscribedUsers: 3,
		},
	})

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/admin/overview", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET overview: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var got dto.AdminOverviewResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Devices.Total != 12 || got.Devices.Accepted != 7 {
		t.Errorf("device counts wrong: %+v", got.Devices)
	}
	if got.Deployments.Total != 5 || got.Deployments.ActiveInFlight != 1 {
		t.Errorf("deployment counts wrong: %+v", got.Deployments)
	}
	if got.Channels.Channels != 2 || got.Channels.SubscribedUsers != 3 {
		t.Errorf("channel counts wrong: %+v", got.Channels)
	}
	if got.Mender.PATState == "" {
		t.Errorf("mender.pat_state should be populated, got empty")
	}
	if got.GeneratedAt.IsZero() {
		t.Errorf("generated_at should be populated, got zero")
	}
}
