//go:build test || integration

package deployment

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Fake is an in-memory Repository for handler tests. It mirrors the
// Postgres invariants enough to drive end-to-end handler flows: the
// parent + chunks are stored together via Create, ListPollable / ListPendingCreate
// filter on the same predicates the SQL does, and abort propagates the
// standard fields.
type Fake struct {
	mu      sync.Mutex
	parents map[uuid.UUID]Deployment
	chunks  map[uuid.UUID][]MenderDeployment
}

func NewFake() *Fake {
	return &Fake{
		parents: map[uuid.UUID]Deployment{},
		chunks:  map[uuid.UUID][]MenderDeployment{},
	}
}

func (f *Fake) Get(_ context.Context, id uuid.UUID) (Deployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.parents[id]
	if !ok {
		return Deployment{}, ErrNotFound
	}
	return d, nil
}

func (f *Fake) Create(_ context.Context, d Deployment, chunks []MenderDeployment) (Deployment, []MenderDeployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d.ID == uuid.Nil {
		d.ID = uuid.New()
	}
	now := time.Now().UTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}
	d.UpdatedAt = now
	f.parents[d.ID] = d

	persisted := make([]MenderDeployment, 0, len(chunks))
	for _, c := range chunks {
		c.ID = uuid.New()
		c.DeploymentID = d.ID
		c.CreatedAt = now
		c.UpdatedAt = now
		persisted = append(persisted, c)
	}
	f.chunks[d.ID] = append([]MenderDeployment{}, persisted...)
	return d, persisted, nil
}

func (f *Fake) UpdateStatus(_ context.Context, d Deployment) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d.UpdatedAt = time.Now().UTC()
	f.parents[d.ID] = d
	return nil
}

func (f *Fake) Abort(_ context.Context, id uuid.UUID, by uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.parents[id]
	if !ok {
		return ErrNotFound
	}
	now := time.Now().UTC()
	byCopy := by
	d.Status = StatusAborted
	d.AbortedAt = &now
	d.AbortedBy = &byCopy
	d.UpdatedAt = now
	f.parents[id] = d
	return nil
}

func (f *Fake) List(_ context.Context, filter ListFilter) (pagination.Page[Deployment], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pr := filter.PageRequest.Normalized()
	out := f.collectLocked(func(d Deployment) bool {
		if filter.Status != nil && d.Status != *filter.Status {
			return false
		}
		if filter.InitiatedBy != nil && d.InitiatedByUserID != *filter.InitiatedBy {
			return false
		}
		if len(filter.OrganizationIDs) > 0 {
			if d.OrganizationID == nil {
				return false
			}
			match := false
			for _, o := range filter.OrganizationIDs {
				if o == *d.OrganizationID {
					match = true
					break
				}
			}
			if !match {
				return false
			}
		}
		return true
	})
	return paginate(out, pr.PageSize), nil
}

func (f *Fake) ListForUser(ctx context.Context, userID uuid.UUID, filter ListFilter) (pagination.Page[Deployment], error) {
	id := userID
	filter.InitiatedBy = &id
	return f.List(ctx, filter)
}

func (f *Fake) ListForDevice(_ context.Context, deviceID uuid.UUID, limit int) ([]Deployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Deployment, 0)
	for _, d := range f.parents {
		for _, target := range d.TargetDeviceIDs {
			if target == deviceID {
				out = append(out, d)
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *Fake) GetMenderDeployment(_ context.Context, id uuid.UUID) (MenderDeployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, list := range f.chunks {
		for _, c := range list {
			if c.ID == id {
				return c, nil
			}
		}
	}
	return MenderDeployment{}, ErrNotFound
}

func (f *Fake) ListChunks(_ context.Context, deploymentID uuid.UUID) ([]MenderDeployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := append([]MenderDeployment{}, f.chunks[deploymentID]...)
	sort.Slice(list, func(i, j int) bool { return list[i].ChunkIndex < list[j].ChunkIndex })
	return list, nil
}

func (f *Fake) ListPendingCreate(_ context.Context, limit int) ([]MenderDeployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]MenderDeployment, 0)
	for _, list := range f.chunks {
		for _, c := range list {
			if c.CreationStatus == CreationPending {
				out = append(out, c)
			}
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *Fake) ListPollable(_ context.Context, limit int) ([]MenderDeployment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	out := make([]MenderDeployment, 0)
	for _, list := range f.chunks {
		for _, c := range list {
			if c.CreationStatus != CreationCreated {
				continue
			}
			if c.Status == "finished" || c.Status == "aborted" {
				continue
			}
			if c.NextPollAt == nil || !c.NextPollAt.After(now) {
				out = append(out, c)
			}
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *Fake) MarkChunkCreated(_ context.Context, chunkID uuid.UUID, menderID string, nextPollAt *time.Time) error {
	return f.mutateChunk(chunkID, func(c *MenderDeployment) {
		c.CreationStatus = CreationCreated
		c.MenderDeploymentID = menderID
		c.NextPollAt = nextPollAt
		c.CreationAttempts++
	})
}

func (f *Fake) MarkChunkCreateFailed(_ context.Context, chunkID uuid.UUID, errMsg string) error {
	return f.mutateChunk(chunkID, func(c *MenderDeployment) {
		c.CreationStatus = CreationFailed
		c.CreationError = errMsg
		c.CreationAttempts++
	})
}

func (f *Fake) UpdateChunkPollResult(_ context.Context, md MenderDeployment) error {
	return f.mutateChunk(md.ID, func(c *MenderDeployment) {
		*c = md
	})
}

func (f *Fake) mutateChunk(chunkID uuid.UUID, fn func(*MenderDeployment)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for parentID, list := range f.chunks {
		for i := range list {
			if list[i].ID == chunkID {
				fn(&list[i])
				list[i].UpdatedAt = time.Now().UTC()
				f.chunks[parentID] = list
				return nil
			}
		}
	}
	return ErrNotFound
}

func (f *Fake) collectLocked(pred func(Deployment) bool) []Deployment {
	out := make([]Deployment, 0, len(f.parents))
	for _, d := range f.parents {
		if pred(d) {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	return out
}

func paginate(rows []Deployment, pageSize int) pagination.Page[Deployment] {
	if len(rows) > pageSize {
		rows = rows[:pageSize]
	}
	total := len(rows)
	return pagination.Page[Deployment]{Items: rows, Total: &total}
}
