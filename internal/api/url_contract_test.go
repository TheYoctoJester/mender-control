//go:build test || integration

package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// TestFrontendFetchPathsMatchRoutes is the URL-drift contract:
// every "/api/v1/..." literal that the SPA hands to apiRequest()
// must match a chi route registered by Server.Routes(). Catches
// the slice-8.1 close call class of bug — frontend and backend
// drifting apart on a path rename — before the SPA loads in a
// browser and 404s on the user.
//
// Comparison is template-aware: "{id}" / "{user_id}" placeholders
// in chi patterns are matched against any non-empty segment in the
// frontend literal. Path params expressed as ${var} or `${var}` in
// JS template literals are normalised to the chi-style placeholder
// before comparison.
func TestFrontendFetchPathsMatchRoutes(t *testing.T) {
	frontendRoot, err := findFrontendRoot()
	if err != nil {
		t.Skipf("frontend root not found: %v", err)
	}

	frontendPaths, err := collectFrontendFetchPaths(frontendRoot)
	if err != nil {
		t.Fatalf("collecting frontend fetch paths: %v", err)
	}
	if len(frontendPaths) == 0 {
		t.Fatalf("no frontend fetch paths discovered under %s — regex broken?", frontendRoot)
	}

	mounted, err := mountedAPIPatterns(t)
	if err != nil {
		t.Fatalf("walking server routes: %v", err)
	}

	matchers := compilePatternMatchers(mounted)

	var unmatched []string
	for _, p := range frontendPaths {
		if !anyMatch(p, matchers) {
			unmatched = append(unmatched, p)
		}
	}
	if len(unmatched) > 0 {
		t.Errorf("frontend fetch paths with no matching server route (%d):", len(unmatched))
		for _, p := range unmatched {
			t.Errorf("  %s", p)
		}
		t.Errorf("registered patterns:")
		for _, p := range mounted {
			t.Errorf("  %s", p)
		}
	}
}

// findFrontendRoot walks up from the test's CWD looking for a
// frontend/src directory. Tests run from the package dir
// (internal/api) so we expect "../../frontend/src".
func findFrontendRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := cwd
	for i := 0; i < 6; i++ {
		candidate := filepath.Join(dir, "frontend", "src")
		if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", os.ErrNotExist
}

// collectFrontendFetchPaths scans every .ts and .tsx file under
// the frontend src tree for "/api/v1/..." literals and template
// literals. Returns the unique set, normalised for comparison.
func collectFrontendFetchPaths(root string) ([]string, error) {
	// Require at least one path segment past /api/v1/ so the
	// "/api/v1" base-URL string in client.ts's doc comment
	// doesn't show up as a (nonexistent) route.
	literalRe := regexp.MustCompile(`["` + "`" + `](/api/v1/[^"` + "`" + `?\s]*)`)
	templateVarRe := regexp.MustCompile(`\$\{[^}]+\}`)

	seen := map[string]struct{}{}
	walkErr := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		ext := filepath.Ext(p)
		if ext != ".ts" && ext != ".tsx" {
			return nil
		}
		// Tests don't fetch live URLs.
		if strings.HasSuffix(p, ".test.ts") || strings.HasSuffix(p, ".test.tsx") {
			return nil
		}
		body, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		for _, match := range literalRe.FindAllStringSubmatch(string(body), -1) {
			path := match[1]
			path = templateVarRe.ReplaceAllString(path, "{x}")
			seen[path] = struct{}{}
		}
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	return out, nil
}

// mountedAPIPatterns walks the chi router and returns every
// "/api/v1/..." pattern, in template form (e.g. "/api/v1/users/{id}").
func mountedAPIPatterns(t *testing.T) ([]string, error) {
	_, _, _, _, _, _, srv := testServerWithDevices(t, &fakeProber{err: errProberNotConfigured})
	r := srv.Routes()
	mux, ok := r.(chi.Router)
	if !ok {
		return nil, nil
	}
	var out []string
	walkErr := chi.Walk(mux, func(_ string, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/api/v1/") {
			out = append(out, route)
		}
		return nil
	})
	return out, walkErr
}

type patternMatcher struct {
	re *regexp.Regexp
}

func compilePatternMatchers(patterns []string) []patternMatcher {
	out := make([]patternMatcher, 0, len(patterns))
	for _, p := range patterns {
		// Convert "/api/v1/users/{id}" into a regex with each
		// "{name}" replaced by "[^/]+".
		quoted := regexp.QuoteMeta(p)
		quoted = regexp.MustCompile(`\\\{[^/}]+\\\}`).ReplaceAllString(quoted, `[^/]+`)
		re := regexp.MustCompile(`^` + quoted + `$`)
		out = append(out, patternMatcher{re: re})
	}
	return out
}

func anyMatch(path string, matchers []patternMatcher) bool {
	for _, m := range matchers {
		if m.re.MatchString(path) {
			return true
		}
	}
	return false
}
