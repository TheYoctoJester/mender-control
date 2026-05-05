package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/config"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
	"github.com/TheYoctoJester/mender-control/internal/worker"
)

// requireSecureMenderURL refuses plaintext URLs in production. Dev
// and test deployments still allow http:// for local Mender stacks
// and recorded fixtures. Returns true when the request should
// proceed; the caller has already written the 422 response when
// false is returned.
func (s *Server) requireSecureMenderURL(w http.ResponseWriter, r *http.Request, serverURL string) bool {
	if s.cfg == nil || s.cfg.Env != config.EnvProduction {
		return true
	}
	if !strings.HasPrefix(strings.ToLower(serverURL), "https://") {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"server_url: must use https:// in production (the PAT is a bearer credential and would travel cleartext otherwise)")
		return false
	}
	return true
}

// MenderProber is the narrow contract handleTestMender needs from the
// integration layer. The production implementation constructs a
// mender.Client per call; tests inject a fake.
type MenderProber interface {
	Probe(ctx context.Context, serverURL, pat string) (mender.UserMe, error)
}

// LiveProber is the production MenderProber. It builds a fresh client per
// call so the URL+PAT supplied by the admin can be tested without affecting
// the persisted client used by the worker subsystem.
type LiveProber struct{}

func (LiveProber) Probe(ctx context.Context, serverURL, pat string) (mender.UserMe, error) {
	c, err := mender.NewClient(mender.Config{
		ServerURL:  serverURL,
		PAT:        pat,
		MaxRetries: 1, // bootstrap probe should fail fast, not retry forever
	})
	if err != nil {
		return mender.UserMe{}, err
	}
	return c.Probe(ctx)
}

// MenderArtifactClient is the narrow surface the artifact-download
// handlers need from the integration layer. It mirrors the
// MenderProber pattern (api → Mender, on-demand client) but uses the
// persisted PAT rather than an admin-supplied one. This is the second
// deliberate exception to the "only the worker talks to Mender Server"
// boundary; see docs/planning/02-architecture.md §2.2.
type MenderArtifactClient interface {
	// ListReleaseArtifacts returns the artifact summaries attached to
	// the named Mender release, in the order Mender returns them.
	ListReleaseArtifacts(ctx context.Context, releaseName string) ([]mender.ReleaseArtifactSummary, error)
	// GetArtifactDownload mints a short-lived signed URL pointing at
	// the artifact bytes. The caller hands it to the browser.
	GetArtifactDownload(ctx context.Context, artifactID string) (mender.ArtifactDownload, error)
}

// LiveArtifactClient is the production MenderArtifactClient. Each
// call constructs a fresh mender.Client backed by the currently
// persisted PAT — no long-lived state sits on the api side, so a
// PAT rotation in the worker is picked up on the next call.
type LiveArtifactClient struct {
	SysConfig sysconfig.Repository
	PATStore  mender.PATSecretStore
}

// errMenderNotConfigured is the api-side counterpart of
// mender.ErrPATSecretNotFound: returned by LiveArtifactClient when
// the PAT state is anything other than valid. Handlers translate it
// to a 422 with a "Mender bootstrap not configured" message.
var errMenderNotConfigured = errors.New("mender: PAT not configured")

func (c LiveArtifactClient) client(ctx context.Context) (*mender.Client, error) {
	cfg, err := c.SysConfig.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("system config: %w", err)
	}
	if cfg.MenderPATState != sysconfig.PATStateValid {
		return nil, errMenderNotConfigured
	}
	if cfg.MenderServerURL == "" {
		return nil, errMenderNotConfigured
	}
	pat, err := c.PATStore.Get(ctx)
	if err != nil {
		if errors.Is(err, mender.ErrPATSecretNotFound) {
			return nil, errMenderNotConfigured
		}
		return nil, fmt.Errorf("loading PAT: %w", err)
	}
	return mender.NewClient(mender.Config{
		ServerURL:  cfg.MenderServerURL,
		PAT:        pat.Token,
		MaxRetries: 1,
	})
}

