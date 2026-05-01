//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/catalog"
	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
)

// seedCatalogEntry creates a release row so deployments can
// reference it via FK. Renamed-but-kept-as-helper for the existing
// deployment tests — they don't care about catalog membership, only
// that a valid release_id exists.
func seedCatalogEntry(t *testing.T, pool *pgxpool.Pool, releaseName string) catalog.Release {
	t.Helper()
	repo := NewCatalogRepository(pool)
	rel, err := repo.CreateRelease(t.Context(), catalog.Release{
		Name:              releaseName,
		MenderReleaseName: releaseName,
		DeviceTypes:       []string{"tester"},
	})
	if err != nil {
		t.Fatalf("seed catalog release: %v", err)
	}
	return rel
}

// makeDeployment is a tiny helper that produces a Deployment +
// matching chunk slice ready for Repository.Create.
func makeDeployment(initiator, catalogID uuid.UUID, deviceIDs []uuid.UUID) (deployment.Deployment, []deployment.MenderDeployment) {
	parent := deployment.Deployment{
		Name:              "test-rollout",
		InitiatedByUserID: initiator,
		ReleaseID:    catalogID,
		TargetDeviceIDs:   deviceIDs,
		Status:            deployment.StatusPending,
		ChunkSize:         deployment.DefaultChunkSize,
		Statistics:        deployment.AggregatedStatistics{Total: len(deviceIDs)},
	}
	chunks := []deployment.MenderDeployment{{
		ChunkIndex:     0,
		ChunkTotal:     1,
		DeviceIDs:      deviceIDs,
		Status:         "pending",
		CreationStatus: deployment.CreationPending,
		Statistics:     deployment.AggregatedStatistics{Total: len(deviceIDs)},
	}}
	return parent, chunks
}

