package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/TheYoctoJester/mender-control/internal/api/dto"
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

