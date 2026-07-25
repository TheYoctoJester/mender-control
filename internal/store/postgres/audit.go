package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// AuditRepository implements audit.Repository against PostgreSQL.
type AuditRepository struct {
	pool *pgxpool.Pool
}

func NewAuditRepository(pool *pgxpool.Pool) *AuditRepository {
	return &AuditRepository{pool: pool}
}

func (r *AuditRepository) q() *gen.Queries { return gen.New(r.pool) }

func (r *AuditRepository) Append(ctx context.Context, e audit.Event) error {
	meta, err := json.Marshal(e.Metadata)
	if err != nil {
		return fmt.Errorf("marshalling audit metadata: %w", err)
	}
	return r.q().AppendAuditEvent(ctx, gen.AppendAuditEventParams{
		ID:          e.ID,
		OccurredAt:  toTimestamptz(e.OccurredAt),
		ActorID:     e.ActorID,
		ActorEmail:  e.ActorEmail,
		Action:      e.Action,
		SubjectType: string(e.Subject.Type),
		SubjectID:   e.Subject.ID,
		Severity:       string(e.Severity),
		Metadata:       meta,
		OrganizationID: e.OrganizationID,
	})
}

func (r *AuditRepository) List(ctx context.Context, filter audit.ListFilter) (pagination.Page[audit.Event], error) {
	pr := filter.PageRequest.Normalized()

	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[audit.Event]{}, err
	}

	params := gen.ListAuditEventsParams{
		// pr.PageSize is bounded to pagination.MaxPageSize (1000) by Normalized();
		// G115 is a false positive.
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec
	}
	if filter.From != nil {
		params.FromTs = toTimestamptz(*filter.From)
	}
	if filter.To != nil {
		params.ToTs = toTimestamptz(*filter.To)
	}
	if filter.ActorID != nil {
		params.ActorID = filter.ActorID
	}
	if filter.SubjectType != "" {
		s := string(filter.SubjectType)
		params.SubjectType = &s
	}
	if filter.SubjectID != "" {
		s := filter.SubjectID
		params.SubjectID = &s
	}
	if filter.Action != "" {
		s := filter.Action
		params.Action = &s
	}
	if filter.Severity != nil {
		s := string(*filter.Severity)
		params.Severity = &s
	}
	if len(filter.OrganizationIDs) > 0 {
		params.OrgIds = filter.OrganizationIDs
	}
	if !cursor.K.IsZero() {
		params.CursorOccurredAt = toTimestamptz(cursor.K)
		id := cursor.I
		params.CursorID = &id
	}

	rows, err := r.q().ListAuditEvents(ctx, params)
	if err != nil {
		return pagination.Page[audit.Event]{}, fmt.Errorf("listing audit events: %w", err)
	}

	more := len(rows) > pr.PageSize
	if more {
		rows = rows[:pr.PageSize]
	}

	items := make([]audit.Event, 0, len(rows))
	for _, row := range rows {
		ev, convErr := rowToAuditEvent(row)
		if convErr != nil {
			return pagination.Page[audit.Event]{}, fmt.Errorf("converting audit row %s: %w", row.ID, convErr)
		}
		items = append(items, ev)
	}

	page := pagination.Page[audit.Event]{Items: items}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = EncodeCursor(Cursor{K: last.OccurredAt, I: last.ID})
	}
	return page, nil
}

// ListForEndUser is the /me/audit feed: events the user is the
// actor of, OR events whose subject is a device they actively own.
// All rows are auth-scoped at the SQL level so a misuse on the
// handler side can't leak someone else's events.
func (r *AuditRepository) ListForEndUser(ctx context.Context, userID uuid.UUID, filter audit.ListFilter) (pagination.Page[audit.Event], error) {
	pr := filter.PageRequest.Normalized()
	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[audit.Event]{}, err
	}
	params := gen.ListEndUserAuditParams{
		UserID:   userID,
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec
	}
	if filter.From != nil {
		params.FromTs = toTimestamptz(*filter.From)
	}
	if filter.To != nil {
		params.ToTs = toTimestamptz(*filter.To)
	}
	if !cursor.K.IsZero() {
		params.CursorOccurredAt = toTimestamptz(cursor.K)
		id := cursor.I
		params.CursorID = &id
	}
	rows, err := r.q().ListEndUserAudit(ctx, params)
	if err != nil {
		return pagination.Page[audit.Event]{}, fmt.Errorf("listing end-user audit events: %w", err)
	}
	more := len(rows) > pr.PageSize
	if more {
		rows = rows[:pr.PageSize]
	}
	items := make([]audit.Event, 0, len(rows))
	for _, row := range rows {
		ev, convErr := rowToAuditEvent(row)
		if convErr != nil {
			return pagination.Page[audit.Event]{}, fmt.Errorf("converting audit row %s: %w", row.ID, convErr)
		}
		items = append(items, ev)
	}
	page := pagination.Page[audit.Event]{Items: items}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = EncodeCursor(Cursor{K: last.OccurredAt, I: last.ID})
	}
	return page, nil
}

func rowToAuditEvent(g gen.AuditEvent) (audit.Event, error) {
	var meta map[string]any
	if len(g.Metadata) > 0 {
		if err := json.Unmarshal(g.Metadata, &meta); err != nil {
			return audit.Event{}, err
		}
	} else {
		meta = map[string]any{}
	}
	return audit.Event{
		ID:         g.ID,
		OccurredAt: g.OccurredAt.Time,
		ActorID:    actorIDPtr(g.ActorID),
		ActorEmail: g.ActorEmail,
		Action:     g.Action,
		Subject: audit.Subject{
			Type: audit.SubjectType(g.SubjectType),
			ID:   g.SubjectID,
		},
		Severity:       audit.Severity(g.Severity),
		Metadata:       meta,
		OrganizationID: g.OrganizationID,
	}, nil
}

func actorIDPtr(p *uuid.UUID) *uuid.UUID {
	if p == nil {
		return nil
	}
	id := *p
	return &id
}

// DeleteOlderThan implements the retention compaction. It is the
// only DELETE the repository exposes; ordinary append/read paths
// remain non-mutating in line with the append-only contract.
func (r *AuditRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	n, err := r.q().DeleteAuditEventsOlderThan(ctx, toTimestamptz(cutoff.UTC()))
	if err != nil {
		return 0, fmt.Errorf("pruning audit events older than %s: %w", cutoff.UTC().Format(time.RFC3339), err)
	}
	return n, nil
}
