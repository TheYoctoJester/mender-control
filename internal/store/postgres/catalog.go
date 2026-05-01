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

// --- Releases ---------------------------------------------------------------

func (r *CatalogRepository) GetRelease(ctx context.Context, id uuid.UUID) (catalog.Release, error) {
	row, err := r.q().GetCatalogRelease(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.Release{}, catalog.ErrNotFound
		}
		return catalog.Release{}, fmt.Errorf("get catalog release: %w", err)
	}
	return releaseFromCatalogRow(row)
}

func (r *CatalogRepository) GetReleaseByName(ctx context.Context, name string) (catalog.Release, error) {
	row, err := r.q().GetCatalogReleaseByName(ctx, name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.Release{}, catalog.ErrNotFound
		}
		return catalog.Release{}, fmt.Errorf("get catalog release by name: %w", err)
	}
	return releaseFromCatalogRow(row)
}

func (r *CatalogRepository) CreateRelease(ctx context.Context, rel catalog.Release) (catalog.Release, error) {
	if err := validateRelease(rel); err != nil {
		return catalog.Release{}, err
	}
	dt, err := json.Marshal(stringSliceOrEmpty(rel.DeviceTypes))
	if err != nil {
		return catalog.Release{}, fmt.Errorf("marshalling device_types: %w", err)
	}
	now := time.Now().UTC()
	if rel.CreatedAt.IsZero() {
		rel.CreatedAt = now
	}
	row, err := r.q().CreateCatalogRelease(ctx, gen.CreateCatalogReleaseParams{
		Name:              rel.Name,
		MenderReleaseName: rel.MenderReleaseName,
		Description:       rel.Description,
		Changelog:         rel.Changelog,
		DeviceTypes:       dt,
		CreatedAt:         toTimestamptz(rel.CreatedAt),
		UpdatedAt:         toTimestamptz(now),
	})
	if err != nil {
		return catalog.Release{}, mapCatalogReleaseErr(err)
	}
	return releaseFromCatalogRow(row)
}

func (r *CatalogRepository) UpdateRelease(ctx context.Context, rel catalog.Release) (catalog.Release, error) {
	if err := validateRelease(rel); err != nil {
		return catalog.Release{}, err
	}
	dt, err := json.Marshal(stringSliceOrEmpty(rel.DeviceTypes))
	if err != nil {
		return catalog.Release{}, fmt.Errorf("marshalling device_types: %w", err)
	}
	row, err := r.q().UpdateCatalogRelease(ctx, gen.UpdateCatalogReleaseParams{
		ID:           rel.ID,
		Name:         rel.Name,
		Description:  rel.Description,
		Changelog:    rel.Changelog,
		DeviceTypes:  dt,
		UpdatedAt:    toTimestamptz(time.Now().UTC()),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.Release{}, catalog.ErrNotFound
		}
		return catalog.Release{}, fmt.Errorf("update catalog release: %w", err)
	}
	return releaseFromCatalogRow(row)
}

func (r *CatalogRepository) DeleteRelease(ctx context.Context, id uuid.UUID) error {
	rows, err := r.q().DeleteCatalogRelease(ctx, id)
	if err != nil {
		return fmt.Errorf("delete catalog release: %w", err)
	}
	if rows == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

func (r *CatalogRepository) ListReleases(ctx context.Context, filter catalog.ReleaseListFilter) (pagination.Page[catalog.Release], error) {
	pr := filter.PageRequest.Normalized()
	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[catalog.Release]{}, err
	}
	params := gen.ListCatalogReleasesParams{
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec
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
	rows, err := r.q().ListCatalogReleases(ctx, params)
	if err != nil {
		return pagination.Page[catalog.Release]{}, fmt.Errorf("list catalog releases: %w", err)
	}
	return paginateReleases(rows, pr.PageSize)
}

func (r *CatalogRepository) ListReleasesForEndUser(ctx context.Context, ownerID uuid.UUID, filter catalog.ReleaseListFilter) (pagination.Page[catalog.Release], error) {
	pr := filter.PageRequest.Normalized()
	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[catalog.Release]{}, err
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
		return pagination.Page[catalog.Release]{}, fmt.Errorf("list end-user catalog: %w", err)
	}
	out := make([]gen.CatalogRelease, 0, len(rows))
	for _, row := range rows {
		out = append(out, gen.CatalogRelease{
			ID:                row.ID,
			Name:              row.Name,
			MenderReleaseName: row.MenderReleaseName,
			Description:       row.Description,
			Changelog:         row.Changelog,
			DeviceTypes:       row.DeviceTypes,
			CreatedAt:         row.CreatedAt,
			UpdatedAt:         row.UpdatedAt,
		})
	}
	return paginateReleases(out, pr.PageSize)
}

