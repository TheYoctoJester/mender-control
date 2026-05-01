//go:build test || integration

package worker

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

func newJob() *river.Job[DeviceSyncArgs] {
	return &river.Job[DeviceSyncArgs]{
		JobRow: &rivertype.JobRow{ID: 1, Kind: DeviceSyncArgs{}.Kind()},
	}
}

const inventoryListPath = "/api/management/v1/inventory/devices"

func newWorker(t *testing.T, srv *httptest.Server) (*DeviceSyncWorker, *sysconfig.Fake, *mender.FakePATSecretStore, *device.Fake) {
	t.Helper()
	sc := sysconfig.NewFake()
	pats := mender.NewFakePATSecretStore()
	devs := device.NewFake()

	w := &DeviceSyncWorker{
		SysConfig: sc,
		PATs:      pats,
		Devices:   devs,
		PerPage:   5,
		UserAgent: "mender-control-test",
		NewClient: testFactory(t, srv),
	}
	return w, sc, pats, devs
}

func testFactory(t *testing.T, srv *httptest.Server) MenderClientFactory {
	t.Helper()
	return func(_, pat string, _ *slog.Logger) (*mender.Client, error) {
		// Always point at the test server, ignoring the configured URL,
		// so tests can use whatever server URL they like in system_config.
		return mender.NewClient(mender.Config{
			ServerURL:  srv.URL,
			PAT:        pat,
			UserAgent:  "mender-control-test",
			MaxRetries: 1,
			HTTPClient: srv.Client(),
		})
	}
}

func TestDeviceSyncWorker_PATUnconfigured(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("did not expect any HTTP call, got %s %s", r.Method, r.URL.Path)
	}))
	t.Cleanup(srv.Close)

	w, sc, _, devs := newWorker(t, srv)
	if got := sc.Snapshot().MenderPATState; got != sysconfig.PATStateUnconfigured {
		t.Fatalf("precondition: PATState = %q, want unconfigured", got)
	}

	if err := w.Work(t.Context(), newJob()); err != nil {
		t.Fatalf("Work: %v", err)
	}
	if pageHasDevices(t, devs) {
		t.Errorf("expected no devices to be upserted")
	}
}

func TestDeviceSyncWorker_PATInvalidIsSkipped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("did not expect any HTTP call, got %s %s", r.Method, r.URL.Path)
	}))
	t.Cleanup(srv.Close)

	w, sc, _, devs := newWorker(t, srv)
	cfg, _ := sc.Get(context.Background())
	cfg.MenderServerURL = srv.URL
	cfg.MenderPATState = sysconfig.PATStateInvalid
	if err := sc.Update(context.Background(), cfg); err != nil {
		t.Fatalf("seed sysconfig: %v", err)
	}

	if err := w.Work(t.Context(), newJob()); err != nil {
		t.Fatalf("Work: %v", err)
	}
	if pageHasDevices(t, devs) {
		t.Errorf("expected no devices to be upserted")
	}
}

func TestDeviceSyncWorker_PATSecretMissingIsSkipped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("did not expect any HTTP call, got %s %s", r.Method, r.URL.Path)
	}))
	t.Cleanup(srv.Close)

	w, sc, _, devs := newWorker(t, srv)
	cfg, _ := sc.Get(context.Background())
	cfg.MenderServerURL = srv.URL
	cfg.MenderPATState = sysconfig.PATStateValid
	if err := sc.Update(context.Background(), cfg); err != nil {
		t.Fatalf("seed sysconfig: %v", err)
	}
	// PATSecretStore is empty (Get returns ErrPATSecretNotFound).

	if err := w.Work(t.Context(), newJob()); err != nil {
		t.Fatalf("Work: %v", err)
	}
	if pageHasDevices(t, devs) {
		t.Errorf("expected no devices to be upserted")
	}
}

func TestDeviceSyncWorker_AuthErrorFlipsStateInvalid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != inventoryListPath {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)

	w, sc, pats, devs := newWorker(t, srv)
	seedValidPAT(t, sc, pats, srv.URL)

	if err := w.Work(t.Context(), newJob()); err != nil {
		t.Fatalf("Work returned error (expected nil after marking invalid): %v", err)
	}
	if got := sc.Snapshot().MenderPATState; got != sysconfig.PATStateInvalid {
		t.Errorf("PATState = %q, want %q", got, sysconfig.PATStateInvalid)
	}
	if pageHasDevices(t, devs) {
		t.Errorf("expected no devices to be upserted on auth failure")
	}
}

func TestDeviceSyncWorker_TransientErrorReturned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != inventoryListPath {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	w, sc, pats, _ := newWorker(t, srv)
	seedValidPAT(t, sc, pats, srv.URL)

	err := w.Work(t.Context(), newJob())
	if err == nil {
		t.Fatalf("expected non-auth error to bubble up so River retries")
	}
	if got := sc.Snapshot().MenderPATState; got != sysconfig.PATStateValid {
		t.Errorf("PATState changed to %q on transient error; should remain valid", got)
	}
}

func TestDeviceSyncWorker_SuccessUpsertsAndUpdatesVerifiedAt(t *testing.T) {
	deviceID := uuid.MustParse("7ec4e5e2-c105-4f72-92b3-483e67173e98")
	body := `[
		{
			"id": "` + deviceID.String() + `",
			"updated_ts": "2026-04-29T10:20:57Z",
			"attributes": [
				{"scope": "identity",  "name": "status",        "value": "accepted"},
				{"scope": "inventory", "name": "device_type",   "value": "raspberrypi4"},
				{"scope": "inventory", "name": "artifact_name", "value": "edgelock-v2.2"}
			]
		}
	]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != inventoryListPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	w, sc, pats, devs := newWorker(t, srv)
	seedValidPAT(t, sc, pats, srv.URL)

	if err := w.Work(t.Context(), newJob()); err != nil {
		t.Fatalf("Work: %v", err)
	}

	d, err := devs.Get(t.Context(), deviceID)
	if err != nil {
		t.Fatalf("device not in cache: %v", err)
	}
	if d.Status != device.StatusAccepted {
		t.Errorf("device status = %q, want accepted", d.Status)
	}

	snap := sc.Snapshot()
	if snap.MenderPATLastVerifiedAt == nil {
		t.Errorf("expected last_verified_at to be set after successful sync")
	}
	if snap.MenderPATState != sysconfig.PATStateValid {
		t.Errorf("PATState = %q, want valid", snap.MenderPATState)
	}
}

// helpers

func seedValidPAT(t *testing.T, sc *sysconfig.Fake, pats *mender.FakePATSecretStore, serverURL string) {
	t.Helper()
	cfg, _ := sc.Get(context.Background())
	cfg.MenderServerURL = serverURL
	cfg.MenderPATState = sysconfig.PATStateValid
	if err := sc.Update(context.Background(), cfg); err != nil {
		t.Fatalf("seed sysconfig: %v", err)
	}
	if err := pats.Save(context.Background(), mender.PATSecret{
		Token: "dummy-pat",
		PATID: "abcd1234",
	}); err != nil {
		t.Fatalf("seed pat: %v", err)
	}
}

func pageHasDevices(t *testing.T, repo *device.Fake) bool {
	t.Helper()
	page, err := repo.List(t.Context(), device.ListFilter{})
	if err != nil {
		t.Fatalf("list devices: %v", err)
	}
	return len(page.Items) > 0
}