func TestDeploymentRepository_CreateRoundTrip(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewDeploymentRepository(pool)

	admin := seedAdmin(t, pool, "admin@example.com")
	dev := seedDevice(t, pool)
	cat := seedCatalogEntry(t, pool, "widgetos-1.0")

	parent, chunks := makeDeployment(admin.ID, cat.ID, []uuid.UUID{dev.ID})
	created, persistedChunks, err := repo.Create(t.Context(), parent, chunks)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == uuid.Nil {
		t.Errorf("Create returned zero ID")
	}
	if len(persistedChunks) != 1 || persistedChunks[0].DeploymentID != created.ID {
		t.Errorf("chunk wiring wrong: %+v", persistedChunks)
	}
	if len(persistedChunks[0].DeviceIDs) != 1 || persistedChunks[0].DeviceIDs[0] != dev.ID {
		t.Errorf("device_ids did not round-trip: %+v", persistedChunks[0].DeviceIDs)
	}

	got, err := repo.Get(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != deployment.StatusPending || got.Statistics.Total != 1 {
		t.Errorf("Get round-trip mismatch: %+v", got)
	}
}

func TestDeploymentRepository_AbortSetsFields(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewDeploymentRepository(pool)

	admin := seedAdmin(t, pool, "admin@example.com")
	dev := seedDevice(t, pool)
	cat := seedCatalogEntry(t, pool, "widgetos-1.0")

	parent, chunks := makeDeployment(admin.ID, cat.ID, []uuid.UUID{dev.ID})
	created, _, err := repo.Create(t.Context(), parent, chunks)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if abortErr := repo.Abort(t.Context(), created.ID, admin.ID); abortErr != nil {
		t.Fatalf("Abort: %v", abortErr)
	}
	got, err := repo.Get(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != deployment.StatusAborted {
		t.Errorf("Status = %q, want aborted", got.Status)
	}
	if got.AbortedAt == nil || got.AbortedBy == nil || *got.AbortedBy != admin.ID {
		t.Errorf("aborted_at/_by not populated: %+v", got)
	}
}

func TestDeploymentRepository_ListPollable(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewDeploymentRepository(pool)

	admin := seedAdmin(t, pool, "admin@example.com")
	dev := seedDevice(t, pool)
	cat := seedCatalogEntry(t, pool, "widgetos-1.0")

	// Three deployments with one chunk each, in different states.
	// 1) pending_create — should NOT show up.
	pendingParent, pendingChunks := makeDeployment(admin.ID, cat.ID, []uuid.UUID{dev.ID})
	if _, _, err := repo.Create(t.Context(), pendingParent, pendingChunks); err != nil {
		t.Fatalf("Create pending: %v", err)
	}
	// 2) created + next_poll_at in the past — should show up.
	dueParent, dueChunks := makeDeployment(admin.ID, cat.ID, []uuid.UUID{dev.ID})
	dueP, dueC, err := repo.Create(t.Context(), dueParent, dueChunks)
	if err != nil {
		t.Fatalf("Create due: %v", err)
	}
	pastPoll := time.Now().UTC().Add(-time.Minute)
	if mErr := repo.MarkChunkCreated(t.Context(), dueC[0].ID, "mender-id-1", &pastPoll); mErr != nil {
		t.Fatalf("MarkChunkCreated due: %v", mErr)
	}
	_ = dueP

	// 3) created but next_poll_at far in the future — should NOT show up.
	futureParent, futureChunks := makeDeployment(admin.ID, cat.ID, []uuid.UUID{dev.ID})
	_, futureC, err := repo.Create(t.Context(), futureParent, futureChunks)
	if err != nil {
		t.Fatalf("Create future: %v", err)
	}
	futurePoll := time.Now().UTC().Add(10 * time.Minute)
	if mErr := repo.MarkChunkCreated(t.Context(), futureC[0].ID, "mender-id-2", &futurePoll); mErr != nil {
		t.Fatalf("MarkChunkCreated future: %v", mErr)
	}

	pollable, err := repo.ListPollable(t.Context(), 100)
	if err != nil {
		t.Fatalf("ListPollable: %v", err)
	}
	if len(pollable) != 1 {
		t.Fatalf("ListPollable returned %d rows, want 1: %+v", len(pollable), pollable)
	}
	if pollable[0].MenderDeploymentID != "mender-id-1" {
		t.Errorf("got chunk %q, want mender-id-1", pollable[0].MenderDeploymentID)
	}
}

func TestDeploymentRepository_MarkChunkCreateFailed(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewDeploymentRepository(pool)

	admin := seedAdmin(t, pool, "admin@example.com")
	dev := seedDevice(t, pool)
	cat := seedCatalogEntry(t, pool, "widgetos-1.0")

	parent, chunks := makeDeployment(admin.ID, cat.ID, []uuid.UUID{dev.ID})
	_, persisted, err := repo.Create(t.Context(), parent, chunks)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if mErr := repo.MarkChunkCreateFailed(t.Context(), persisted[0].ID, "mender 401"); mErr != nil {
		t.Fatalf("MarkChunkCreateFailed: %v", mErr)
	}
	got, err := repo.GetMenderDeployment(t.Context(), persisted[0].ID)
	if err != nil {
		t.Fatalf("GetMenderDeployment: %v", err)
	}
	if got.CreationStatus != deployment.CreationFailed || got.CreationError != "mender 401" {
		t.Errorf("after fail: status=%q err=%q", got.CreationStatus, got.CreationError)
	}
}

func TestDeploymentRepository_GetNotFound(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewDeploymentRepository(pool)

	_, err := repo.Get(t.Context(), uuid.New())
	if !errors.Is(err, deployment.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestDeploymentRepository_ListForUser(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewDeploymentRepository(pool)

	alice := seedEndUser(t, pool, "alice@example.com")
	bob := seedEndUser(t, pool, "bob@example.com")
	dev := seedDevice(t, pool)
	cat := seedCatalogEntry(t, pool, "widgetos-1.0")

	aliceP, aliceC := makeDeployment(alice.ID, cat.ID, []uuid.UUID{dev.ID})
	if _, _, err := repo.Create(t.Context(), aliceP, aliceC); err != nil {
		t.Fatalf("Create alice: %v", err)
	}
	bobP, bobC := makeDeployment(bob.ID, cat.ID, []uuid.UUID{dev.ID})
	if _, _, err := repo.Create(t.Context(), bobP, bobC); err != nil {
		t.Fatalf("Create bob: %v", err)
	}

	page, err := repo.ListForUser(t.Context(), alice.ID, deployment.ListFilter{})
	if err != nil {
		t.Fatalf("ListForUser: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("alice saw %d, want 1", len(page.Items))
	}
	if page.Items[0].InitiatedByUserID != alice.ID {
		t.Errorf("ListForUser leaked another user's deployment: %+v", page.Items[0])
	}
}
