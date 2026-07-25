package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

type DeploymentRepository struct {
	pool *pgxpool.Pool
}

func NewDeploymentRepository(pool *pgxpool.Pool) *DeploymentRepository {
	return &DeploymentRepository{pool: pool}
}

func (r *DeploymentRepository) q() *gen.Queries { return gen.New(r.pool) }

func (r *DeploymentRepository) Get(ctx context.Context, id uuid.UUID) (deployment.Deployment, error) {
	row, err := r.q().GetDeployment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return deployment.Deployment{}, deployment.ErrNotFound
		}
		return deployment.Deployment{}, fmt.Errorf("get deployment: %w", err)
	}
	return deploymentFromRow(row)
}

func (r *DeploymentRepository) Create(ctx context.Context, d deployment.Deployment, chunks []deployment.MenderDeployment) (deployment.Deployment, []deployment.MenderDeployment, error) {
	if len(chunks) == 0 {
		return deployment.Deployment{}, nil, errors.New("deployment must have at least one chunk")
	}

	targetJSON, err := json.Marshal(uuidsToStrings(d.TargetDeviceIDs))
	if err != nil {
		return deployment.Deployment{}, nil, fmt.Errorf("marshalling target_device_ids: %w", err)
	}
	statsJSON, err := json.Marshal(d.Statistics)
	if err != nil {
		return deployment.Deployment{}, nil, fmt.Errorf("marshalling statistics: %w", err)
	}

	now := time.Now().UTC()
	if d.CreatedAt.IsZero() {
		d.CreatedAt = now
	}

	var (
		out       deployment.Deployment
		outChunks []deployment.MenderDeployment
	)
	err = WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		q := gen.New(tx)
		row, txErr := q.CreateDeployment(ctx, gen.CreateDeploymentParams{
			Name:              d.Name,
			InitiatedByUserID: d.InitiatedByUserID,
			ReleaseID:         d.ReleaseID,
			TargetDeviceIds:   targetJSON,
			Status:            string(d.Status),
			// Bounded by domain validation; safe int->int32 cast.
			ChunkSize:      int32(d.ChunkSize), //nolint:gosec
			Statistics:     statsJSON,
			OrganizationID: d.OrganizationID,
			CreatedAt:      toTimestamptz(d.CreatedAt),
			UpdatedAt:      toTimestamptz(now),
		})
		if txErr != nil {
			return fmt.Errorf("create deployment: %w", txErr)
		}
		out, txErr = deploymentFromRow(row)
		if txErr != nil {
			return txErr
		}

		for _, c := range chunks {
			didJSON, mErr := json.Marshal(uuidsToStrings(c.DeviceIDs))
			if mErr != nil {
				return fmt.Errorf("marshalling chunk device_ids: %w", mErr)
			}
			cRow, cErr := q.CreateMenderDeployment(ctx, gen.CreateMenderDeploymentParams{
				DeploymentID:   out.ID,
				ChunkIndex:     int32(c.ChunkIndex), //nolint:gosec
				ChunkTotal:     int32(c.ChunkTotal), //nolint:gosec
				DeviceIds:      didJSON,
				Status:         c.Status,
				CreationStatus: string(c.CreationStatus),
				CreatedAt:      toTimestamptz(now),
				UpdatedAt:      toTimestamptz(now),
			})
			if cErr != nil {
				return fmt.Errorf("create mender_deployment chunk %d: %w", c.ChunkIndex, cErr)
			}
			md, fErr := chunkFromRow(cRow)
			if fErr != nil {
				return fErr
			}
			outChunks = append(outChunks, md)
		}
		return nil
	})
	if err != nil {
		return deployment.Deployment{}, nil, err
	}
	return out, outChunks, nil
}

