//go:build test || integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/catalog"
	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// installFakeInserter swaps the server's nil workerInserter for a
// recording fake so create/abort tests can assert on enqueues. Returns
// the fake.
func installFakeInserter(srv *Server) *fakeInserter {
	ins := &fakeInserter{}
	srv.workerInserter = ins
	return ins
}

func deploymentFakeFromServer(t *testing.T, srv *Server) *deployment.Fake {
	t.Helper()
	f, ok := srv.deployments.(*deployment.Fake)
	if !ok {
		t.Fatalf("expected *deployment.Fake, got %T", srv.deployments)
	}
	return f
}

func seedPublishedCatalogEntry(t *testing.T, srv *Server, name, release string, deviceTypes []string) catalog.CatalogEntry {
	t.Helper()
	now := time.Now().UTC()
	by := uuid.New()
	e := catalog.CatalogEntry{
		Name:              name,
		MenderReleaseName: release,
		Channel:           catalog.ChannelStable,
		Visible:           true,
		DeviceTypes:       deviceTypes,
		PublishedAt:       &now,
		PublishedBy:       &by,
	}
	created, err := srv.catalog.Create(context.Background(), e)
	if err != nil {
		t.Fatalf("seed catalog entry: %v", err)
	}
	return created
}

func seedInternalCatalogEntry(t *testing.T, srv *Server, name, release string) catalog.CatalogEntry {
	t.Helper()
	now := time.Now().UTC()
	by := uuid.New()
	e := catalog.CatalogEntry{
		Name:              name,
		MenderReleaseName: release,
		Channel:           catalog.ChannelInternal,
		Visible:           true,
		PublishedAt:       &now,
		PublishedBy:       &by,
	}
	created, err := srv.catalog.Create(context.Background(), e)
	if err != nil {
		t.Fatalf("seed internal catalog entry: %v", err)
	}
	return created
}

func TestCreateDeployment_AdminHappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	ins := installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	dev := seedFakeDevice(t, df, device.StatusAccepted)
	cat := seedPublishedCatalogEntry(t, srv, "WidgetOS 1.0", "widgetos-1.0", []string{"tester"})

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "rollout-1",
		CatalogEntryID: cat.ID,
		DeviceIDs:      []uuid.UUID{dev.ID},
	}
	r := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/deployments", sess, csrf, req)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /deployments: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}

	var out dto.DeploymentDetailResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Deployment.Name != "rollout-1" || out.Deployment.Status != "pending" {
		t.Errorf("response shape wrong: %+v", out.Deployment)
	}
	if len(out.Chunks) != 1 || out.Chunks[0].ChunkTotal != 1 {
		t.Errorf("expected 1 chunk, got %+v", out.Chunks)
	}
	if got := len(ins.chunks); got != 1 {
		t.Errorf("chunk-create enqueues = %d, want 1", got)
	}
}

func TestCreateDeployment_EndUserCannotTargetUnownedDevice(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	other := seedFakeDevice(t, df, device.StatusAccepted)
	cat := seedPublishedCatalogEntry(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "rollout-1",
		CatalogEntryID: cat.ID,
		DeviceIDs:      []uuid.UUID{other.ID},
	}
	r := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/deployments", sess, csrf, req)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /deployments: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestCreateDeployment_EndUserOwnsDevice(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	ins := installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	dev := seedFakeDevice(t, df, device.StatusAccepted)
	if _, err := srv.ownerships.Assign(t.Context(), dev.ID, alice.ID, admin.ID, ""); err != nil {
		t.Fatalf("assign: %v", err)
	}
	cat := seedPublishedCatalogEntry(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "self-rollout",
		CatalogEntryID: cat.ID,
		DeviceIDs:      []uuid.UUID{dev.ID},
	}
	r := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/deployments", sess, csrf, req)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /deployments: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if got := len(ins.chunks); got != 1 {
		t.Errorf("chunk-create enqueues = %d, want 1", got)
	}
}

