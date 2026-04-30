package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/TheYoctoJester/mender-control/internal/auth"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// ErrorEnvelope is the wire shape for every 4xx/5xx response.
//
// See docs/planning/05-api-spec.md §1.6.
type ErrorEnvelope struct {
	Error     ErrorBody `json:"error"`
	RequestID string    `json:"request_id,omitempty"`
}

type ErrorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// Error codes per §1.7. The implementer extends this list when a new code is
// introduced; ad-hoc codes are not allowed.
const (
	CodeInvalidRequest      = "invalid_request"
	CodeValidationFailed    = "validation_failed"
	CodeUnknownFields       = "unknown_fields"
	CodeInvalidID           = "invalid_id"
	CodeUnauthenticated     = "unauthenticated"
	CodeCSRFInvalid         = "csrf_invalid"
	CodeForbidden           = "forbidden"
	CodeNotFound            = "not_found"
	CodeConflict            = "conflict"
	CodeUnprocessableEntity = "unprocessable_entity"
	CodeRateLimited         = "rate_limited"
	CodeInternalError       = "internal_error"
	CodeServiceDegraded     = "service_degraded"
)

// WriteError maps a Go error to the standard envelope and status code, then
// emits the response. Unknown error types are logged at ERROR and returned as
// 500 internal_error.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	requestID := requestIDFromContext(r.Context())

	switch {
	case isValidationError(err):
		var ve *user.ValidationError
		_ = errors.As(err, &ve)
		writeJSON(w, http.StatusUnprocessableEntity, ErrorEnvelope{
			Error: ErrorBody{
				Code:    CodeUnprocessableEntity,
				Message: ve.Error(),
				Details: map[string]any{"field": ve.Field, "message": ve.Message},
			},
			RequestID: requestID,
		})

	case errors.Is(err, user.ErrAlreadyExists):
		writeJSON(w, http.StatusConflict, ErrorEnvelope{
			Error:     ErrorBody{Code: CodeConflict, Message: "user already exists"},
			RequestID: requestID,
		})

	case errors.Is(err, user.ErrNotFound):
		writeJSON(w, http.StatusNotFound, ErrorEnvelope{
			Error:     ErrorBody{Code: CodeNotFound, Message: "not found"},
			RequestID: requestID,
		})

	case errors.Is(err, user.ErrSessionExpired),
		errors.Is(err, user.ErrSessionNotFound),
		errors.Is(err, user.ErrInvalidCredentials):
		writeJSON(w, http.StatusUnauthorized, ErrorEnvelope{
			Error:     ErrorBody{Code: CodeUnauthenticated, Message: "invalid credentials"},
			RequestID: requestID,
		})

	case errors.Is(err, user.ErrDisabled):
		writeJSON(w, http.StatusForbidden, ErrorEnvelope{
			Error:     ErrorBody{Code: CodeForbidden, Message: "user is disabled"},
			RequestID: requestID,
		})

	case errors.Is(err, auth.ErrCSRFMismatch):
		writeJSON(w, http.StatusUnauthorized, ErrorEnvelope{
			Error:     ErrorBody{Code: CodeCSRFInvalid, Message: "csrf token missing or mismatched"},
			RequestID: requestID,
		})

	default:
		slog.ErrorContext(r.Context(), "internal error", "error", err, "request_id", requestID)
		writeJSON(w, http.StatusInternalServerError, ErrorEnvelope{
			Error:     ErrorBody{Code: CodeInternalError, Message: "an internal error occurred"},
			RequestID: requestID,
		})
	}
}

// WriteSimpleError writes a status-coded envelope without a wrapped Go error.
func WriteSimpleError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, ErrorEnvelope{
		Error:     ErrorBody{Code: code, Message: message},
		RequestID: requestIDFromContext(r.Context()),
	})
}

func isValidationError(err error) bool {
	var ve *user.ValidationError
	return errors.As(err, &ve)
}
