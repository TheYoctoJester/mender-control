// Package spa serves the Mender Control React bundle. The Vite build
// output is embedded into the api binary at compile time; the handler
// returned by Handler() resolves three concerns:
//
//   - GET /assets/* — content-hashed JS/CSS/etc., served with an
//     immutable cache header per docs/planning/05-api-spec.md §12.
//   - GET / and any unmatched non-API path — falls back to index.html
//     so react-router can pick up history-mode routes (/devices,
//     /users, …) on a deep-link or hard refresh.
//   - Every other path — passed to the next handler. The API server
//     mounts this last, so /api/* and /healthz, /readyz still hit
//     their real handlers.
//
// When the embedded dist is empty (e.g. the Go binary was built without
// running `make build-frontend` first), the handler serves a placeholder
// page pointing the operator at the right command. CI gates on the real
// bundle being present.
package spa

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

const (
	cacheImmutable = "public, max-age=31536000, immutable"
	cacheNoStore   = "no-store"
)

// Handler returns an http.Handler that serves the SPA from the
// compiled-in embedded bundle. Pass the chi router (or whatever else
// you mount the API on) as `next`; the SPA handler defers to it for
// any path that should not be claimed by the SPA — /api/, /healthz,
// /readyz, /metrics, and any non-GET method.
func Handler(next http.Handler) http.Handler {
	root, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(fmt.Sprintf("spa: lifting dist root: %v", err))
	}
	return HandlerFS(root, next)
}

// HandlerFS is the same as Handler but takes an explicit fs.FS. Tests
// pass an fstest.MapFS so they don't depend on `make build-frontend`
// having run before `go test`.
func HandlerFS(root fs.FS, next http.Handler) http.Handler {
	indexBytes, indexErr := fs.ReadFile(root, "index.html")
	if errors.Is(indexErr, fs.ErrNotExist) {
		indexBytes = []byte(placeholderIndex)
	} else if indexErr != nil {
		panic(fmt.Sprintf("spa: reading index.html: %v", indexErr))
	}

	fileServer := http.FileServer(http.FS(root))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only GET/HEAD are SPA-relevant. Anything else falls through
		// to the API mux below — which will probably 405, but that's
		// the right answer.
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}

		p := r.URL.Path

		// The SPA never owns /api/*, /healthz, /readyz, /metrics. Hand
		// them straight to the next handler. We do not enumerate the
		// API surface here — the API mux already 404s on misses, and
		// we do not want to drift out of sync with it.
		if strings.HasPrefix(p, "/api/") || p == "/healthz" || p == "/readyz" || p == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}

		// Asset request: serve from FS with the immutable header. If
		// the asset is missing (stale URL referenced by an old
		// index.html cached by the browser), 404 is fine — falling
		// back to the SPA shell would mask the problem.
		if strings.HasPrefix(p, "/assets/") {
			if !exists(root, strings.TrimPrefix(p, "/")) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", cacheImmutable)
			fileServer.ServeHTTP(w, r)
			return
		}

		// Any other top-level static file (favicon.svg, robots.txt,
		// etc.) — serve it if it exists. If the path looks like a
		// file (last segment has an extension) but doesn't exist,
		// 404 it; falling back to the SPA shell for a stale .svg or
		// .png URL would respond 200 with text/html, which lies to
		// callers and masks the build/asset problem. React-router
		// paths don't contain dots in any segment.
		if p != "/" {
			rel := strings.TrimPrefix(path.Clean(p), "/")
			if rel != "" && rel != "." {
				if exists(root, rel) {
					w.Header().Set("Cache-Control", cacheNoStore)
					fileServer.ServeHTTP(w, r)
					return
				}
				if looksLikeStaticFile(rel) {
					http.NotFound(w, r)
					return
				}
			}
		}

		// SPA history fallback.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", cacheNoStore)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(indexBytes)
	})
}

// looksLikeStaticFile reports whether the last segment of a request
// path has an extension. SPA history routes are all dotless segments
// (/devices, /users/abc, /me/profile, …), so a dot signals "the
// caller wanted a real file" — 404 is the honest response when it is
// missing.
func looksLikeStaticFile(rel string) bool {
	last := rel
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		last = rel[i+1:]
	}
	return strings.Contains(last, ".")
}

func exists(root fs.FS, name string) bool {
	if name == "" {
		return false
	}
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

const placeholderIndex = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Mender Control</title></head>
<body style="font-family: system-ui, sans-serif; margin: 4rem auto; max-width: 36rem; line-height: 1.5;">
  <h1 style="margin: 0 0 0.5rem 0;">Mender Control</h1>
  <p style="color: #555;">Frontend bundle not built.</p>
  <p>Run <code>make build-frontend</code> (or <code>cd frontend && pnpm build</code>),
  then rebuild <code>bin/api</code>.</p>
</body>
</html>
`