func (r *CatalogRepository) IsReleaseVisibleToUser(ctx context.Context, releaseID, userID uuid.UUID) (bool, error) {
	v, err := r.q().IsReleaseVisibleToUser(ctx, gen.IsReleaseVisibleToUserParams{
		ReleaseID: releaseID,
		UserID:    userID,
	})
	if err != nil {
		return false, fmt.Errorf("check release visibility: %w", err)
	}
	return v, nil
}

// --- Catalogs ---------------------------------------------------------------

func (r *CatalogRepository) GetCatalog(ctx context.Context, id uuid.UUID) (catalog.Catalog, error) {
	row, err := r.q().GetCatalog(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.Catalog{}, catalog.ErrNotFound
		}
		return catalog.Catalog{}, fmt.Errorf("get catalog: %w", err)
	}
	return catalogFromRow(row), nil
}

func (r *CatalogRepository) CreateCatalog(ctx context.Context, c catalog.Catalog) (catalog.Catalog, error) {
	if err := validateCatalog(c); err != nil {
		return catalog.Catalog{}, err
	}
	row, err := r.q().CreateCatalog(ctx, gen.CreateCatalogParams{
		Name:        c.Name,
		Description: c.Description,
		Visible:     c.Visible,
	})
	if err != nil {
		return catalog.Catalog{}, mapCatalogNameErr(err)
	}
	return catalogFromRow(row), nil
}

func (r *CatalogRepository) UpdateCatalog(ctx context.Context, c catalog.Catalog) (catalog.Catalog, error) {
	if err := validateCatalog(c); err != nil {
		return catalog.Catalog{}, err
	}
	row, err := r.q().UpdateCatalog(ctx, gen.UpdateCatalogParams{
		ID:          c.ID,
		Name:        c.Name,
		Description: c.Description,
		Visible:     c.Visible,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return catalog.Catalog{}, catalog.ErrNotFound
		}
		return catalog.Catalog{}, mapCatalogNameErr(err)
	}
	return catalogFromRow(row), nil
}

func (r *CatalogRepository) DeleteCatalog(ctx context.Context, id uuid.UUID) error {
	rows, err := r.q().DeleteCatalog(ctx, id)
	if err != nil {
		return fmt.Errorf("delete catalog: %w", err)
	}
	if rows == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

func (r *CatalogRepository) ListCatalogs(ctx context.Context, filter catalog.CatalogListFilter) ([]catalog.Catalog, error) {
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 200
	}
	params := gen.ListCatalogsParams{
		PageSize: int32(pageSize), //nolint:gosec
	}
	if filter.Search != "" {
		s := filter.Search
		params.Search = &s
	}
	rows, err := r.q().ListCatalogs(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list catalogs: %w", err)
	}
	out := make([]catalog.Catalog, 0, len(rows))
	for _, row := range rows {
		out = append(out, catalogFromRow(row))
	}
	return out, nil
}

// --- Memberships ------------------------------------------------------------

func (r *CatalogRepository) AddMembership(ctx context.Context, catalogID, releaseID uuid.UUID, addedBy *uuid.UUID) error {
	err := r.q().AddCatalogMembership(ctx, gen.AddCatalogMembershipParams{
		CatalogID: catalogID,
		ReleaseID: releaseID,
		AddedBy:   addedBy,
	})
	if err != nil {
		// Foreign-key violations bubble up unwrapped because the
		// handler already checked the catalog and release exist
		// via Get* — so a violation here is a true server error.
		return fmt.Errorf("add catalog membership: %w", err)
	}
	return nil
}

