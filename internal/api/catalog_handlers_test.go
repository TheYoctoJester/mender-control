//go:build test || integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/catalog"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func catalogFakeFromServer(t *testing.T, srv *Server) *catalog.Fake {
	t.Helper()
	f, ok := srv.catalog.(*catalog.Fake)
	if !ok {
		t.Fatalf("expected *catalog.Fake, got %T", srv.catalog)
	}
	return f
}

// seedReleaseInCache primes the release cache so the catalog Create
// handler's strict validation (slice 7.5) accepts the supplied
// mender_release_name.
func seedReleaseInCache(t *testing.T, srv *Server, name string) {
	t.Helper()
	repo, ok := srv.releases.(*release.Fake)
	if !ok {
		t.Fatalf("expected *release.Fake, got %T", srv.releases)
	}
	if _, err := repo.Upsert(t.Context(), release.Release{
		Name:         name,
		LastSyncedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed release %q: %v", name, err)
	}
}

func TestCreateCatalogEntry_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	seedReleaseInCache(t, srv, "widgetos-3.2.1")
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateCatalogEntryRequest{
		Name:              "WidgetOS 3.2.1",
		MenderReleaseName: "widgetos-3.2.1",
		Description:       "stable build",
		Channel:           "stable",
		Visible:           true,
		DeviceTypes:       []string{"raspberrypi4"},
		Publish:           true,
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
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var out dto.CatalogEntryResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.MenderReleaseName != "widgetos-3.2.1" || out.Channel != "stable" || !out.Visible {
		t.Errorf("response shape wrong: %+v", out)
	}
	if out.PublishedAt == nil || out.PublishedBy == nil {
		t.Errorf("publish=true should set published_at/_by; got %+v", out)
	}

	// And the fake actually stored it.
	if _, err := catalogFakeFromServer(t, srv).GetByReleaseName(context.Background(), "widgetos-3.2.1"); err != nil {
		t.Errorf("expected fake to have the new entry: %v", err)
	}
}

func TestCreateCatalogEntry_ConflictOnDuplicate(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	seedReleaseInCache(t, srv, "existing")
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	if _, err := catalogFakeFromServer(t, srv).Create(context.Background(), catalog.CatalogEntry{
		Name: "Existing", MenderReleaseName: "existing", Channel: catalog.ChannelStable,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	body, _ := json.Marshal(dto.CreateCatalogEntryRequest{
		Name: "New", MenderReleaseName: "existing", Channel: "stable",
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/catalog", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status = %d, want 409", resp.StatusCode)
	}
}

func TestUpdateCatalogEntry_PatchAndPublishToggle(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	created, err := catalogFakeFromServer(t, srv).Create(context.Background(), catalog.CatalogEntry{
		Name: "Initial", MenderReleaseName: "rel-1", Channel: catalog.ChannelStable,
		Visible: false, DeviceTypes: []string{"a"},
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	publish := true
	visible := true
	rename := "Renamed"
	body, _ := json.Marshal(dto.UpdateCatalogEntryRequest{
		Name:    &rename,
		Visible: &visible,
		Publish: &publish,
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch, httpSrv.URL+"/api/v1/catalog/"+created.ID.String(), bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out dto.CatalogEntryResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Name != "Renamed" || !out.Visible || out.PublishedAt == nil {
		t.Errorf("PATCH did not apply: %+v", out)
	}

	// Now unpublish.
	unpub := false
	body2, _ := json.Marshal(dto.UpdateCatalogEntryRequest{Publish: &unpub})
	r2, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch, httpSrv.URL+"/api/v1/catalog/"+created.ID.String(), bytes.NewReader(body2))
	r2.Header.Set("Content-Type", "application/json")
	r2.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r2.Header.Set("X-CSRF-Token", csrf)
	resp2, err2 := httpSrv.Client().Do(r2)
	if err2 != nil {
		t.Fatalf("Do (unpub): %v", err2)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("unpublish status = %d", resp2.StatusCode)
	}
	var out2 dto.CatalogEntryResponse
	if err := json.NewDecoder(resp2.Body).Decode(&out2); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out2.PublishedAt != nil || out2.PublishedBy != nil {
		t.Errorf("unpublish should clear published_at/_by; got %+v", out2)
	}
}

func TestDeleteCatalogEntry_204AndThen404(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	created, err := catalogFakeFromServer(t, srv).Create(context.Background(), catalog.CatalogEntry{
		Name: "Doomed", MenderReleaseName: "doomed", Channel: catalog.ChannelStable,
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	del := func() int {
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, httpSrv.URL+"/api/v1/catalog/"+created.ID.String(), nil)
		r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
		r.Header.Set("X-CSRF-Token", csrf)
		resp, _ := httpSrv.Client().Do(r)
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := del(); got != http.StatusNoContent {
		t.Errorf("first DELETE: status = %d, want 204", got)
	}
	if got := del(); got != http.StatusNotFound {
		t.Errorf("second DELETE: status = %d, want 404", got)
	}
}

func TestListMyCatalog_FiltersByOwnedDeviceTypes(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	_ = admin

	// Alice owns a device of type "pi". Wire the fake's device_type
	// lookup so the catalog fake's end-user query can resolve.
	pi := seedFakeDevice(t, df, device.StatusAccepted)
	pi.DeviceType = "pi"
	if err := df.Upsert(t.Context(), pi); err != nil {
		t.Fatalf("upsert pi: %v", err)
	}
	df.SetActiveOwner(pi.ID, alice.ID)
	catalogFakeFromServer(t, srv).SetOwnedTypesLookup(func(_ context.Context, owner uuid.UUID) []string {
		if owner == alice.ID {
			return []string{"pi"}
		}
		return nil
	})

	// Three catalog entries — only "pi-rel" is visible to alice.
	now := time.Now().UTC()
	by := admin.ID
	mustSeed := func(e catalog.CatalogEntry) {
		if _, err := catalogFakeFromServer(t, srv).Create(context.Background(), e); err != nil {
			t.Fatalf("seed %s: %v", e.MenderReleaseName, err)
		}
	}
	mustSeed(catalog.CatalogEntry{
		Name: "Pi", MenderReleaseName: "pi-rel", Channel: catalog.ChannelStable,
		Visible: true, DeviceTypes: []string{"pi"},
		PublishedAt: &now, PublishedBy: &by,
	})
	mustSeed(catalog.CatalogEntry{
		Name: "PiDraft", MenderReleaseName: "pi-draft", Channel: catalog.ChannelStable,
		Visible: true, DeviceTypes: []string{"pi"},
		// no PublishedAt/_by → draft
	})
	mustSeed(catalog.CatalogEntry{
		Name: "Other", MenderReleaseName: "other", Channel: catalog.ChannelStable,
		Visible: true, DeviceTypes: []string{"nuc"},
		PublishedAt: &now, PublishedBy: &by,
	})

	sess, _, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, httpSrv.URL+"/api/v1/me/catalog", nil)
	r.Header.Set("Cookie", "mc_session="+sess)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET /me/catalog: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var page dto.ListCatalogResponse
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].MenderReleaseName != "pi-rel" {
		t.Fatalf("alice should see exactly pi-rel; got %+v", page.Items)
	}
}
