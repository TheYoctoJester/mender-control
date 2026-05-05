//go:build test || integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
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

// seedPublishedListing creates a listing in the channel
// fake so deployment tests can target it. It also subscribes
// optEndUser to a fresh visible channel containing this listing if
// non-nil; that satisfies the slice-8 end-user visibility check.
func seedPublishedListing(t *testing.T, srv *Server, name, release string, deviceTypes []string) channel.Listing {
	t.Helper()
	rel, err := srv.channels.CreateListing(context.Background(), channel.Listing{
		Name:              name,
		MenderReleaseName: release,
		DeviceTypes:       deviceTypes,
	})
	if err != nil {
		t.Fatalf("seed release: %v", err)
	}
	return rel
}

// subscribeToListingFor creates a default visible channel, adds the
// release as a member, and subscribes the user. Used by end-user
// happy-path tests.
func subscribeToListingFor(t *testing.T, srv *Server, releaseID, userID uuid.UUID) {
	t.Helper()
	cat, err := srv.channels.CreateChannel(context.Background(), channel.Channel{
		Name:    "test-channel-" + uuid.New().String(),
		Visible: true,
	})
	if err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	if err := srv.channels.AttachListing(context.Background(), cat.ID, releaseID, nil); err != nil {
		t.Fatalf("add membership: %v", err)
	}
	if err := srv.channels.AddSubscriber(context.Background(), cat.ID, userID, nil); err != nil {
		t.Fatalf("add subscriber: %v", err)
	}
}

// seedUnsubscribedRelease creates a release that NO end user is
// subscribed to (replaces the slice-6 "internal channel" semantics).
// Useful for the end-user 403 test.
func seedUnsubscribedRelease(t *testing.T, srv *Server, name, release string) channel.Listing {
	t.Helper()
	rel, err := srv.channels.CreateListing(context.Background(), channel.Listing{
		Name:              name,
		MenderReleaseName: release,
	})
	if err != nil {
		t.Fatalf("seed unsubscribed release: %v", err)
	}
	return rel
}

func TestCreateDeployment_AdminHappyPath(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	ins := installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	dev := seedFakeDevice(t, df, device.StatusAccepted)
	cat := seedPublishedListing(t, srv, "WidgetOS 1.0", "widgetos-1.0", []string{"tester"})

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "rollout-1",
		ReleaseID: cat.ID,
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
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	other := seedFakeDevice(t, df, device.StatusAccepted)
	cat := seedPublishedListing(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})
	// Subscribe alice so the visibility gate doesn't preempt the
	// ownership check this test is exercising.
	subscribeToListingFor(t, srv, cat.ID, alice.ID)

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "rollout-1",
		ReleaseID: cat.ID,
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
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	dev := seedFakeDevice(t, df, device.StatusAccepted)
	if _, err := srv.ownerships.Assign(t.Context(), dev.ID, alice.ID, admin.ID, ""); err != nil {
		t.Fatalf("assign: %v", err)
	}
	cat := seedPublishedListing(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})
	subscribeToListingFor(t, srv, cat.ID, alice.ID)

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "self-rollout",
		ReleaseID: cat.ID,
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

// TestCreateDeployment_EndUserBlockedWithoutSubscription pins the
// slice-8 visibility check: an end user with no channel subscription
// to a release gets 422 (release_id: not found) even if they own
// the targeted device. The 422 instead of 403 closes the existence-
// disclosure: a regular user can't tell a real-but-not-visible
// release id from a non-existent one.
func TestCreateDeployment_EndUserBlockedWithoutSubscription(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	dev := seedFakeDevice(t, df, device.StatusAccepted)
	if _, err := srv.ownerships.Assign(t.Context(), dev.ID, alice.ID, admin.ID, ""); err != nil {
		t.Fatalf("assign: %v", err)
	}
	cat := seedUnsubscribedRelease(t, srv, "Hidden Build", "widgetos-hidden")

	sess, csrf, _ := login(t, httpSrv, alice.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "rollout",
		ReleaseID: cat.ID,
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

func TestCreateDeployment_UnknownListing(t *testing.T) {
	httpSrv, repo, _, _, _, df, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	installFakeInserter(srv)
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	dev := seedFakeDevice(t, df, device.StatusAccepted)

	sess, csrf, _ := login(t, httpSrv, admin.Email, "pw-pwwwwwwww")
	req := dto.CreateDeploymentRequest{
		Name:           "rollout",
		ReleaseID: uuid.New(),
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
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	cat := seedPublishedListing(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "alice-rollout",
		InitiatedByUserID: alice.ID,
		ReleaseID:    cat.ID,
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
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	cat := seedPublishedListing(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "alice-rollout",
		InitiatedByUserID: alice.ID,
		ReleaseID:    cat.ID,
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
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	cat := seedPublishedListing(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "alice-rollout",
		InitiatedByUserID: alice.ID,
		ReleaseID:    cat.ID,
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
	admin := seedUser(t, repo, "admin@example.com", "pw-pwwwwwwww", user.RolePlatformAdmin)
	cat := seedPublishedListing(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "rollout",
		InitiatedByUserID: admin.ID,
		ReleaseID:    cat.ID,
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
	alice := seedUser(t, repo, "alice@example.com", "pw-pwwwwwwww", user.RoleRegular)
	bob := seedUser(t, repo, "bob@example.com", "pw-pwwwwwwww", user.RoleRegular)
	cat := seedPublishedListing(t, srv, "WidgetOS", "widgetos-1.0", []string{"tester"})

	dep := deployment.Deployment{
		Name:              "alice-rollout",
		InitiatedByUserID: alice.ID,
		ReleaseID:    cat.ID,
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