func (c LiveArtifactClient) ListReleaseArtifacts(ctx context.Context, releaseName string) ([]mender.ReleaseArtifactSummary, error) {
	mc, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	return mc.ListReleaseArtifacts(ctx, releaseName)
}

func (c LiveArtifactClient) GetArtifactDownload(ctx context.Context, artifactID string) (mender.ArtifactDownload, error) {
	mc, err := c.client(ctx)
	if err != nil {
		return mender.ArtifactDownload{}, err
	}
	return mc.GetArtifactDownload(ctx, artifactID)
}

// POST /api/v1/system/mender/test (admin)
//
// Probe Mender Server reachability and PAT validity without persisting
// anything. If the request body supplies server_url and pat, those are
// tested; otherwise the persisted system_config + mender_pat_secret are
// used. (PAT-from-store path arrives in slice 3.4b alongside the secret
// table; until then the body is required.)
func (s *Server) handleTestMender(w http.ResponseWriter, r *http.Request) {
	var req dto.TestMenderRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	serverURL := req.ServerURL
	pat := req.PAT
	if serverURL == "" || pat == "" {
		// In slice 3.4b we'll read these from the secret store. For now,
		// require the admin to supply both.
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"server_url and pat are required until the persisted-PAT path lands in slice 3.4b")
		return
	}
	if !s.requireSecureMenderURL(w, r, serverURL) {
		return
	}

	resp := dto.TestMenderResponse{Errors: []string{}}

	if claims, err := mender.DecodePATClaims(pat); err == nil {
		resp.Plan = claims.Plan
		resp.TenantID = claims.Tenant
		resp.Addons = claims.Addons
	} else {
		resp.Errors = append(resp.Errors, "could not decode PAT JWT body: "+err.Error())
	}

	user, err := s.menderProber.Probe(r.Context(), serverURL, pat)
	if err != nil {
		resp.Errors = append(resp.Errors, classifyMenderProbeError(err))
		writeJSON(w, http.StatusOK, resp)
		return
	}

	resp.Reachable = true
	resp.Identity = &dto.TestMenderIdentity{ID: user.ID, Email: user.Email}
	if resp.TenantID == "" {
		resp.TenantID = user.TenantID
	}
	writeJSON(w, http.StatusOK, resp)
}

// PUT /api/v1/system/mender/pat (admin)
//
// Validates the supplied PAT (and optionally the server URL) against
// Mender Server, then persists the PAT encrypted at rest, updates
// system_config with the verified state and expiry, and emits a
// pat.configure audit event. Per docs/planning/05-api-spec.md §9.5,
// validation failures map to 422 unprocessable_entity.
func (s *Server) handlePutMenderPAT(w http.ResponseWriter, r *http.Request) {
	var req dto.PutMenderPATRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}

	// Resolve the URL to use: explicit override, or whatever's already in
	// system_config. The probe needs a URL.
	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	serverURL := req.ServerURL
	if serverURL == "" {
		serverURL = cfg.MenderServerURL
	}
	if serverURL == "" {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"server_url is required (no previous value to inherit)")
		return
	}
	if !s.requireSecureMenderURL(w, r, serverURL) {
		return
	}

	// 1. Probe Mender to verify URL+PAT.
	if _, probeErr := s.menderProber.Probe(r.Context(), serverURL, req.PAT); probeErr != nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"Mender Server probe failed: "+classifyMenderProbeError(probeErr))
		return
	}

	// 2. Decode the PAT JWT to extract the PAT id (jti) and the expiry.
	claims, err := mender.DecodePATClaims(req.PAT)
	if err != nil {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"PAT is not a parseable JWT: "+err.Error())
		return
	}
	if claims.JTI == "" {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"PAT JWT is missing the 'jti' claim required for revoke calls")
		return
	}

	now := time.Now().UTC()

	// 3. Persist the encrypted PAT.
	if err := s.menderPATs.Save(r.Context(), mender.PATSecret{
		Token:     req.PAT,
		PATID:     claims.JTI,
		CreatedAt: now,
	}); err != nil {
		WriteError(w, r, err)
		return
	}

	// 4. Update system_config with the verified state. If this fails after
	//    Save, the customer admin retries; the PAT is already stored, so
	//    re-running the bootstrap converges.
	cfg.MenderServerURL = serverURL
	cfg.MenderPATState = sysconfig.PATStateValid
	exp := claims.ExpiresAtTime()
	if !exp.IsZero() {
		expCopy := exp
		cfg.MenderPATExpiresAt = &expCopy
	}
	verified := now
	cfg.MenderPATLastVerifiedAt = &verified
	if u, ok := userFromContext(r.Context()); ok {
		id := u.ID
		cfg.UpdatedBy = &id
	}
	cfg.UpdatedAt = now
	if err := s.sysconfigRepo.Update(r.Context(), cfg); err != nil {
		WriteError(w, r, err)
		return
	}

	// 5. Audit.
	s.recordPATConfigure(r, claims)

	// 6. Kick off an immediate device sync so the cache populates
	// without waiting up to one full device_sync_interval. Best-
	// effort: a logged failure here doesn't fail the bootstrap
	// (the recurring schedule will catch up on its own cadence).
	if s.workerInserter != nil {
		if err := s.workerInserter.EnqueueDeviceSync(r.Context(), worker.DeviceSyncArgs{}); err != nil {
			s.logger.WarnContext(r.Context(), "PAT persisted but enqueueing immediate device sync failed",
				"error", err)
		}
	}

	writeJSON(w, http.StatusOK, dto.PutMenderPATResponse{
		PATState:          string(sysconfig.PATStateValid),
		PATExpiresAt:      exp,
		PATLastVerifiedAt: now,
	})
}