func (r *DeploymentRepository) UpdateStatus(ctx context.Context, d deployment.Deployment) error {
	statsJSON, err := json.Marshal(d.Statistics)
	if err != nil {
		return fmt.Errorf("marshalling statistics: %w", err)
	}
	return r.q().UpdateDeploymentStatus(ctx, gen.UpdateDeploymentStatusParams{
		ID:         d.ID,
		Status:     string(d.Status),
		Statistics: statsJSON,
		StartedAt:  toTimestamptzPtr(d.StartedAt),
		FinishedAt: toTimestamptzPtr(d.FinishedAt),
		UpdatedAt:  toTimestamptz(time.Now().UTC()),
	})
}

func (r *DeploymentRepository) Abort(ctx context.Context, id uuid.UUID, by uuid.UUID) error {
	now := time.Now().UTC()
	byCopy := by
	return r.q().UpdateDeploymentAbort(ctx, gen.UpdateDeploymentAbortParams{
		ID:        id,
		AbortedAt: toTimestamptz(now),
		AbortedBy: &byCopy,
	})
}

func (r *DeploymentRepository) List(ctx context.Context, filter deployment.ListFilter) (pagination.Page[deployment.Deployment], error) {
	return r.listFiltered(ctx, filter, nil)
}

func (r *DeploymentRepository) ListForUser(ctx context.Context, userID uuid.UUID, filter deployment.ListFilter) (pagination.Page[deployment.Deployment], error) {
	id := userID
	return r.listFiltered(ctx, filter, &id)
}

func (r *DeploymentRepository) listFiltered(ctx context.Context, filter deployment.ListFilter, ownerID *uuid.UUID) (pagination.Page[deployment.Deployment], error) {
	pr := filter.PageRequest.Normalized()
	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[deployment.Deployment]{}, err
	}

	if ownerID != nil {
		// User-scoped: hot path for /me/deployments.
		params := gen.ListUserDeploymentsParams{
			InitiatedBy: *ownerID,
			PageSize:    int32(pr.PageSize) + 1, //nolint:gosec
		}
		if !cursor.K.IsZero() {
			params.CursorCreatedAt = toTimestamptz(cursor.K)
			cid := cursor.I
			params.CursorID = &cid
		}
		rows, listErr := r.q().ListUserDeployments(ctx, params)
		if listErr != nil {
			return pagination.Page[deployment.Deployment]{}, fmt.Errorf("list deployments for user: %w", listErr)
		}
		return paginateDeployments(rows, pr.PageSize)
	}

	params := gen.ListDeploymentsParams{
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec
	}
	if filter.Status != nil {
		s := string(*filter.Status)
		params.Status = &s
	}
	if filter.InitiatedBy != nil {
		id := *filter.InitiatedBy
		params.InitiatedBy = &id
	}
	if len(filter.OrganizationIDs) > 0 {
		params.OrgIds = filter.OrganizationIDs
	}
	if !cursor.K.IsZero() {
		params.CursorCreatedAt = toTimestamptz(cursor.K)
		cid := cursor.I
		params.CursorID = &cid
	}
	rows, err := r.q().ListDeployments(ctx, params)
	if err != nil {
		return pagination.Page[deployment.Deployment]{}, fmt.Errorf("list deployments: %w", err)
	}
	return paginateDeployments(rows, pr.PageSize)
}

func (r *DeploymentRepository) ListForDevice(ctx context.Context, deviceID uuid.UUID, limit int) ([]deployment.Deployment, error) {
	if limit <= 0 {
		limit = 50
	}
	// target_device_ids is a JSONB array of UUID strings; @>
	// matches any row containing the supplied element.
	needle, err := json.Marshal([]string{deviceID.String()})
	if err != nil {
		return nil, fmt.Errorf("marshalling device_id: %w", err)
	}
	rows, err := r.q().ListDeploymentsTargetingDevice(ctx, gen.ListDeploymentsTargetingDeviceParams{
		DeviceIDJsonb: needle,
		PageSize:      int32(limit), //nolint:gosec
	})
	if err != nil {
		return nil, fmt.Errorf("list deployments for device: %w", err)
	}
	out := make([]deployment.Deployment, 0, len(rows))
	for _, row := range rows {
		d, convErr := deploymentFromRow(row)
		if convErr != nil {
			return nil, convErr
		}
		out = append(out, d)
	}
	return out, nil
}

