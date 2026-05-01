//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/domain/release"
)

func TestReleaseRepository_UpsertRoundTrip(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewReleaseRepository(pool)

	mod := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	rel := release.Release{
		Name:          "widgetos-3.2.1",
		DeviceTypes:   []string{"raspberrypi4", "nuc"},
		ArtifactCount: 2,
		ModifiedAt:    &mod,
		LastSyncedAt:  time.Now().UTC(),
	}
	got, err := repo.Upsert(t.Context(), rel)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if got.Name != rel.Name || got.ArtifactCount != 2 || len(got.DeviceTypes) != 2 {
		t.Errorf("upsert round-trip wrong: %+v", got)
	}

	read, err := repo.Get(t.Context(), rel.Name)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if read.Name != rel.Name {
		t.Errorf("Get round-trip wrong: %+v", read)
	}
}

func TestReleaseRepository_GetNotFound(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewReleaseRepository(pool)
	_, err := repo.Get(t.Context(), "missing-release")
	if !errors.Is(err, release.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestReleaseRepository_ListSearchAndOrder(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewReleaseRepository(pool)

	now := time.Now().UTC().Truncate(time.Second)
	older := now.Add(-2 * time.Hour)
	newer := now.Add(-1 * time.Hour)

	for _, r := range []release.Release{
		{Name: "alpha-1", ModifiedAt: &older, LastSyncedAt: now},
		{Name: "beta-1", ModifiedAt: &newer, LastSyncedAt: now},
		{Name: "alpha-2", ModifiedAt: nil, LastSyncedAt: now},
	} {
		if _, err := repo.Upsert(t.Context(), r); err != nil {
			t.Fatalf("Upsert %s: %v", r.Name, err)
		}
	}

	all, err := repo.List(t.Context(), release.ListFilter{PageSize: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("want 3 releases, got %d", len(all))
	}
	// Order: ModifiedAt DESC NULLS LAST, then Name DESC.
	if all[0].Name != "beta-1" || all[1].Name != "alpha-1" || all[2].Name != "alpha-2" {
		t.Errorf("order wrong: %v", []string{all[0].Name, all[1].Name, all[2].Name})
	}

	filtered, err := repo.List(t.Context(), release.ListFilter{Search: "alpha", PageSize: 10})
	if err != nil {
		t.Fatalf("List filtered: %v", err)
	}
	if len(filtered) != 2 {
		t.Errorf("filtered want 2, got %d: %v", len(filtered), filtered)
	}
}

func TestReleaseRepository_PruneStaleSince(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewReleaseRepository(pool)

	old := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	fresh := time.Now().UTC().Truncate(time.Second)

	if _, err := repo.Upsert(t.Context(), release.Release{Name: "old", LastSyncedAt: old}); err != nil {
		t.Fatalf("seed old: %v", err)
	}
	if _, err := repo.Upsert(t.Context(), release.Release{Name: "fresh", LastSyncedAt: fresh}); err != nil {
		t.Fatalf("seed fresh: %v", err)
	}

	pruned, err := repo.PruneStaleSince(t.Context(), fresh.Add(-time.Minute))
	if err != nil {
		t.Fatalf("PruneStaleSince: %v", err)
	}
	if pruned != 1 {
		t.Errorf("pruned = %d, want 1", pruned)
	}

	rows, err := repo.List(t.Context(), release.ListFilter{PageSize: 10})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rows) != 1 || rows[0].Name != "fresh" {
		t.Errorf("post-prune list wrong: %+v", rows)
	}
}
