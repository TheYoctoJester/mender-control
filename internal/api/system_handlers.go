package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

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

	writeJSON(w, http.StatusOK, dto.PutMenderPATResponse{
		PATState:          string(sysconfig.PATStateValid),
		PATExpiresAt:      exp,
		PATLastVerifiedAt: now,
	})
}

func (s *Server) recordPATConfigure(r *http.Request, claims mender.PATClaims) {
	if s.auditSvc == nil {
		return
	}
	var actorID *uuid.UUID
	var actorEmail string
	if actor, ok := userFromContext(r.Context()); ok {
		id := actor.ID
		actorID = &id
		actorEmail = actor.Email
	}
	s.auditSvc.Record(r.Context(), audit.Input{
		ActorID:    actorID,
		ActorEmail: actorEmail,
		Action:     "pat.configure",
		Subject:    audit.Subject{Type: audit.SubjectPAT, ID: claims.JTI},
		Severity:   audit.SeverityInfo,
		Metadata: map[string]any{
			"plan":       claims.Plan,
			"tenant":     claims.Tenant,
			"expires_at": claims.ExpiresAtTime().Format(time.RFC3339),
			"addons":     claims.Addons,
		},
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