// POST /api/v1/system/mender/sync-devices (admin)
//
// Manually enqueues a one-off device_sync job. Used by the
// "Sync now" button on the Devices page so an admin doesn't have
// to wait for the recurring schedule when they expect a fresh
// pull from Mender.
func (s *Server) handleSyncDevicesNow(w http.ResponseWriter, r *http.Request) {
	if s.workerInserter == nil {
		WriteSimpleError(w, r, http.StatusServiceUnavailable, CodeInternalError,
			"worker queue is not configured")
		return
	}
	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if cfg.MenderPATState != sysconfig.PATStateValid {
		WriteSimpleError(w, r, http.StatusUnprocessableEntity, CodeUnprocessableEntity,
			"Mender bootstrap not configured; persist a PAT on the System config page first")
		return
	}
	if err := s.workerInserter.EnqueueDeviceSync(r.Context(), worker.DeviceSyncArgs{}); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"enqueued": true})
}

func (s *Server) recordPATConfigure(r *http.Request, claims mender.PATClaims) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{
		"plan":       claims.Plan,
		"tenant":     claims.Tenant,
		"expires_at": claims.ExpiresAtTime().Format(time.RFC3339),
		"addons":     claims.Addons,
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     "pat.configure",
		Subject:    audit.Subject{Type: audit.SubjectPAT, ID: claims.JTI},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(md, impMD),
	})
}

// GET /api/v1/system/config (admin)
//
// Per docs/planning/05-api-spec.md §9.1: returns the masked configuration.
// The PAT and webhook secret are never serialized; only metadata (state,
// expiry, last-verified, webhook_configured boolean) leaks.
func (s *Server) handleGetSystemConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.systemConfigResponse(r, cfg))
}

