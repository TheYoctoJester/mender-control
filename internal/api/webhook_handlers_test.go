//go:build test || integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
	"github.com/TheYoctoJester/mender-control/internal/worker"
)

// fakeInserter records every Insert call so tests can assert on
// the enqueue contract without booting River + Postgres.
type fakeInserter struct {
	mu           sync.Mutex
	enqueued     []worker.DeviceEventArgs
	chunks       []worker.MenderChunkCreateArgs
	aborts       []worker.DeploymentAbortArgs
	releaseSyncs int
	deviceSyncs  int
	err          error
}

func (f *fakeInserter) EnqueueDeviceEvent(_ context.Context, args worker.DeviceEventArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.enqueued = append(f.enqueued, args)
	return nil
}

func (f *fakeInserter) EnqueueChunkCreate(_ context.Context, args worker.MenderChunkCreateArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.chunks = append(f.chunks, args)
	return nil
}

func (f *fakeInserter) EnqueueDeploymentAbort(_ context.Context, args worker.DeploymentAbortArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.aborts = append(f.aborts, args)
	return nil
}

func (f *fakeInserter) EnqueueReleaseSync(_ context.Context, _ worker.ReleaseSyncArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.releaseSyncs++
	return nil
}

func (f *fakeInserter) EnqueueDeviceSync(_ context.Context, _ worker.DeviceSyncArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.deviceSyncs++
	return nil
}

func (f *fakeInserter) calls() []worker.DeviceEventArgs {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]worker.DeviceEventArgs, len(f.enqueued))
	copy(out, f.enqueued)
	return out
}

func newWebhookTestServer(t *testing.T) (*Server, *fakeInserter, *sysconfig.Fake, *audit.Fake) {
	t.Helper()
	_, _, auditFake, sysconfigFake, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	ins := &fakeInserter{}
	srv.workerInserter = ins
	return srv, ins, sysconfigFake, auditFake
}

func seedWebhookSecret(t *testing.T, sc *sysconfig.Fake, secret string) {
	t.Helper()
	cfg, _ := sc.Get(context.Background())
	cfg.WebhookSecret = secret
	if err := sc.Update(context.Background(), cfg); err != nil {
		t.Fatalf("seed webhook secret: %v", err)
	}
}

func newWebhookRequest(t *testing.T, body []byte, sig string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/webhooks/mender", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if sig != "" {
		req.Header.Set(mender.SignatureHeader, sig)
	}
	req.RemoteAddr = "10.0.0.1:54321"
	return req
}

