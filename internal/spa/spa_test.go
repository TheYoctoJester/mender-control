//go:build test || integration

package spa

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// stubNext records that it was invoked and writes a 404. The SPA
// handler should defer to it for /api/*, /healthz, /readyz, /metrics
// and for non-GET methods.
type stubNext struct {
	calls []string
}

func (s *stubNext) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.calls = append(s.calls, r.URL.Path)
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":{"code":"not_found"}}`))
}

func newTestFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html": &fstest.MapFile{
			Data: []byte("<!doctype html><html><body>SPA-OK</body></html>"),
		},
		"assets/index.js": &fstest.MapFile{
			Data: []byte("console.log('hello');"),
		},
		"assets/index.css": &fstest.MapFile{
			Data: []byte(":root { color: red; }"),
		},
		"favicon.svg": &fstest.MapFile{
			Data: []byte("<svg/>"),
		},
	}
}

func TestHandler_DeferToNextForAPIPaths(t *testing.T) {
	stub := &stubNext{}
	h := HandlerFS(newTestFS(), stub)

	for _, path := range []string{"/api/v1/auth/login", "/api/v1/users", "/healthz", "/readyz", "/metrics"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: expected 404 from stub next, got %d", path, rec.Code)
		}
	}
	if len(stub.calls) != 5 {
		t.Errorf("expected stub next to be called 5 times, got %d (%v)", len(stub.calls), stub.calls)
	}
}

func TestHandler_DeferToNextForNonGETMethods(t *testing.T) {
	stub := &stubNext{}
	h := HandlerFS(newTestFS(), stub)

	req := httptest.NewRequest(http.MethodPost, "/whatever", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("expected next handler to respond, got %d", rec.Code)
	}
	if got := stub.calls; len(got) != 1 || got[0] != "/whatever" {
		t.Errorf("next was not called for POST: %v", got)
	}
}

func TestHandler_FallsBackToIndexForUnmatchedNonAPIPaths(t *testing.T) {
	stub := &stubNext{}
	h := HandlerFS(newTestFS(), stub)

	req := httptest.NewRequest(http.MethodGet, "/devices", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("expected text/html content-type, got %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != cacheNoStore {
		t.Errorf("expected Cache-Control %q, got %q", cacheNoStore, cc)
	}
	if !strings.Contains(rec.Body.String(), "SPA-OK") {
		t.Errorf("response body missing SPA marker: %.200s", rec.Body.String())
	}
	if len(stub.calls) != 0 {
		t.Errorf("next should not have been called for SPA fallback, got %v", stub.calls)
	}
}

func TestHandler_AssetServedWithImmutableCacheHeader(t *testing.T) {
	stub := &stubNext{}
	h := HandlerFS(newTestFS(), stub)

	req := httptest.NewRequest(http.MethodGet, "/assets/index.js", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for present asset, got %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != cacheImmutable {
		t.Errorf("Cache-Control = %q, want %q", cc, cacheImmutable)
	}
	if !strings.Contains(rec.Body.String(), "console.log") {
		t.Errorf("asset body not served: %.200s", rec.Body.String())
	}
}

func TestHandler_404sUnknownAssets(t *testing.T) {
	stub := &stubNext{}
	h := HandlerFS(newTestFS(), stub)

	req := httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected 404 for missing asset, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "SPA-OK") {
		t.Errorf("missing-asset response should not contain SPA index body")
	}
}

func TestHandler_TopLevelStaticFileServed(t *testing.T) {
	stub := &stubNext{}
	h := HandlerFS(newTestFS(), stub)

	req := httptest.NewRequest(http.MethodGet, "/favicon.svg", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for top-level static, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<svg") {
		t.Errorf("favicon body not served: %.50s", rec.Body.String())
	}
}

func TestHandler_404sMissingFileLikePaths(t *testing.T) {
	stub := &stubNext{}
	h := HandlerFS(newTestFS(), stub)

	// Stale references to deleted top-level assets must not silently
	// resolve to the SPA shell — that would mask broken builds and
	// dead URLs by returning 200 text/html for an .svg request.
	for _, path := range []string{
		"/old-logo.svg",
		"/robots.txt",
		"/mender-wordmark.svg",
		"/nested/missing.png",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: expected 404, got %d", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "SPA-OK") {
			t.Errorf("%s: response should not contain SPA shell body", path)
		}
	}

	// SPA history routes (dotless paths) must still fall through to
	// index.html.
	for _, path := range []string{"/devices", "/users/abc", "/me/profile"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: expected SPA shell 200, got %d", path, rec.Code)
		}
	}
}

func TestHandler_PlaceholderWhenIndexMissing(t *testing.T) {
	stub := &stubNext{}
	emptyFS := fstest.MapFS{} // no index.html
	h := HandlerFS(emptyFS, stub)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 (placeholder), got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "make build-frontend") {
		t.Errorf("expected placeholder body to mention build-frontend: %.200s", rec.Body.String())
	}
}
