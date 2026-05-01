//go:build test || integration

package mender

import (
	"testing"

	"github.com/TheYoctoJester/mender-control/internal/domain/release"
)

// The cassette uses per_page=200 — a single page covers any small or
// medium tenant — so the SyncReleases pagination loop terminates
// after one HTTP call. If we ever record against a tenant with >200
// releases, switch to a multi-page cassette and adjust accordingly.
const replayPerPage = 200

func TestListReleases_Replay(t *testing.T) {
	httpClient := withRecorder(t, "releases")
	cfg := liveConfig(t, httpClient)
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	releases, err := c.ListReleases(t.Context(), 1, replayPerPage)
	if err != nil {
		t.Fatalf("ListReleases: %v", err)
	}
	if len(releases) == 0 {
		t.Fatalf("expected at least one release in the replay cassette")
	}
	for _, r := range releases {
		if r.Name == "" {
			t.Errorf("release with empty name: %+v", r)
		}
	}
}

func TestSyncReleases_Replay(t *testing.T) {
	httpClient := withRecorder(t, "releases")
	cfg := liveConfig(t, httpClient)
	cfg.MaxRetries = 1
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	repo := release.NewFake()
	res, err := SyncReleases(t.Context(), c, repo, replayPerPage)
	if err != nil {
		t.Fatalf("SyncReleases: %v", err)
	}
	if res.Fetched == 0 {
		t.Fatalf("expected at least one release fetched")
	}
	if res.Upserted != res.Fetched {
		t.Errorf("upserted (%d) != fetched (%d)", res.Upserted, res.Fetched)
	}
}

func TestReleaseResponse_AggregatedDeviceTypes(t *testing.T) {
	r := ReleaseResponse{
		Artifacts: []ReleaseArtifactSummary{
			{DeviceTypesCompatible: []string{"raspberrypi4", "nuc"}},
			{DeviceTypesCompatible: []string{"nuc", "imx93"}},
			{DeviceTypesCompatible: []string{"", "raspberrypi4"}},
		},
	}
	got := r.AggregatedDeviceTypes()
	want := []string{"raspberrypi4", "nuc", "imx93"}
	if len(got) != len(want) {
		t.Fatalf("got %d types, want %d: %v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("got[%d] = %q, want %q", i, got[i], w)
		}
	}
}

func TestReleaseResponse_AggregatedDeviceTypes_Empty(t *testing.T) {
	r := ReleaseResponse{}
	if got := r.AggregatedDeviceTypes(); len(got) != 0 {
		t.Errorf("empty release should yield empty slice, got %v", got)
	}
}