func TestHandleMenderWebhook_RejectsWhenNoSecretConfigured(t *testing.T) {
	srv, ins, _, auditFake := newWebhookTestServer(t)

	body := []byte(`{"id":"e1","type":"device-status-changed","data":{"id":"d1","status":"accepted"}}`)
	req := newWebhookRequest(t, body, "deadbeef")
	rec := httptest.NewRecorder()
	srv.handleMenderWebhook(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if got := ins.calls(); len(got) != 0 {
		t.Errorf("expected no enqueue, got %d", len(got))
	}
	requireAuditAction(t, auditFake, "device.event_rejected")
}

func TestHandleMenderWebhook_RejectsBadSignature(t *testing.T) {
	srv, ins, sc, auditFake := newWebhookTestServer(t)
	seedWebhookSecret(t, sc, "the-real-secret")

	body := []byte(`{"id":"e1","type":"device-status-changed","data":{"id":"d1","status":"accepted"}}`)
	wrongSig := mender.SignWebhookBody([]byte("the-wrong-secret"), body)
	req := newWebhookRequest(t, body, wrongSig)
	rec := httptest.NewRecorder()
	srv.handleMenderWebhook(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if got := ins.calls(); len(got) != 0 {
		t.Errorf("expected no enqueue, got %d", len(got))
	}
	requireAuditAction(t, auditFake, "device.event_rejected")
}

func TestHandleMenderWebhook_RejectsMalformedJSON(t *testing.T) {
	srv, _, sc, auditFake := newWebhookTestServer(t)
	seedWebhookSecret(t, sc, "the-real-secret")

	body := []byte(`{not json`)
	sig := mender.SignWebhookBody([]byte("the-real-secret"), body)
	req := newWebhookRequest(t, body, sig)
	rec := httptest.NewRecorder()
	srv.handleMenderWebhook(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	requireAuditAction(t, auditFake, "device.event_rejected")
}

func TestHandleMenderWebhook_AcksUnknownEventType(t *testing.T) {
	srv, ins, sc, auditFake := newWebhookTestServer(t)
	seedWebhookSecret(t, sc, "the-real-secret")

	body := []byte(`{"id":"e1","type":"someday-future-event","data":{"id":"d1"}}`)
	sig := mender.SignWebhookBody([]byte("the-real-secret"), body)
	req := newWebhookRequest(t, body, sig)
	rec := httptest.NewRecorder()
	srv.handleMenderWebhook(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (ack so Mender doesn't retry forever)", rec.Code)
	}
	if got := ins.calls(); len(got) != 0 {
		t.Errorf("expected no enqueue for unknown type, got %d", len(got))
	}
	requireAuditAction(t, auditFake, "device.event_rejected")
}

func TestHandleMenderWebhook_EnqueuesStatusChanged(t *testing.T) {
	srv, ins, sc, auditFake := newWebhookTestServer(t)
	seedWebhookSecret(t, sc, "the-real-secret")
	deviceID := uuid.NewString()

	payload := map[string]any{
		"id":   "evt-1",
		"type": "device-status-changed",
		"time": time.Now().UTC().Format(time.RFC3339Nano),
		"data": map[string]any{"id": deviceID, "status": "accepted"},
	}
	body, _ := json.Marshal(payload)
	sig := mender.SignWebhookBody([]byte("the-real-secret"), body)
	req := newWebhookRequest(t, body, sig)
	rec := httptest.NewRecorder()
	srv.handleMenderWebhook(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	calls := ins.calls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 enqueue, got %d", len(calls))
	}
	got := calls[0]
	if got.DeviceID != deviceID || got.EventType != "device-status-changed" || got.EventID != "evt-1" {
		t.Errorf("enqueued args = %+v", got)
	}
	requireAuditAction(t, auditFake, "device.event_received")
}

func TestHandleMenderWebhook_EnqueuesInventoryChanged(t *testing.T) {
	srv, ins, sc, _ := newWebhookTestServer(t)
	seedWebhookSecret(t, sc, "the-real-secret")
	deviceID := uuid.NewString()

	payload := map[string]any{
		"id":   "evt-2",
		"type": "device-inventory-changed",
		"data": map[string]any{"device_id": deviceID, "tenant_id": "t1"},
	}
	body, _ := json.Marshal(payload)
	sig := mender.SignWebhookBody([]byte("the-real-secret"), body)
	req := newWebhookRequest(t, body, sig)
	rec := httptest.NewRecorder()
	srv.handleMenderWebhook(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	calls := ins.calls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 enqueue, got %d", len(calls))
	}
	if calls[0].DeviceID != deviceID || calls[0].EventType != "device-inventory-changed" {
		t.Errorf("enqueued args = %+v", calls[0])
	}
}

func TestHandleMenderWebhook_500WhenInserterErrs(t *testing.T) {
	srv, ins, sc, _ := newWebhookTestServer(t)
	seedWebhookSecret(t, sc, "the-real-secret")
	ins.err = stringError("database is down")

	deviceID := uuid.NewString()
	payload := map[string]any{
		"id":   "evt-3",
		"type": "device-status-changed",
		"data": map[string]any{"id": deviceID, "status": "accepted"},
	}
	body, _ := json.Marshal(payload)
	sig := mender.SignWebhookBody([]byte("the-real-secret"), body)
	req := newWebhookRequest(t, body, sig)
	rec := httptest.NewRecorder()
	srv.handleMenderWebhook(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

// requireAuditAction asserts that at least one audit event with the
// given action was recorded.
func requireAuditAction(t *testing.T, a *audit.Fake, action string) {
	t.Helper()
	for _, e := range a.Snapshot() {
		if e.Action == action {
			return
		}
	}
	t.Errorf("no audit event with action %q; events=%+v", action, a.Snapshot())
}
