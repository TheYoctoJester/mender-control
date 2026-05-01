package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/mender"
	"github.com/TheYoctoJester/mender-control/internal/worker"
)

// webhookMaxBody caps the body the handler will read from a single
// inbound webhook delivery. Mender's events are small (well under 4KB
// in observed deliveries); 64KB is a generous ceiling that still
// makes a slow-loris attack expensive.
const webhookMaxBody = 64 * 1024

// menderWebhookEnvelope mirrors the shape Mender Server sends. Both
// device-status-changed and device-inventory-changed embed the device
// id in `data`, but under different field names (id vs. device_id).
// We accept either.
type menderWebhookEnvelope struct {
	ID   string                 `json:"id"`
	Type string                 `json:"type"`
	Time string                 `json:"time"`
	Data menderWebhookEventData `json:"data"`
}

type menderWebhookEventData struct {
	ID       string `json:"id"`
	DeviceID string `json:"device_id"`
}

func (e *menderWebhookEnvelope) deviceID() string {
	if e.Data.DeviceID != "" {
		return e.Data.DeviceID
	}
	return e.Data.ID
}

// POST /api/v1/webhooks/mender (public, signature-authenticated)
//
// Mender Server is the caller; Mender Control is the receiver. The
// handler verifies the HMAC-SHA256 signature in X-Men-Signature
// against the persisted webhook secret, parses the envelope, and
// enqueues a per-device worker job. It does NOT itself talk to Mender
// Server; only the worker does (per 02-architecture.md §2.2).
//
// Slice 4.4. See docs/planning/03-mender-server-integration.md §7.
func (s *Server) handleMenderWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, webhookMaxBody+1))
	if err != nil {
		s.logger.WarnContext(r.Context(), "webhook body read failed", "error", err)
		http.Error(w, "", http.StatusBadRequest)
		return
	}
	if int64(len(body)) > webhookMaxBody {
		s.logger.WarnContext(r.Context(), "webhook body exceeded limit", "limit", webhookMaxBody)
		http.Error(w, "", http.StatusRequestEntityTooLarge)
		return
	}

	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		s.logger.ErrorContext(r.Context(), "webhook: loading system_config", "error", err)
		http.Error(w, "", http.StatusInternalServerError)
		return
	}

	gotSig := r.Header.Get(mender.SignatureHeader)

	if cfg.WebhookSecret == "" {
		// Webhook not configured. Reject with 401 — no detail in the
		// body — and emit a warning audit event so the admin sees
		// that something is calling the endpoint.
		s.logger.WarnContext(r.Context(), "webhook rejected: no secret configured")
		s.recordWebhookRejected(r, "", "not_configured")
		http.Error(w, "", http.StatusUnauthorized)
		return
	}

	if err := mender.VerifyWebhookSignature([]byte(cfg.WebhookSecret), body, gotSig); err != nil {
		s.logger.WarnContext(r.Context(), "webhook rejected: signature mismatch")
		s.recordWebhookRejected(r, "", "bad_signature")
		http.Error(w, "", http.StatusUnauthorized)
		return
	}

	var ev menderWebhookEnvelope
	if err := json.Unmarshal(body, &ev); err != nil {
		s.logger.WarnContext(r.Context(), "webhook rejected: malformed json", "error", err)
		s.recordWebhookRejected(r, "", "malformed_json")
		http.Error(w, "", http.StatusBadRequest)
		return
	}

	deviceID := ev.deviceID()
	if deviceID == "" || ev.Type == "" {
		// Acknowledge with 200 so Mender doesn't retry indefinitely;
		// log + audit so the admin can spot misconfiguration.
		s.logger.WarnContext(r.Context(), "webhook ignored: missing device_id or type",
			"event_id", ev.ID, "type", ev.Type)
		s.recordWebhookRejected(r, ev.ID, "unprocessable_event")
		w.WriteHeader(http.StatusOK)
		return
	}

	switch ev.Type {
	case "device-status-changed", "device-inventory-changed":
		// supported
	default:
		// Acknowledge unknown types so Mender drops the redelivery
		// loop, but record so the admin notices new event types we
		// haven't taught the receiver about.
		s.logger.WarnContext(r.Context(), "webhook: unknown event type",
			"event_id", ev.ID, "type", ev.Type, "device_id", deviceID)
		s.recordWebhookRejected(r, ev.ID, "unknown_event_type")
		w.WriteHeader(http.StatusOK)
		return
	}

	if s.workerInserter == nil {
		s.logger.ErrorContext(r.Context(), "webhook: no worker inserter wired; dropping event",
			"event_id", ev.ID, "type", ev.Type, "device_id", deviceID)
		http.Error(w, "", http.StatusServiceUnavailable)
		return
	}

	if err := s.workerInserter.EnqueueDeviceEvent(r.Context(), worker.DeviceEventArgs{
		EventID:   ev.ID,
		DeviceID:  deviceID,
		EventType: ev.Type,
	}); err != nil {
		s.logger.ErrorContext(r.Context(), "webhook: enqueue failed",
			"error", err, "event_id", ev.ID, "device_id", deviceID)
		http.Error(w, "", http.StatusInternalServerError)
		return
	}

	s.recordWebhookReceived(r, ev.ID, ev.Type, deviceID)
	w.WriteHeader(http.StatusOK)
}

func (s *Server) recordWebhookReceived(r *http.Request, eventID, eventType, deviceID string) {
	if s.auditSvc == nil {
		return
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		Action:   "device.event_received",
		Subject:  audit.Subject{Type: audit.SubjectDevice, ID: deviceID},
		Severity: audit.SeverityInfo,
		Metadata: map[string]any{
			"event_id":   eventID,
			"event_type": eventType,
		},
	})
}

func (s *Server) recordWebhookRejected(r *http.Request, eventID, reason string) {
	if s.auditSvc == nil {
		return
	}
	subject := audit.Subject{Type: audit.SubjectSystem, ID: "webhook"}
	s.auditSvc.Record(r.Context(), audit.Input{
		Action:   "device.event_rejected",
		Subject:  subject,
		Severity: audit.SeverityWarning,
		Metadata: map[string]any{
			"event_id":    eventID,
			"reason":      reason,
			"remote_addr": clientAddr(r),
		},
	})
}

// clientAddr returns r.RemoteAddr without the port. Used in audit
// metadata; not load-bearing.
func clientAddr(r *http.Request) string {
	addr := r.RemoteAddr
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			return addr[:i]
		}
	}
	return addr
}

