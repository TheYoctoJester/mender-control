package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const defaultMaxBodyBytes int64 = 1 << 20 // 1 MB

// decodeJSON reads the request body into v with strict semantics:
//   - Content-Type must be application/json (charset is optional).
//   - Body length is bounded by MaxBytesReader (1 MB default).
//   - Unknown fields are rejected.
//   - The body must contain exactly one JSON value.
//
// Returned errors carry enough context for WriteSimpleError to map them to
// invalid_request, unknown_fields, or validation_failed where appropriate.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	ct := r.Header.Get("Content-Type")
	if ct != "" {
		if i := strings.IndexByte(ct, ';'); i >= 0 {
			ct = ct[:i]
		}
		if strings.TrimSpace(strings.ToLower(ct)) != "application/json" {
			return &decodeError{kind: kindBadContentType, msg: fmt.Sprintf("expected application/json, got %q", r.Header.Get("Content-Type"))}
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, defaultMaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(v); err != nil {
		var maxBytesErr *http.MaxBytesError
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		switch {
		case errors.As(err, &maxBytesErr):
			return &decodeError{kind: kindBodyTooLarge, msg: "request body too large"}
		case errors.As(err, &syntaxErr):
			return &decodeError{kind: kindBadJSON, msg: fmt.Sprintf("malformed JSON at offset %d", syntaxErr.Offset)}
		case errors.As(err, &typeErr):
			return &decodeError{kind: kindBadJSON, msg: fmt.Sprintf("unexpected type for field %q", typeErr.Field)}
		case errors.Is(err, io.EOF):
			return &decodeError{kind: kindBadJSON, msg: "request body is empty"}
		}
		if strings.HasPrefix(err.Error(), "json: unknown field ") {
			field := strings.TrimSuffix(strings.TrimPrefix(err.Error(), "json: unknown field "), "")
			return &decodeError{kind: kindUnknownField, msg: "unknown field " + field, field: field}
		}
		return &decodeError{kind: kindBadJSON, msg: err.Error()}
	}
	if dec.More() {
		return &decodeError{kind: kindBadJSON, msg: "body must contain a single JSON value"}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

type decodeErrorKind int

const (
	kindBadContentType decodeErrorKind = iota
	kindBodyTooLarge
	kindBadJSON
	kindUnknownField
)

type decodeError struct {
	kind  decodeErrorKind
	msg   string
	field string
}

func (e *decodeError) Error() string { return e.msg }

func writeDecodeError(w http.ResponseWriter, r *http.Request, err error) {
	var de *decodeError
	if !errors.As(err, &de) {
		WriteError(w, r, err)
		return
	}
	switch de.kind {
	case kindUnknownField:
		writeJSON(w, http.StatusBadRequest, ErrorEnvelope{
			Error: ErrorBody{
				Code:    CodeUnknownFields,
				Message: de.msg,
				Details: map[string]any{"fields": []string{de.field}},
			},
			RequestID: requestIDFromContext(r.Context()),
		})
	case kindBodyTooLarge:
		WriteSimpleError(w, r, http.StatusRequestEntityTooLarge, CodeInvalidRequest, de.msg)
	default:
		WriteSimpleError(w, r, http.StatusBadRequest, CodeInvalidRequest, de.msg)
	}
}