func TestCreateDeployment_EndUserBlockedByInternalChannel(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	dev := seedFakeDevice(t, df, device.StatusAccepted)
	if _, err := srv.ownerships.Assign(t.Context(), dev.ID, alice.ID, admin.ID, ""); err != nil {
		t.Fatalf("assign: %v", err)
	}
	cat := seedInternalCatalogEntry(t, srv, "Internal Build", "widgetos-internal")

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "rollout",
		CatalogEntryID: cat.ID,
		DeviceIDs:      []uuid.UUID{dev.ID},
	}
	r := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/deployments", sess, csrf, req)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /deployments: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestCreateDeployment_UnknownCatalogEntry(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	dev := seedFakeDevice(t, df, device.StatusAccepted)

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "rollout",
		CatalogEntryID: uuid.New(),
		DeviceIDs:      []uuid.UUID{dev.ID},
	}
	r := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/deployments", sess, csrf, req)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST /deployments: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

func TestListMyDeployments_OnlyReturnsOwn(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	cat := seedPublishedCatalogEntry(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "alice-rollout",
		InitiatedByUserID: alice.ID,
		CatalogEntryID:    cat.ID,
		Status:            deployment.StatusPending,
		ChunkSize:         deployment.DefaultChunkSize,
	}
	if _, _, err := deploymentFakeFromServer(t, srv).Create(t.Context(), dep, nil); err != nil {
		t.Fatalf("seed deployment: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/me/deployments", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET /me/deployments: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out dto.ListDeploymentsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Items) != 0 {
		t.Errorf("bob saw %d items, want 0; got %+v", len(out.Items), out.Items)
	}
}

func TestGetDeployment_EndUserSeesOnlyOwn(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	cat := seedPublishedCatalogEntry(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "alice-rollout",
		InitiatedByUserID: alice.ID,
		CatalogEntryID:    cat.ID,
		Status:            deployment.StatusPending,
		ChunkSize:         deployment.DefaultChunkSize,
	}
	created, _, err := deploymentFakeFromServer(t, srv).Create(t.Context(), dep, nil)
	if err != nil {
		t.Fatalf("seed deployment: %v", err)
	}

	// bob is end_user but did not initiate → 404.
	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/deployments/"+created.ID.String(), sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET /deployments/{id}: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("bob status = %d, want 404", resp.StatusCode)
	}

	// alice initiated it → 200.
	sess, csrf, _ = login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	r = authedRequest(t, http.MethodGet, httpSrv.URL+"/api/v1/deployments/"+created.ID.String(), sess, csrf, nil)
	resp2, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("GET /deployments/{id} alice: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Errorf("alice status = %d, want 200", resp2.StatusCode)
	}
}

func TestAbortDeployment_AdminAbortsAny(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	ins := installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	cat := seedPublishedCatalogEntry(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "alice-rollout",
		InitiatedByUserID: alice.ID,
		CatalogEntryID:    cat.ID,
		Status:            deployment.StatusInProgress,
		ChunkSize:         deployment.DefaultChunkSize,
	}
	created, _, err := deploymentFakeFromServer(t, srv).Create(t.Context(), dep, nil)
	if err != nil {
		t.Fatalf("seed deployment: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/deployments/"+created.ID.String()+"/abort", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST abort: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.StatusCode)
	}
	if got := len(ins.aborts); got != 1 {
		t.Errorf("abort enqueues = %d, want 1", got)
	}
}

func TestAbortDeployment_TerminalReturns422(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RoleCustomerAdmin)
	cat := seedPublishedCatalogEntry(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "rollout",
		InitiatedByUserID: admin.ID,
		CatalogEntryID:    cat.ID,
		Status:            deployment.StatusFinished,
		ChunkSize:         deployment.DefaultChunkSize,
	}
	created, _, err := deploymentFakeFromServer(t, srv).Create(t.Context(), dep, nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/deployments/"+created.ID.String()+"/abort", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST abort: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
}

func TestAbortDeployment_EndUserCannotAbortOthers(t *testing.T) {
	httpSrv, repo, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleEndUser)
	cat := seedPublishedCatalogEntry(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "alice-rollout",
		InitiatedByUserID: alice.ID,
		CatalogEntryID:    cat.ID,
		Status:            deployment.StatusInProgress,
		ChunkSize:         deployment.DefaultChunkSize,
	}
	created, _, err := deploymentFakeFromServer(t, srv).Create(t.Context(), dep, nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	sess, csrf, _ := login(t, httpSrv, bob.Email, "pw-pwwwwwwww")
	r := authedRequest(t, http.MethodPost, httpSrv.URL+"/api/v1/deployments/"+created.ID.String()+"/abort", sess, csrf, nil)
	resp, err := httpSrv.Client().Do(r)
	if err != nil {
		t.Fatalf("POST abort: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}
