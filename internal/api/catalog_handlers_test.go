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

// seedReleaseInCache primes the Mender-releases cache (slice 7.5)
// so the slice-8 release Create handler's strict validation accepts
// the supplied name.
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

func TestCreateCatalogRelease_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	seedReleaseInCache(t, srv, "widgetos-3.2.1")
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateCatalogReleaseRequest{
		Name:              "WidgetOS 3.2.1",
		MenderReleaseName: "widgetos-3.2.1",
		Description:       "stable build",
		DeviceTypes:       []string{"raspberrypi4"},
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/catalog-releases", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /catalog-releases: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	var out dto.CatalogReleaseResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.MenderReleaseName != "widgetos-3.2.1" {
		t.Errorf("response shape wrong: %+v", out)
	}

	if _, err := catalogFakeFromServer(t, srv).GetReleaseByName(context.Background(), "widgetos-3.2.1"); err != nil {
		t.Errorf("expected fake to have the new release: %v", err)
	}
}

func TestCreateCatalogRelease_RejectsUnknownReleaseName(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateCatalogReleaseRequest{
		Name:              "Mystery",
		MenderReleaseName: "this-release-does-not-exist",
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/catalog-releases", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

func TestCreateCatalog_HappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, _, _ := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	body, _ := json.Marshal(dto.CreateCatalogRequest{
		Name:        "Industrial",
		Description: "Releases for industrial sensors.",
		Visible:     true,
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, httpSrv.URL+"/api/v1/catalogs", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /catalogs: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
}

func TestCatalogMembership_AddRemove(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)

	cat, err := srv.catalog.CreateCatalog(t.Context(), catalog.Catalog{Name: "Industrial", Visible: true})
	if err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
	rel, err := srv.catalog.CreateRelease(t.Context(), catalog.Release{
		Name: "WidgetOS", MenderReleaseName: "widgetos-1",
	})
	if err != nil {
		t.Fatalf("seed release: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")

	addURL := httpSrv.URL + "/api/v1/catalogs/" + cat.ID.String() + "/members/" + rel.ID.String()
	addReq := authedRequest(t, http.MethodPost, addURL, sess, csrf, nil)
	resp, err := httpSrv.Client().Do(addReq)
	if err != nil {
		t.Fatalf("POST member: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("add status = %d, want 204", resp.StatusCode)
	}

	members, err := srv.catalog.ListMembers(t.Context(), cat.ID)
	if err != nil {
		t.Fatalf("ListMembers: %v", err)
	}
	if len(members) != 1 || members[0].ID != rel.ID {
		t.Errorf("expected the release to be a member, got %+v", members)
	}

	delReq := authedRequest(t, http.MethodDelete, addURL, sess, csrf, nil)
	resp2, err := httpSrv.Client().Do(delReq)
	if err != nil {
		t.Fatalf("DELETE member: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("remove status = %d, want 204", resp2.StatusCode)
	}
}

func TestCatalogSubscriber_AddRemove(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)

	cat, err := srv.catalog.CreateCatalog(t.Context(), catalog.Catalog{Name: "Industrial", Visible: true})
	if err != nil {
		t.Fatalf("seed catalog: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	url := httpSrv.URL + "/api/v1/catalogs/" + cat.ID.String() + "/subscribers/" + alice.ID.String()

	addReq := authedRequest(t, http.MethodPost, url, sess, csrf, nil)
	resp, err := httpSrv.Client().Do(addReq)
	if err != nil {
		t.Fatalf("POST subscriber: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}

	cats, err := srv.catalog.ListCatalogsForUser(t.Context(), alice.ID)
	if err != nil {
		t.Fatalf("ListCatalogsForUser: %v", err)
	}
	if len(cats) != 1 || cats[0].ID != cat.ID {
		t.Errorf("expected alice subscribed to the catalog, got %+v", cats)
	}

	delReq := authedRequest(t, http.MethodDelete, url, sess, csrf, nil)
	resp2, err := httpSrv.Client().Do(delReq)
	if err != nil {
		t.Fatalf("DELETE subscriber: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp2.StatusCode)
	}
}

// In v1 the Mender release name is immutable; PATCH on a release
// changes display metadata only.
func TestUpdateCatalogRelease_PatchAndImmutableReleaseName(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)

	created, err := srv.catalog.CreateRelease(t.Context(), catalog.Release{
		Name: "v1", MenderReleaseName: "rel-x", DeviceTypes: []string{"a"},
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	rename := "v1.1"
	body, _ := json.Marshal(dto.UpdateCatalogReleaseRequest{
		Name: &rename,
	})
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPatch, httpSrv.URL+"/api/v1/catalog-releases/"+created.ID.String(), bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", "mc_session="+sess+"; mc_csrf="+csrf)
	r.Header.Set("X-CSRF-Token", csrf)

	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("PATCH: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got dto.CatalogReleaseResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Name != "v1.1" {
		t.Errorf("name = %q, want v1.1", got.Name)
	}
	if got.MenderReleaseName != "rel-x" {
		t.Errorf("release name should be immutable, got %q", got.MenderReleaseName)
	}
}

// Sanity-check uuid stays referenced (avoids unused-import) when we
// remove tests later.
var _ = uuid.UUID{}
