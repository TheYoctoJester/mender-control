package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/catalog"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

type CatalogRepository struct {
	pool *pgxpool.Pool
}

func NewCatalogRepository(pool *pgxpool.Pool) *CatalogRepository {
	return &CatalogRepository{pool: pool}
}

func (r *CatalogRepository) q() *gen.Queries { return gen.New(r.pool) }

func (r *CatalogRepository) Get(ctx context.Context, id uuid.UUID) (catalog.CatalogEntry, error) {
	row, err := r.q().GetCatalogEntry(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.CatalogEntry{}, catalog.ErrNotFound
		}
		return catalog.CatalogEntry{}, fmt.Errorf("get catalog entry: %w", err)
	}
	return entryFromRow(row)
}

func (r *CatalogRepository) GetByReleaseName(ctx context.Context, name string) (catalog.CatalogEntry, error) {
	row, err := r.q().GetCatalogEntryByReleaseName(ctx, name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.CatalogEntry{}, catalog.ErrNotFound
		}
		return catalog.CatalogEntry{}, fmt.Errorf("get catalog entry by release: %w", err)
	}
	return entryFromRow(row)
}

func (r *CatalogRepository) Create(ctx context.Context, e catalog.CatalogEntry) (catalog.CatalogEntry, error) {
	if err := validate(e); err != nil {
		return catalog.CatalogEntry{}, err
	}
	dt, err := json.Marshal(stringSliceOrEmpty(e.DeviceTypes))
	if err != nil {
		return catalog.CatalogEntry{}, fmt.Errorf("marshalling device_types: %w", err)
	}
	now := time.Now().UTC()
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	row, err := r.q().CreateCatalogEntry(ctx, gen.CreateCatalogEntryParams{
		Name:              e.Name,
		MenderReleaseName: e.MenderReleaseName,
		Description:       e.Description,
		Changelog:         e.Changelog,
		Channel:           string(e.Channel),
		Visible:           e.Visible,
		DeviceTypes:       dt,
		PublishedAt:       toTimestamptzPtr(e.PublishedAt),
		PublishedBy:       e.PublishedBy,
		CreatedAt:         toTimestamptz(e.CreatedAt),
		UpdatedAt:         toTimestamptz(now),
	})
	if err != nil {
		return catalog.CatalogEntry{}, mapCatalogErr(err)
	}
	return entryFromRow(row)
}

func (r *CatalogRepository) Update(ctx context.Context, e catalog.CatalogEntry) (catalog.CatalogEntry, error) {
	if err := validate(e); err != nil {
		return catalog.CatalogEntry{}, err
	}
	dt, err := json.Marshal(stringSliceOrEmpty(e.DeviceTypes))
	if err != nil {
		return catalog.CatalogEntry{}, fmt.Errorf("marshalling device_types: %w", err)
	}
	row, err := r.q().UpdateCatalogEntry(ctx, gen.UpdateCatalogEntryParams{
		ID:           e.ID,
		Name:         e.Name,
		Description:  e.Description,
		Changelog:    e.Changelog,
		Channel:      string(e.Channel),
		Visible:      e.Visible,
		DeviceTypes:  dt,
		PublishedAt:  toTimestamptzPtr(e.PublishedAt),
		PublishedBy:  e.PublishedBy,
		UpdatedAt:    toTimestamptz(time.Now().UTC()),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.CatalogEntry{}, catalog.ErrNotFound
		}
		return catalog.CatalogEntry{}, fmt.Errorf("update catalog entry: %w", err)
	}
	return entryFromRow(row)
}

func (r *CatalogRepository) Delete(ctx context.Context, id uuid.UUID) error {
	rows, err := r.q().DeleteCatalogEntry(ctx, id)
	if err != nil {
		return fmt.Errorf("delete catalog entry: %w", err)
	}
	if rows == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

func (r *CatalogRepository) List(ctx context.Context, filter catalog.ListFilter) (pagination.Page[catalog.CatalogEntry], error) {
	pr := filter.PageRequest.Normalized()
	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[catalog.CatalogEntry]{}, err
	}

	params := gen.ListCatalogEntriesParams{
		// Bounded by Normalized(); int->int32 is safe.
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec
	}
	if filter.Channel != nil {
		c := string(*filter.Channel)
		params.Channel = &c
	}
	if filter.Visible != nil {
		v := *filter.Visible
		params.Visible = &v
	}
	if filter.Search != "" {
		s := filter.Search
		params.Search = &s
	}
	if !cursor.K.IsZero() {
		params.CursorCreatedAt = toTimestamptz(cursor.K)
		id := cursor.I
		params.CursorID = &id
	}

	rows, err := r.q().ListCatalogEntries(ctx, params)
	if err != nil {
		return pagination.Page[catalog.CatalogEntry]{}, fmt.Errorf("list catalog entries: %w", err)
	}
	return paginate(rows, pr.PageSize)
}