func (r *CatalogRepository) RemoveMembership(ctx context.Context, catalogID, releaseID uuid.UUID) error {
	rows, err := r.q().RemoveCatalogMembership(ctx, gen.RemoveCatalogMembershipParams{
		CatalogID: catalogID,
		ReleaseID: releaseID,
	})
	if err != nil {
		return fmt.Errorf("remove catalog membership: %w", err)
	}
	if rows == 0 {
		return catalog.ErrNotMember
	}
	return nil
}

func (r *CatalogRepository) ListMembers(ctx context.Context, catalogID uuid.UUID) ([]catalog.Release, error) {
	rows, err := r.q().ListCatalogMembers(ctx, catalogID)
	if err != nil {
		return nil, fmt.Errorf("list catalog members: %w", err)
	}
	out := make([]catalog.Release, 0, len(rows))
	for _, row := range rows {
		rel, convErr := releaseFromCatalogRow(gen.CatalogRelease{
			ID:                row.ID,
			Name:              row.Name,
			MenderReleaseName: row.MenderReleaseName,
			Description:       row.Description,
			Changelog:         row.Changelog,
			DeviceTypes:       row.DeviceTypes,
			CreatedAt:         row.CreatedAt,
			UpdatedAt:         row.UpdatedAt,
		})
		if convErr != nil {
			return nil, convErr
		}
		out = append(out, rel)
	}
	return out, nil
}

func (r *CatalogRepository) ListCatalogsForRelease(ctx context.Context, releaseID uuid.UUID) ([]catalog.Catalog, error) {
	rows, err := r.q().ListCatalogsForRelease(ctx, releaseID)
	if err != nil {
		return nil, fmt.Errorf("list catalogs for release: %w", err)
	}
	out := make([]catalog.Catalog, 0, len(rows))
	for _, row := range rows {
		out = append(out, catalogFromRow(row))
	}
	return out, nil
}

// --- Subscriptions ----------------------------------------------------------

func (r *CatalogRepository) AddSubscriber(ctx context.Context, catalogID, userID uuid.UUID, subscribedBy *uuid.UUID) error {
	err := r.q().AddCatalogSubscriber(ctx, gen.AddCatalogSubscriberParams{
		CatalogID:    catalogID,
		UserID:       userID,
		SubscribedBy: subscribedBy,
	})
	if err != nil {
		return fmt.Errorf("add catalog subscriber: %w", err)
	}
	return nil
}

func (r *CatalogRepository) RemoveSubscriber(ctx context.Context, catalogID, userID uuid.UUID) error {
	rows, err := r.q().RemoveCatalogSubscriber(ctx, gen.RemoveCatalogSubscriberParams{
		CatalogID: catalogID,
		UserID:    userID,
	})
	if err != nil {
		return fmt.Errorf("remove catalog subscriber: %w", err)
	}
	if rows == 0 {
		return catalog.ErrNotSubscribed
	}
	return nil
}

func (r *CatalogRepository) ListSubscribers(ctx context.Context, catalogID uuid.UUID) ([]catalog.Subscriber, error) {
	rows, err := r.q().ListCatalogSubscribers(ctx, catalogID)
	if err != nil {
		return nil, fmt.Errorf("list catalog subscribers: %w", err)
	}
	out := make([]catalog.Subscriber, 0, len(rows))
	for _, row := range rows {
		out = append(out, catalog.Subscriber{
			UserID:       row.ID,
			Email:        row.Email,
			DisplayName:  row.DisplayName,
			Role:         row.Role,
			SubscribedAt: row.SubscribedAt.Time,
		})
	}
	return out, nil
}

