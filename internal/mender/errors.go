// Package mender is the integration layer between Mender Control and the
// Mender Enterprise Server's Management API. It is intentionally the only
// package that talks to Mender Server over HTTP; the API layer never imports
// it directly. See docs/planning/03-mender-server-integration.md.
package mender

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// Category is the error-class enum from docs/planning/03-mender-server-integration.md
// §10. It drives retry policy, alerting, and user-visible messaging.
type Category string

const (
	CategoryTransientNetwork Category = "transient_network"
	CategoryTransient5xx     Category = "transient_5xx"
	CategoryRateLimited      Category = "rate_limited"
	CategoryAuthInvalid      Category = "auth_invalid"
	CategoryAuthForbidden    Category = "auth_forbidden"
	CategoryClientError      Category = "client_error"
	CategoryNotFound         Category = "not_found"
	CategoryConflict         Category = "conflict"
	CategoryPayloadTooLarge  Category = "payload_too_large"
	CategoryUnknown          Category = "unknown"
)

// IsRetryable reports whether the category permits an automatic retry.
// Higher layers consult this to decide whether to mark a worker job for
// retry vs. dead-letter.
func (c Category) IsRetryable() bool {
	switch c {
	case CategoryTransientNetwork, CategoryTransient5xx, CategoryRateLimited, CategoryUnknown:
		return true
	default:
		return false
	}
}

// Error is the typed error every internal/mender call returns on failure.
// Higher layers switch on Cat to implement the retry policy table.
type Error struct {
	Cat        Category
	Status     int           // HTTP status; 0 for transport-level errors
	Method     string        // HTTP method
	Path       string        // request path (no host)
	Body       string        // truncated response body for diagnostics
	RetryAfter time.Duration // populated for CategoryRateLimited when the header was set
	Cause      error         // wrapped underlying error; may be nil
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Status > 0 {
		return fmt.Sprintf("mender: %s %s -> %d (%s)", e.Method, e.Path, e.Status, e.Cat)
	}
	if e.Cause != nil {
		return fmt.Sprintf("mender: %s %s: %s (%s)", e.Method, e.Path, e.Cause, e.Cat)
	}
	return fmt.Sprintf("mender: %s %s (%s)", e.Method, e.Path, e.Cat)
}

func (e *Error) Unwrap() error { return e.Cause }

// CategoryOf returns the Category of err if it is a *mender.Error, otherwise
// CategoryUnknown.
func CategoryOf(err error) Category {
	var me *Error
	if errors.As(err, &me) {
		return me.Cat
	}
	return CategoryUnknown
}

// classify maps an HTTP status code to a Category per the §10 table. Body is
// the (already-read) response body, used for client-error reporting.
func classify(method, path string, status int, body string, header http.Header) *Error {
	e := &Error{Method: method, Path: path, Status: status, Body: truncate(body, 1024)}

	switch {
	case status == http.StatusUnauthorized:
		e.Cat = CategoryAuthInvalid
	case status == http.StatusForbidden:
		e.Cat = CategoryAuthForbidden
	case status == http.StatusNotFound:
		e.Cat = CategoryNotFound
	case status == http.StatusConflict:
		e.Cat = CategoryConflict
	case status == http.StatusRequestEntityTooLarge:
		e.Cat = CategoryPayloadTooLarge
	case status == http.StatusTooManyRequests:
		e.Cat = CategoryRateLimited
		e.RetryAfter = parseRetryAfter(header)
	case status >= 500 && status <= 599:
		e.Cat = CategoryTransient5xx
	case status >= 400 && status <= 499:
		e.Cat = CategoryClientError
	default:
		e.Cat = CategoryUnknown
	}
	return e
}

func parseRetryAfter(h http.Header) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