func (r *DeploymentRepository) GetMenderDeployment(ctx context.Context, id uuid.UUID) (deployment.MenderDeployment, error) {
	row, err := r.q().GetMenderDeployment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return deployment.MenderDeployment{}, deployment.ErrNotFound
		}
		return deployment.MenderDeployment{}, fmt.Errorf("get mender_deployment: %w", err)
	}
	return chunkFromRow(row)
}

func (r *DeploymentRepository) ListChunks(ctx context.Context, deploymentID uuid.UUID) ([]deployment.MenderDeployment, error) {
	rows, err := r.q().ListMenderDeploymentsByDeployment(ctx, deploymentID)
	if err != nil {
		return nil, fmt.Errorf("list chunks: %w", err)
	}
	out := make([]deployment.MenderDeployment, 0, len(rows))
	for _, row := range rows {
		c, err := chunkFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (r *DeploymentRepository) ListPendingCreate(ctx context.Context, limit int) ([]deployment.MenderDeployment, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := r.q().ListPendingMenderChunks(ctx, int32(limit)) //nolint:gosec
	if err != nil {
		return nil, fmt.Errorf("list pending chunks: %w", err)
	}
	out := make([]deployment.MenderDeployment, 0, len(rows))
	for _, row := range rows {
		c, err := chunkFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (r *DeploymentRepository) ListPollable(ctx context.Context, limit int) ([]deployment.MenderDeployment, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.q().ListPollableMenderChunks(ctx, gen.ListPollableMenderChunksParams{
		Now: toTimestamptz(time.Now().UTC()),
		Lim: int32(limit), //nolint:gosec
	})
	if err != nil {
		return nil, fmt.Errorf("list pollable chunks: %w", err)
	}
	out := make([]deployment.MenderDeployment, 0, len(rows))
	for _, row := range rows {
		c, err := chunkFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (r *DeploymentRepository) MarkChunkCreated(ctx context.Context, chunkID uuid.UUID, menderID string, nextPollAt *time.Time) error {
	id := menderID
	now := time.Now().UTC()
	return r.q().UpdateMenderChunkCreationSuccess(ctx, gen.UpdateMenderChunkCreationSuccessParams{
		ID:                 chunkID,
		MenderDeploymentID: &id,
		NextPollAt:         toTimestamptzPtr(nextPollAt),
		UpdatedAt:          toTimestamptz(now),
	})
}

func (r *DeploymentRepository) MarkChunkCreateFailed(ctx context.Context, chunkID uuid.UUID, errMsg string) error {
	return r.q().UpdateMenderChunkCreationFailure(ctx, gen.UpdateMenderChunkCreationFailureParams{
		ID:            chunkID,
		CreationError: errMsg,
		UpdatedAt:     toTimestamptz(time.Now().UTC()),
	})
}

func (r *DeploymentRepository) UpdateChunkPollResult(ctx context.Context, md deployment.MenderDeployment) error {
	statsJSON, err := json.Marshal(md.Statistics)
	if err != nil {
		return fmt.Errorf("marshalling stats: %w", err)
	}
	return r.q().UpdateMenderChunkPollResult(ctx, gen.UpdateMenderChunkPollResultParams{
		ID:                        md.ID,
		Status:                    md.Status,
		Statistics:                statsJSON,
		LastPolledAt:              toTimestamptzPtr(md.LastPolledAt),
		NextPollAt:                toTimestamptzPtr(md.NextPollAt),
		ConsecutiveUnchangedPolls: int32(md.ConsecutiveUnchangedPolls), //nolint:gosec
	})
}

// --- helpers ---------------------------------------------------------------

func uuidsToStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

func stringsToUUIDs(ss []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(ss))
	for _, s := range ss {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("parsing %q: %w", s, err)
		}
		out = append(out, id)
	}
	return out, nil
}

func deploymentFromRow(g gen.Deployment) (deployment.Deployment, error) {
	out := deployment.Deployment{
		ID:                g.ID,
		Name:              g.Name,
		InitiatedByUserID: g.InitiatedByUserID,
		ReleaseID:         g.ReleaseID,
		Status:            deployment.Status(g.Status),
		ChunkSize:         int(g.ChunkSize),
		StartedAt:         fromTimestamptzPtr(g.StartedAt),
		FinishedAt:        fromTimestamptzPtr(g.FinishedAt),
		AbortedAt:         fromTimestamptzPtr(g.AbortedAt),
		AbortedBy:         g.AbortedBy,
		OrganizationID:    g.OrganizationID,
		CreatedAt:         g.CreatedAt.Time,
		UpdatedAt:         g.UpdatedAt.Time,
	}
	if len(g.TargetDeviceIds) > 0 {
		var idStrings []string
		if err := json.Unmarshal(g.TargetDeviceIds, &idStrings); err != nil {
			return deployment.Deployment{}, fmt.Errorf("unmarshal target_device_ids: %w", err)
		}
		ids, err := stringsToUUIDs(idStrings)
		if err != nil {
			return deployment.Deployment{}, err
		}
		out.TargetDeviceIDs = ids
	}
	if len(g.Statistics) > 0 {
		if err := json.Unmarshal(g.Statistics, &out.Statistics); err != nil {
			return deployment.Deployment{}, fmt.Errorf("unmarshal statistics: %w", err)
		}
	}
	return out, nil
}

func chunkFromRow(g gen.MenderDeployment) (deployment.MenderDeployment, error) {
	out := deployment.MenderDeployment{
		ID:                        g.ID,
		DeploymentID:              g.DeploymentID,
		ChunkIndex:                int(g.ChunkIndex),
		ChunkTotal:                int(g.ChunkTotal),
		Status:                    g.Status,
		CreationStatus:            deployment.CreationStatus(g.CreationStatus),
		CreationError:             g.CreationError,
		CreationAttempts:          int(g.CreationAttempts),
		LastPolledAt:              fromTimestamptzPtr(g.LastPolledAt),
		NextPollAt:                fromTimestamptzPtr(g.NextPollAt),
		ConsecutiveUnchangedPolls: int(g.ConsecutiveUnchangedPolls),
		CreatedAt:                 g.CreatedAt.Time,
		UpdatedAt:                 g.UpdatedAt.Time,
	}
	if g.MenderDeploymentID != nil {
		out.MenderDeploymentID = *g.MenderDeploymentID
	}
	if len(g.DeviceIds) > 0 {
		var idStrings []string
		if err := json.Unmarshal(g.DeviceIds, &idStrings); err != nil {
			return deployment.MenderDeployment{}, fmt.Errorf("unmarshal device_ids: %w", err)
		}
		ids, err := stringsToUUIDs(idStrings)
		if err != nil {
			return deployment.MenderDeployment{}, err
		}
		out.DeviceIDs = ids
	}
	if len(g.Statistics) > 0 {
		if err := json.Unmarshal(g.Statistics, &out.Statistics); err != nil {
			return deployment.MenderDeployment{}, fmt.Errorf("unmarshal stats: %w", err)
		}
	}
	return out, nil
}

func paginateDeployments(rows []gen.Deployment, pageSize int) (pagination.Page[deployment.Deployment], error) {
	more := len(rows) > pageSize
	if more {
		rows = rows[:pageSize]
	}
	items := make([]deployment.Deployment, 0, len(rows))
	for _, row := range rows {
		d, err := deploymentFromRow(row)
		if err != nil {
			return pagination.Page[deployment.Deployment]{}, err
		}
		items = append(items, d)
	}
	page := pagination.Page[deployment.Deployment]{Items: items}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = EncodeCursor(Cursor{K: last.CreatedAt, I: last.ID})
	}
	return page, nil
}