func (r *CatalogRepository) ListCatalogsForUser(ctx context.Context, userID uuid.UUID) ([]catalog.Catalog, error) {
	rows, err := r.q().ListCatalogsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list catalogs for user: %w", err)
	}
	out := make([]catalog.Catalog, 0, len(rows))
	for _, row := range rows {
		out = append(out, catalogFromRow(row))
	}
	return out, nil
}

// --- helpers ----------------------------------------------------------------

func validateRelease(r catalog.Release) error {
	if l := len(r.Name); l == 0 || l > catalog.MaxNameLength {
		return fmt.Errorf("name length must be 1..%d (got %d)", catalog.MaxNameLength, l)
	}
	if l := len(r.MenderReleaseName); l == 0 || l > catalog.MaxReleaseNameLength {
		return fmt.Errorf("mender_release_name length must be 1..%d (got %d)", catalog.MaxReleaseNameLength, l)
	}
	if l := len(r.Description); l > catalog.MaxDescriptionLength {
		return fmt.Errorf("description exceeds %d chars (got %d)", catalog.MaxDescriptionLength, l)
	}
	if l := len(r.Changelog); l > catalog.MaxChangelogLength {
		return fmt.Errorf("changelog exceeds %d chars (got %d)", catalog.MaxChangelogLength, l)
	}
	return nil
}

func validateCatalog(c catalog.Catalog) error {
	if l := len(c.Name); l == 0 || l > catalog.MaxNameLength {
		return fmt.Errorf("name length must be 1..%d (got %d)", catalog.MaxNameLength, l)
	}
	if l := len(c.Description); l > catalog.MaxDescriptionLength {
		return fmt.Errorf("description exceeds %d chars (got %d)", catalog.MaxDescriptionLength, l)
	}
	return nil
}

func stringSliceOrEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func releaseFromCatalogRow(g gen.CatalogRelease) (catalog.Release, error) {
	out := catalog.Release{
		ID:                g.ID,
		Name:              g.Name,
		MenderReleaseName: g.MenderReleaseName,
		Description:       g.Description,
		Changelog:         g.Changelog,
		DeviceTypes:       []string{},
		CreatedAt:         g.CreatedAt.Time,
		UpdatedAt:         g.UpdatedAt.Time,
	}
	if len(g.DeviceTypes) > 0 {
		if err := json.Unmarshal(g.DeviceTypes, &out.DeviceTypes); err != nil {
			return catalog.Release{}, fmt.Errorf("unmarshalling device_types: %w", err)
		}
	}
	return out, nil
}

func catalogFromRow(g gen.Catalog) catalog.Catalog {
	return catalog.Catalog{
		ID:          g.ID,
		Name:        g.Name,
		Description: g.Description,
		Visible:     g.Visible,
		CreatedAt:   g.CreatedAt.Time,
		UpdatedAt:   g.UpdatedAt.Time,
	}
}

func paginateReleases(rows []gen.CatalogRelease, pageSize int) (pagination.Page[catalog.Release], error) {
	more := len(rows) > pageSize
	if more {
		rows = rows[:pageSize]
	}
	items := make([]catalog.Release, 0, len(rows))
	for _, row := range rows {
		rel, err := releaseFromCatalogRow(row)
		if err != nil {
			return pagination.Page[catalog.Release]{}, fmt.Errorf("converting catalog row %s: %w", row.ID, err)
		}
		items = append(items, rel)
	}
	page := pagination.Page[catalog.Release]{Items: items}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = EncodeCursor(Cursor{K: last.CreatedAt, I: last.ID})
	}
	return page, nil
}

// mapCatalogReleaseErr translates the unique-constraint violation we
// care about (mender_release_name) into the domain error.
func mapCatalogReleaseErr(err error) error {
	msg := err.Error()
	if strings.Contains(msg, "uq_catalog_releases_mender_release_name") {
		return catalog.ErrAlreadyExists
	}
	return fmt.Errorf("create catalog release: %w", err)
}

func mapCatalogNameErr(err error) error {
	msg := err.Error()
	if strings.Contains(msg, "uq_catalogs_name") {
		return catalog.ErrAlreadyExists
	}
	return fmt.Errorf("catalog: %w", err)
}