func (r *CatalogRepository) ListForEndUser(ctx context.Context, ownerID uuid.UUID, filter catalog.ListFilter) (pagination.Page[catalog.CatalogEntry], error) {
	pr := filter.PageRequest.Normalized()
	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[catalog.CatalogEntry]{}, err
	}

	params := gen.ListEndUserCatalogParams{
		OwnerID:  ownerID,
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec
	}
	if !cursor.K.IsZero() {
		params.CursorCreatedAt = toTimestamptz(cursor.K)
		id := cursor.I
		params.CursorID = &id
	}

	rows, err := r.q().ListEndUserCatalog(ctx, params)
	if err != nil {
		return pagination.Page[catalog.CatalogEntry]{}, fmt.Errorf("list end-user catalog: %w", err)
	}
	return paginate(rows, pr.PageSize)
}

// --- helpers ---------------------------------------------------------------

func validate(e catalog.CatalogEntry) error {
	if !e.Channel.Valid() {
		return fmt.Errorf("invalid channel: %q", e.Channel)
	}
	if l := len(e.Name); l == 0 || l > catalog.MaxNameLength {
		return fmt.Errorf("name length must be 1..%d (got %d)", catalog.MaxNameLength, l)
	}
	if l := len(e.MenderReleaseName); l == 0 || l > catalog.MaxReleaseNameLength {
		return fmt.Errorf("mender_release_name length must be 1..%d (got %d)", catalog.MaxReleaseNameLength, l)
	}
	if l := len(e.Description); l > catalog.MaxDescriptionLength {
		return fmt.Errorf("description exceeds %d chars (got %d)", catalog.MaxDescriptionLength, l)
	}
	if l := len(e.Changelog); l > catalog.MaxChangelogLength {
		return fmt.Errorf("changelog exceeds %d chars (got %d)", catalog.MaxChangelogLength, l)
	}
	if (e.PublishedAt == nil) != (e.PublishedBy == nil) {
		return errors.New("published_at and published_by must both be set or both nil")
	}
	return nil
}

func stringSliceOrEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func entryFromRow(g gen.CatalogEntry) (catalog.CatalogEntry, error) {
	out := catalog.CatalogEntry{
		ID:                g.ID,
		Name:              g.Name,
		MenderReleaseName: g.MenderReleaseName,
		Description:       g.Description,
		Changelog:         g.Changelog,
		Channel:           catalog.Channel(g.Channel),
		Visible:           g.Visible,
		DeviceTypes:       []string{},
		PublishedAt:       fromTimestamptzPtr(g.PublishedAt),
		PublishedBy:       g.PublishedBy,
		CreatedAt:         g.CreatedAt.Time,
		UpdatedAt:         g.UpdatedAt.Time,
	}
	if len(g.DeviceTypes) > 0 {
		if err := json.Unmarshal(g.DeviceTypes, &out.DeviceTypes); err != nil {
			return catalog.CatalogEntry{}, fmt.Errorf("unmarshalling device_types: %w", err)
		}
	}
	return out, nil
}

func paginate(rows []gen.CatalogEntry, pageSize int) (pagination.Page[catalog.CatalogEntry], error) {
	more := len(rows) > pageSize
	if more {
		rows = rows[:pageSize]
	}
	items := make([]catalog.CatalogEntry, 0, len(rows))
	for _, r := range rows {
		e, err := entryFromRow(r)
		if err != nil {
			return pagination.Page[catalog.CatalogEntry]{}, fmt.Errorf("converting catalog row %s: %w", r.ID, err)
		}
		items = append(items, e)
	}
	page := pagination.Page[catalog.CatalogEntry]{Items: items}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = EncodeCursor(Cursor{K: last.CreatedAt, I: last.ID})
	}
	return page, nil
}

// mapCatalogErr translates the unique-constraint violation we care
// about (mender_release_name) into the domain error. Everything else
// gets wrapped verbatim.
func mapCatalogErr(err error) error {
	msg := err.Error()
	if strings.Contains(msg, "uq_catalog_entries_mender_release_name") {
		return catalog.ErrAlreadyExists
	}
	return fmt.Errorf("create catalog entry: %w", err)
}
