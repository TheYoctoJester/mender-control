package mender

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/dnaeon/go-vcr.v3/cassette"
	"gopkg.in/dnaeon/go-vcr.v3/recorder"
)

// recordMode controls whether a test session re-records cassettes against
// the live Hosted Mender tenant. Set MENDER_RECORD=1 (and MENDER_TEST_PAT /
// MENDER_TEST_SERVER_URL via .env.local) to refresh the fixtures. Without
// the env var, tests replay the existing cassettes.
func recordMode() recorder.Mode {
	if os.Getenv("MENDER_RECORD") == "1" {
		return recorder.ModeRecordOnly
	}
	return recorder.ModeReplayOnly
}

// withRecorder builds an *http.Client backed by a go-vcr recorder pointing
// at recordings/<cassette>. The recorder strips the Authorization header
// from the saved cassette so the PAT never gets committed.
func withRecorder(t *testing.T, cassetteName string) *http.Client {
	t.Helper()

	r, err := recorder.NewWithOptions(&recorder.Options{
		CassetteName:       filepath.Join("recordings", cassetteName),
		Mode:               recordMode(),
		SkipRequestLatency: true,
	})
	if err != nil {
		t.Fatalf("constructing recorder: %v", err)
	}
	t.Cleanup(func() {
		if stopErr := r.Stop(); stopErr != nil {
			t.Errorf("stopping recorder: %v", stopErr)
		}
	})

	r.AddHook(func(i *cassette.Interaction) error {
		// Never persist the PAT in a saved cassette.
		i.Request.Headers.Del("Authorization")
		return nil
	}, recorder.BeforeSaveHook)

	r.SetMatcher(func(req *http.Request, cas cassette.Request) bool {
		return req.Method == cas.Method && req.URL.String() == cas.URL
	})

	return r.GetDefaultClient()
}

// liveConfig returns a Config aimed at the live tenant. Used only when the
// test is recording; replay-mode tests use a fixed dummy URL/PAT.
func liveConfig(t *testing.T, httpClient *http.Client) Config {
	t.Helper()
	url := os.Getenv("MENDER_TEST_SERVER_URL")
	pat := os.Getenv("MENDER_TEST_PAT")

	if recordMode() == recorder.ModeRecordOnly {
		if url == "" || pat == "" {
			t.Skip("MENDER_TEST_SERVER_URL and MENDER_TEST_PAT must be set to record")
		}
	} else {
		// Replay mode: cassette URLs are full URLs from the recording. The
		// matcher above compares URL strings exactly, so we must reach for
		// the same URL the recording stored — i.e., the live URL we recorded
		// against. We hardcode it here as the dummy.
		if url == "" {
			url = "https://hosted.mender.io"
		}
		pat = "dummy-pat-for-replay"
	}

	return Config{
		ServerURL:  url,
		PAT:        pat,
		Timeout:    10 * time.Second,
		HTTPClient: httpClient,
	}
}

func TestProbe_Success(t *testing.T) {
	httpClient := withRecorder(t, "probe_success")
	cfg := liveConfig(t, httpClient)
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	got, err := c.Probe(t.Context())
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if got.ID == "" {
		t.Errorf("expected non-empty user id; got %+v", got)
	}
	if !strings.Contains(got.Email, "@") {
		t.Errorf("expected email-shaped string; got %q", got.Email)
	}
	if got.TenantID == "" {
		t.Errorf("expected non-empty tenant id; got %+v", got)
	}
}

func TestProbe_BadPAT(t *testing.T) {
	httpClient := withRecorder(t, "probe_bad_pat")
	cfg := liveConfig(t, httpClient)
	cfg.PAT = "this-is-not-a-real-pat"

	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	_, err = c.Probe(context.Background())
	if err == nil {
		t.Fatal("expected error from bad PAT")
	}

	var me *Error
	if !errors.As(err, &me) {
		t.Fatalf("expected *mender.Error, got %T: %v", err, err)
	}
	if me.Cat != CategoryAuthInvalid {
		t.Errorf("category = %q, want %q", me.Cat, CategoryAuthInvalid)
	}
	if me.Status != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", me.Status)
	}
}

// Sanity check on the helper functions; not a network test.
func TestNewClient_RejectsEmptyConfig(t *testing.T) {
	cases := map[string]Config{
		"empty url": {PAT: "x"},
		"empty pat": {ServerURL: "https://example.com"},
		"bad url":   {ServerURL: "ftp://x", PAT: "x"},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewClient(cfg); err == nil {
				t.Errorf("expected error for %s", name)
			}
		})
	}
}

