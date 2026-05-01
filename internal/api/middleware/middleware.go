// Package middleware holds the HTTP middleware used by the API server. The
// middlewares attach request-scoped values to context (request ID, slog
// logger, authenticated user/session); helpers in internal/api retrieve them.
package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/google/uuid"
)

type ctxKey int

const (
	ctxKeyRequestID ctxKey = iota
	ctxKeyLogger
	ctxKeySession
	ctxKeyUser
	ctxKeyImpersonator
)

const (
	HeaderRequestID = "X-Request-ID"
)

// RequestID assigns a UUID to each request, attaches it to the context, and
// echoes it in the X-Request-ID response header. If the client supplied one,
// it is preserved (with light validation).
func RequestID() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get(HeaderRequestID)
			if _, err := uuid.Parse(id); err != nil || id == "" {
				id = uuid.NewString()
			}
			w.Header().Set(HeaderRequestID, id)
			ctx := context.WithValue(r.Context(), ctxKeyRequestID, id)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Logger attaches a request-scoped slog.Logger (with request_id) to the
// request context. Handlers retrieve it via LoggerFromContext, or simply call
// slog.InfoContext which honors the context handler.
func Logger(base *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			id := RequestIDFromContext(r.Context())
			logger := base.With("request_id", id)
			ctx := context.WithValue(r.Context(), ctxKeyLogger, logger)

			rw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rw, r.WithContext(ctx))

			logger.LogAttrs(r.Context(), slog.LevelInfo, "request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", rw.status),
				slog.Duration("duration", time.Since(start)),
			)
		})
	}
}

// Recovery converts panics in downstream handlers into 500 internal_error
// responses and a single ERROR-level log line.
func Recovery() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rv := recover(); rv != nil {
					id := RequestIDFromContext(r.Context())
					slog.ErrorContext(r.Context(), "panic in handler",
						"recover", rv,
						"request_id", id,
						"stack", string(debug.Stack()),
					)
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"error":{"code":"internal_error","message":"an internal error occurred"}}`))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// --- Context accessors ------------------------------------------------------

func RequestIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxKeyRequestID).(string)
	return v
}

func LoggerFromContext(ctx context.Context) *slog.Logger {
	if v, ok := ctx.Value(ctxKeyLogger).(*slog.Logger); ok {
		return v
	}
	return slog.Default()
}

// SetUser places the authenticated user and session on the request context.
// Used by the auth middleware after a successful session lookup.
func SetUser[U any](ctx context.Context, u U) context.Context {
	return context.WithValue(ctx, ctxKeyUser, u)
}

// User returns the user value stored on the context, or the zero value of U
// if none is set.
func User[U any](ctx context.Context) (U, bool) {
	v, ok := ctx.Value(ctxKeyUser).(U)
	return v, ok
}

// SetSession places the session on the request context.
func SetSession[S any](ctx context.Context, s S) context.Context {
	return context.WithValue(ctx, ctxKeySession, s)
}

// Session returns the session value stored on the context, or the zero value
// of S if none is set.
func Session[S any](ctx context.Context) (S, bool) {
	v, ok := ctx.Value(ctxKeySession).(S)
	return v, ok
}

// SetImpersonator places the session-owner user on the context when
// the resolved session is impersonating someone. The User on the
// context is the EFFECTIVE user (the impersonated one); handlers
// that need to know who is really behind the request — primarily
// /auth/me and the audit emitters for impersonation start/stop —
// pull the impersonator via Impersonator[U]().
func SetImpersonator[U any](ctx context.Context, u U) context.Context {
	return context.WithValue(ctx, ctxKeyImpersonator, u)
}

// Impersonator returns the session-owner user when the request is
// running under impersonation; the zero value + false otherwise.
func Impersonator[U any](ctx context.Context) (U, bool) {
	v, ok := ctx.Value(ctxKeyImpersonator).(U)
	return v, ok
}

// --- helpers ---------------------------------------------------------------

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.wrote = true
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.status = http.StatusOK
		r.wrote = true
	}
	return r.ResponseWriter.Write(b)
}