// PATCH /api/v1/system/config (admin)
//
// Updates branding and operational fields; the PAT and webhook secret have
// their own dedicated endpoints. Emits a system.config_change audit event
// describing the changed sections.
func (s *Server) handlePatchSystemConfig(w http.ResponseWriter, r *http.Request) {
	var req dto.PatchSystemConfigRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if err := s.validator.Struct(req); err != nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed, err.Error())
		return
	}
	if req.Branding == nil && req.Operational == nil {
		WriteSimpleError(w, r, http.StatusBadRequest, CodeValidationFailed,
			"at least one of branding or operational must be supplied")
		return
	}

	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}

	changed := map[string]any{}
	if b := req.Branding; b != nil {
		if b.PrimaryColor != nil {
			changed["primary_color"] = *b.PrimaryColor
			cfg.BrandingPrimaryColor = *b.PrimaryColor
		}
		if b.SecondaryColor != nil {
			changed["secondary_color"] = *b.SecondaryColor
			cfg.BrandingSecondaryColor = *b.SecondaryColor
		}
		if b.LogoURL != nil {
			changed["logo_url"] = *b.LogoURL
			cfg.BrandingLogoURL = *b.LogoURL
		}
		if b.ProductName != nil {
			changed["product_name"] = *b.ProductName
			cfg.BrandingProductName = *b.ProductName
		}
	}
	if o := req.Operational; o != nil {
		if o.PollBaseIntervalSeconds != nil {
			changed["poll_base_interval_seconds"] = *o.PollBaseIntervalSeconds
			cfg.PollBaseIntervalSeconds = *o.PollBaseIntervalSeconds
		}
		if o.DeviceSyncIntervalSeconds != nil {
			changed["device_sync_interval_seconds"] = *o.DeviceSyncIntervalSeconds
			cfg.DeviceSyncIntervalSeconds = *o.DeviceSyncIntervalSeconds
		}
		if o.AuditRetentionDays != nil {
			changed["audit_retention_days"] = *o.AuditRetentionDays
			cfg.AuditRetentionDays = *o.AuditRetentionDays
		}
		if o.SessionDurationSeconds != nil {
			changed["session_duration_seconds"] = *o.SessionDurationSeconds
			cfg.SessionDurationSeconds = *o.SessionDurationSeconds
		}
	}

	if len(changed) == 0 {
		// All fields nil even though branding/operational was non-nil; treat
		// as a no-op. Return the current state without an audit entry.
		writeJSON(w, http.StatusOK, s.systemConfigResponse(r, cfg))
		return
	}

	now := time.Now().UTC()
	cfg.UpdatedAt = now
	if u, ok := userFromContext(r.Context()); ok {
		id := u.ID
		cfg.UpdatedBy = &id
	}
	if err := s.sysconfigRepo.Update(r.Context(), cfg); err != nil {
		WriteError(w, r, err)
		return
	}

	s.recordSystemConfigChange(r, changed)
	writeJSON(w, http.StatusOK, s.systemConfigResponse(r, cfg))
}

func (s *Server) systemConfigResponse(r *http.Request, cfg sysconfig.SystemConfig) dto.SystemConfigResponse {
	resp := dto.SystemConfigResponse{
		Mender: dto.SystemConfigMender{
			ServerURL:         cfg.MenderServerURL,
			PATState:          string(cfg.MenderPATState),
			PATExpiresAt:      cfg.MenderPATExpiresAt,
			PATLastVerifiedAt: cfg.MenderPATLastVerifiedAt,
			WebhookConfigured: cfg.WebhookSecret != "",
		},
		Branding: dto.SystemConfigBranding{
			PrimaryColor:   cfg.BrandingPrimaryColor,
			SecondaryColor: cfg.BrandingSecondaryColor,
			LogoURL:        cfg.BrandingLogoURL,
			ProductName:    cfg.BrandingProductName,
		},
		Operational: dto.SystemConfigOperational{
			PollBaseIntervalSeconds:   cfg.PollBaseIntervalSeconds,
			DeviceSyncIntervalSeconds: cfg.DeviceSyncIntervalSeconds,
			AuditRetentionDays:        cfg.AuditRetentionDays,
			SessionDurationSeconds:    cfg.SessionDurationSeconds,
		},
		UpdatedAt: cfg.UpdatedAt,
	}
	if cfg.UpdatedBy != nil {
		if u, err := s.users.Get(r.Context(), *cfg.UpdatedBy); err == nil {
			resp.UpdatedBy = &dto.SystemConfigActor{
				ID:          u.ID,
				Email:       u.Email,
				DisplayName: u.DisplayName,
			}
		}
	}
	return resp
}

func (s *Server) recordSystemConfigChange(r *http.Request, changed map[string]any) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	md := map[string]any{"changed": changed}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     "system.config_change",
		Subject:    audit.Subject{Type: audit.SubjectSystem, ID: "config"},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(md, impMD),
	})
}

