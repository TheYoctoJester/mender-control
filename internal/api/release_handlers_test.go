//go:build test || integration

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func TestListMenderReleases_AdminHappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	releaseFake := srv.releases.(*release.Fake)
	if _, err := releaseFake.Upsert(t.Context(), release.Release{
		Name:          "widgetos-3.2.1",
		DeviceTypes:   []string{"raspberrypi4"},
		ArtifactCount: 1,
		LastSyncedAt:  time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/mender-releases", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET /mender-releases: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out dto.ListMenderReleasesResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Items) != 1 || out.Items[0].Name != "widgetos-3.2.1" {
		t.Errorf("response wrong: %+v", out)
	}
}

func TestListMenderReleases_EndUserForbidden(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")

	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/mender-releases", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestSyncMenderReleases_EnqueuesJob(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	ins := installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	r := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/mender-releases/sync", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST sync: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Errorf("status = %d, want 202", resp.StatusCode)
	}
	var out dto.SyncMenderReleasesResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !out.Enqueued {
		t.Errorf("enqueued = false, want true")
	}
	if ins.releaseSyncs != 1 {
		t.Errorf("inserter releaseSyncs = %d, want 1", ins.releaseSyncs)
	}
}

func TestCreateCatalogEntry_RejectsUnknownReleaseName(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	// Note: NO seedReleaseInCache call here. The handler must 422.
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateCatalogEntryRequest{
		Name:              "Mystery",
		MenderReleaseName: "this-release-does-not-exist",
		Channel:           "stable",
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/catalog", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /catalog: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}