// GET /api/v1/branding (public)
//
// Returns the public-safe subset of system_config used by the SPA to
// whitelabel the chrome. Served without auth because the login page
// renders before a session exists. Only product_name, primary_color,
// and logo_url leak — never the PAT, webhook secret, or operational
// tunables.
//
// Fail-soft on storage errors: a transient DB outage shouldn't take
// the login page with it. Log the error and serve the compiled-in
// defaults so the SPA still renders chrome and the user can sign
// in once the DB recovers.
func (s *Server) handleGetBranding(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		s.logger.WarnContext(r.Context(), "branding: serving defaults due to sysconfig error",
			"error", err)
		writeJSON(w, http.StatusOK, dto.BrandingResponse{
			ProductName:    sysconfig.DefaultProductName,
			PrimaryColor:   sysconfig.DefaultPrimaryColor,
			SecondaryColor: sysconfig.DefaultSecondaryColor,
		})
		return
	}
	writeJSON(w, http.StatusOK, dto.BrandingResponse{
		ProductName:    cfg.BrandingProductName,
		PrimaryColor:   cfg.BrandingPrimaryColor,
		SecondaryColor: cfg.BrandingSecondaryColor,
		LogoURL:        cfg.BrandingLogoURL,
	})
}

// PUT /api/v1/system/mender/webhook-secret (admin)
//
// Generates a fresh 32-byte random secret, persists it (encrypted via
// the existing master key), and returns the plaintext value EXACTLY
// ONCE. The admin pastes this into Mender Server's webhook
// configuration screen. Subsequent reads of /system/config never
// return the secret — only the webhook_configured boolean leaks.
//
// The previous secret, if any, is replaced. Mender Server retains the
// old value on its side until the admin updates it; webhooks signed
// with the old value will fail signature verification (401) until the
// admin pastes the new value into Mender's UI.
func (s *Server) handleRotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.sysconfigRepo.Get(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		WriteError(w, r, fmt.Errorf("generating webhook secret: %w", err))
		return
	}
	secret := base64.RawURLEncoding.EncodeToString(raw)

	cfg.WebhookSecret = secret
	cfg.UpdatedAt = time.Now().UTC()
	if u, ok := userFromContext(r.Context()); ok {
		id := u.ID
		cfg.UpdatedBy = &id
	}
	if err := s.sysconfigRepo.Update(r.Context(), cfg); err != nil {
		WriteError(w, r, err)
		return
	}

	s.recordWebhookSecretRotated(r)

	writeJSON(w, http.StatusOK, dto.RotateWebhookSecretResponse{
		Secret:    secret,
		RotatedAt: cfg.UpdatedAt,
	})
}

func (s *Server) recordWebhookSecretRotated(r *http.Request) {
	if s.auditSvc == nil {
		return
	}
	actorID, actorEmail, impMD := auditActor(r.Context())
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     "webhook.secret_rotated",
		Subject:    audit.Subject{Type: audit.SubjectSystem, ID: "webhook"},
		Severity:   audit.SeverityInfo,
		Metadata:   mergeImpersonationMD(nil, impMD),
	})
}

// classifyMenderProbeError returns a human-friendly message for the
// errors.[] slot of the response. It does not leak the PAT or low-level
// transport details — those are logged separately by the client.
func classifyMenderProbeError(err error) string {
	switch mender.CategoryOf(err) {
	case mender.CategoryAuthInvalid:
		return "PAT was rejected (401 unauthenticated)"
	case mender.CategoryAuthForbidden:
		return "PAT lacks the required permissions (403 forbidden)"
	case mender.CategoryTransientNetwork:
		return "could not reach Mender Server (network error)"
	case mender.CategoryTransient5xx:
		return "Mender Server returned a 5xx error"
	case mender.CategoryRateLimited:
		return "Mender Server rate-limited the probe; try again shortly"
	default:
		var me *mender.Error
		if errors.As(err, &me) {
			return "Mender Server probe failed (" + string(me.Cat) + ")"
		}
		return "Mender Server probe failed: " + err.Error()
	}
}

