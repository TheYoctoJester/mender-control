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

	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

type ChannelRepository struct {
	pool *pgxpool.Pool
}

func NewChannelRepository(pool *pgxpool.Pool) *ChannelRepository {
	return &ChannelRepository{pool: pool}
}

func (r *ChannelRepository) q() *gen.Queries { return gen.New(r.pool) }

// --- Listings ---------------------------------------------------------------

func (r *ChannelRepository) GetListing(ctx context.Context, id uuid.UUID) (channel.Listing, error) {
	row, err := r.q().GetListing(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return channel.Listing{}, channel.ErrNotFound
		}
		return channel.Listing{}, fmt.Errorf("get listing: %w", err)
	}
	return listingFromRow(row)
}

func (r *ChannelRepository) GetListingByMenderReleaseName(ctx context.Context, name string) (channel.Listing, error) {
	row, err := r.q().GetListingByMenderReleaseName(ctx, name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return channel.Listing{}, channel.ErrNotFound
		}
		return channel.Listing{}, fmt.Errorf("get listing by name: %w", err)
	}
	return listingFromRow(row)
}

func (r *ChannelRepository) CreateListing(ctx context.Context, l channel.Listing) (channel.Listing, error) {
	if err := validateListing(l); err != nil {
		return channel.Listing{}, err
	}
	dt, err := json.Marshal(stringSliceOrEmpty(l.DeviceTypes))
	if err != nil {
		return channel.Listing{}, fmt.Errorf("marshalling device_types: %w", err)
	}
	now := time.Now().UTC()
	if l.CreatedAt.IsZero() {
		l.CreatedAt = now
	}
	row, err := r.q().CreateListing(ctx, gen.CreateListingParams{
		Name:              l.Name,
		MenderReleaseName: l.MenderReleaseName,
		Description:       l.Description,
		Changelog:         l.Changelog,
		DeviceTypes:       dt,
		CreatedAt:         toTimestamptz(l.CreatedAt),
		UpdatedAt:         toTimestamptz(now),
	})
	if err != nil {
		return channel.Listing{}, mapListingErr(err)
	}
	return listingFromRow(row)
}

func (r *ChannelRepository) UpdateListing(ctx context.Context, l channel.Listing) (channel.Listing, error) {
	if err := validateListing(l); err != nil {
		return channel.Listing{}, err
	}
	dt, err := json.Marshal(stringSliceOrEmpty(l.DeviceTypes))
	if err != nil {
		return channel.Listing{}, fmt.Errorf("marshalling device_types: %w", err)
	}
	row, err := r.q().UpdateListing(ctx, gen.UpdateListingParams{
		ID:           l.ID,
		Name:         l.Name,
		Description:  l.Description,
		Changelog:    l.Changelog,
		DeviceTypes:  dt,
		UpdatedAt:    toTimestamptz(time.Now().UTC()),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return channel.Listing{}, channel.ErrNotFound
		}
		return channel.Listing{}, fmt.Errorf("update listing: %w", err)
	}
	return listingFromRow(row)
}

func (r *ChannelRepository) DeleteListing(ctx context.Context, id uuid.UUID) error {
	rows, err := r.q().DeleteListing(ctx, id)
	if err != nil {
		return fmt.Errorf("delete listing: %w", err)
	}
	if rows == 0 {
		return channel.ErrNotFound
	}
	return nil
}

func (r *ChannelRepository) ListListings(ctx context.Context, filter channel.ListingListFilter) (pagination.Page[channel.Listing], error) {
	pr := filter.PageRequest.Normalized()
	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[channel.Listing]{}, err
	}
	params := gen.ListListingsParams{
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
	rows, err := r.q().ListListings(ctx, params)
	if err != nil {
		return pagination.Page[channel.Listing]{}, fmt.Errorf("list listings: %w", err)
	}
	return paginateListings(rows, pr.PageSize)
}

func (r *ChannelRepository) ListListingsForEndUser(ctx context.Context, ownerID uuid.UUID, filter channel.ListingListFilter) (pagination.Page[channel.Listing], error) {
	pr := filter.PageRequest.Normalized()
	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[channel.Listing]{}, err
	}
	params := gen.ListEndUserListingsParams{
		OwnerID:  ownerID,
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec
	}
	if !cursor.K.IsZero() {
		params.CursorCreatedAt = toTimestamptz(cursor.K)
		id := cursor.I
		params.CursorID = &id
	}
	rows, err := r.q().ListEndUserListings(ctx, params)
	if err != nil {
		return pagination.Page[channel.Listing]{}, fmt.Errorf("list end-user listings: %w", err)
	}
	out := make([]gen.Listing, 0, len(rows))
	for _, row := range rows {
		out = append(out, gen.Listing{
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
	return paginateListings(out, pr.PageSize)
}

func (r *ChannelRepository) IsListingVisibleToUser(ctx context.Context, listingID, userID uuid.UUID) (bool, error) {
	v, err := r.q().IsListingVisibleToUser(ctx, gen.IsListingVisibleToUserParams{
		ListingID: listingID,
		UserID:    userID,
	})
	if err != nil {
		return false, fmt.Errorf("check listing visibility: %w", err)
	}
	return v, nil
}

// --- Channels ---------------------------------------------------------------

func (r *ChannelRepository) GetChannel(ctx context.Context, id uuid.UUID) (channel.Channel, error) {
	row, err := r.q().GetChannel(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return channel.Channel{}, channel.ErrNotFound
		}
		return channel.Channel{}, fmt.Errorf("get channel: %w", err)
	}
	return channelFromRow(row), nil
}

func (r *ChannelRepository) CreateChannel(ctx context.Context, c channel.Channel) (channel.Channel, error) {
	if err := validateChannel(c); err != nil {
		return channel.Channel{}, err
	}
	row, err := r.q().CreateChannel(ctx, gen.CreateChannelParams{
		Name:        c.Name,
		Description: c.Description,
		Visible:     c.Visible,
	})
	if err != nil {
		return channel.Channel{}, mapChannelNameErr(err)
	}
	return channelFromRow(row), nil
}

func (r *ChannelRepository) UpdateChannel(ctx context.Context, c channel.Channel) (channel.Channel, error) {
	if err := validateChannel(c); err != nil {
		return channel.Channel{}, err
	}
	row, err := r.q().UpdateChannel(ctx, gen.UpdateChannelParams{
		ID:          c.ID,
		Name:        c.Name,
		Description: c.Description,
		Visible:     c.Visible,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return channel.Channel{}, channel.ErrNotFound
		}
		return channel.Channel{}, mapChannelNameErr(err)
	}
	return channelFromRow(row), nil
}

func (r *ChannelRepository) DeleteChannel(ctx context.Context, id uuid.UUID) error {
	rows, err := r.q().DeleteChannel(ctx, id)
	if err != nil {
		return fmt.Errorf("delete channel: %w", err)
	}
	if rows == 0 {
		return channel.ErrNotFound
	}
	return nil
}

func (r *ChannelRepository) ListChannels(ctx context.Context, filter channel.ChannelListFilter) ([]channel.Channel, error) {
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 200
	}
	params := gen.ListChannelsParams{
		PageSize: int32(pageSize), //nolint:gosec
	}
	if filter.Search != "" {
		s := filter.Search
		params.Search = &s
	}
	rows, err := r.q().ListChannels(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	out := make([]channel.Channel, 0, len(rows))
	for _, row := range rows {
		out = append(out, channelFromRow(row))
	}
	return out, nil
}

// --- Channel ↔ Listing -----------------------------------------------------

func (r *ChannelRepository) AttachListing(ctx context.Context, channelID, listingID uuid.UUID, addedBy *uuid.UUID) error {
	err := r.q().AttachListingToChannel(ctx, gen.AttachListingToChannelParams{
		ChannelID: channelID,
		ListingID: listingID,
		AddedBy:   addedBy,
	})
	if err != nil {
		return fmt.Errorf("attach listing to channel: %w", err)
	}
	return nil
}

func (r *ChannelRepository) DetachListing(ctx context.Context, channelID, listingID uuid.UUID) error {
	rows, err := r.q().DetachListingFromChannel(ctx, gen.DetachListingFromChannelParams{
		ChannelID: channelID,
		ListingID: listingID,
	})
	if err != nil {
		return fmt.Errorf("detach listing from channel: %w", err)
	}
	if rows == 0 {
		return channel.ErrNotAttached
	}
	return nil
}

func (r *ChannelRepository) ListChannelListings(ctx context.Context, channelID uuid.UUID) ([]channel.Listing, error) {
	rows, err := r.q().ListChannelListings(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("list channel listings: %w", err)
	}
	out := make([]channel.Listing, 0, len(rows))
	for _, row := range rows {
		l, convErr := listingFromRow(gen.Listing{
			ID:                row.ID,
			Name:              row.Name,
			MenderReleaseName: row.MenderReleaseName,
			Description:       row.Description,
			Changelog:         row.Changelog,
			DeviceTypes:       row.DeviceTypes,
			CreatedAt:         row.CreatedAt,
			UpdatedAt:         row.UpdatedAt,
			ImageID:           row.ImageID,
		})
		if convErr != nil {
			return nil, convErr
		}
		out = append(out, l)
	}
	return out, nil
}

func (r *ChannelRepository) ListChannelsForListing(ctx context.Context, listingID uuid.UUID) ([]channel.Channel, error) {
	rows, err := r.q().ListChannelsForListing(ctx, listingID)
	if err != nil {
		return nil, fmt.Errorf("list channels for listing: %w", err)
	}
	out := make([]channel.Channel, 0, len(rows))
	for _, row := range rows {
		out = append(out, channelFromRow(row))
	}
	return out, nil
}

// --- Subscriptions ----------------------------------------------------------

func (r *ChannelRepository) AddSubscriber(ctx context.Context, channelID, userID uuid.UUID, subscribedBy *uuid.UUID) error {
	err := r.q().AddChannelSubscriber(ctx, gen.AddChannelSubscriberParams{
		ChannelID:    channelID,
		UserID:       userID,
		SubscribedBy: subscribedBy,
	})
	if err != nil {
		return fmt.Errorf("add channel subscriber: %w", err)
	}
	return nil
}

func (r *ChannelRepository) RemoveSubscriber(ctx context.Context, channelID, userID uuid.UUID) error {
	rows, err := r.q().RemoveChannelSubscriber(ctx, gen.RemoveChannelSubscriberParams{
		ChannelID: channelID,
		UserID:    userID,
	})
	if err != nil {
		return fmt.Errorf("remove channel subscriber: %w", err)
	}
	if rows == 0 {
		return channel.ErrNotSubscribed
	}
	return nil
}

func (r *ChannelRepository) ListSubscribers(ctx context.Context, channelID uuid.UUID) ([]channel.Subscriber, error) {
	rows, err := r.q().ListChannelSubscribers(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("list channel subscribers: %w", err)
	}
	out := make([]channel.Subscriber, 0, len(rows))
	for _, row := range rows {
		out = append(out, channel.Subscriber{
			UserID:       row.ID,
			Email:        row.Email,
			DisplayName:  row.DisplayName,
			Role:         row.Role,
			SubscribedAt: row.SubscribedAt.Time,
		})
	}
	return out, nil
}

func (r *ChannelRepository) ListChannelsForUser(ctx context.Context, userID uuid.UUID) ([]channel.Channel, error) {
	rows, err := r.q().ListChannelsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list channels for user: %w", err)
	}
	out := make([]channel.Channel, 0, len(rows))
	for _, row := range rows {
		out = append(out, channelFromRow(row))
	}
	return out, nil
}

// --- Organization subscriptions --------------------------------------------

func (r *ChannelRepository) AddOrgSubscriber(ctx context.Context, channelID, orgID uuid.UUID, subscribedBy *uuid.UUID) error {
	err := r.q().AddChannelOrgSubscriber(ctx, gen.AddChannelOrgSubscriberParams{
		ChannelID:      channelID,
		OrganizationID: orgID,
		SubscribedBy:   subscribedBy,
	})
	if err != nil {
		return fmt.Errorf("add channel org subscriber: %w", err)
	}
	return nil
}

func (r *ChannelRepository) RemoveOrgSubscriber(ctx context.Context, channelID, orgID uuid.UUID) error {
	rows, err := r.q().RemoveChannelOrgSubscriber(ctx, gen.RemoveChannelOrgSubscriberParams{
		ChannelID:      channelID,
		OrganizationID: orgID,
	})
	if err != nil {
		return fmt.Errorf("remove channel org subscriber: %w", err)
	}
	if rows == 0 {
		return channel.ErrOrgNotSubscribed
	}
	return nil
}

func (r *ChannelRepository) ListOrgSubscribers(ctx context.Context, channelID uuid.UUID) ([]channel.OrgSubscriber, error) {
	rows, err := r.q().ListChannelOrgSubscribers(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("list channel org subscribers: %w", err)
	}
	out := make([]channel.OrgSubscriber, 0, len(rows))
	for _, row := range rows {
		out = append(out, channel.OrgSubscriber{
			OrganizationID: row.ID,
			Name:           row.Name,
			Description:    row.Description,
			SubscribedAt:   row.SubscribedAt.Time,
		})
	}
	return out, nil
}

func (r *ChannelRepository) ListChannelsForEndUser(ctx context.Context, userID uuid.UUID) ([]channel.Channel, error) {
	rows, err := r.q().ListEndUserChannels(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list end-user channels: %w", err)
	}
	out := make([]channel.Channel, 0, len(rows))
	for _, row := range rows {
		out = append(out, channelFromRow(row))
	}
	return out, nil
}

func (r *ChannelRepository) ListChannelListingsForEndUser(ctx context.Context, userID, channelID uuid.UUID) ([]channel.Listing, error) {
	rows, err := r.q().ListEndUserChannelListings(ctx, gen.ListEndUserChannelListingsParams{
		OwnerID:   userID,
		ChannelID: channelID,
	})
	if err != nil {
		return nil, fmt.Errorf("list end-user channel listings: %w", err)
	}
	out := make([]channel.Listing, 0, len(rows))
	for _, row := range rows {
		l, convErr := listingFromRow(row)
		if convErr != nil {
			return nil, convErr
		}
		out = append(out, l)
	}
	return out, nil
}

// --- helpers ----------------------------------------------------------------

func validateListing(l channel.Listing) error {
	if n := len(l.Name); n == 0 || n > channel.MaxNameLength {
		return fmt.Errorf("name length must be 1..%d (got %d)", channel.MaxNameLength, n)
	}
	if n := len(l.MenderReleaseName); n == 0 || n > channel.MaxReleaseNameLength {
		return fmt.Errorf("mender_release_name length must be 1..%d (got %d)", channel.MaxReleaseNameLength, n)
	}
	if n := len(l.Description); n > channel.MaxDescriptionLength {
		return fmt.Errorf("description exceeds %d chars (got %d)", channel.MaxDescriptionLength, n)
	}
	if n := len(l.Changelog); n > channel.MaxChangelogLength {
		return fmt.Errorf("changelog exceeds %d chars (got %d)", channel.MaxChangelogLength, n)
	}
	return nil
}

func validateChannel(c channel.Channel) error {
	if n := len(c.Name); n == 0 || n > channel.MaxNameLength {
		return fmt.Errorf("name length must be 1..%d (got %d)", channel.MaxNameLength, n)
	}
	if n := len(c.Description); n > channel.MaxDescriptionLength {
		return fmt.Errorf("description exceeds %d chars (got %d)", channel.MaxDescriptionLength, n)
	}
	return nil
}

func stringSliceOrEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func listingFromRow(g gen.Listing) (channel.Listing, error) {
	out := channel.Listing{
		ID:                g.ID,
		Name:              g.Name,
		MenderReleaseName: g.MenderReleaseName,
		Description:       g.Description,
		Changelog:         g.Changelog,
		DeviceTypes:       []string{},
		CreatedAt:         g.CreatedAt.Time,
		UpdatedAt:         g.UpdatedAt.Time,
		ImageID:           cloneUUIDPtr(g.ImageID),
	}
	if len(g.DeviceTypes) > 0 {
		if err := json.Unmarshal(g.DeviceTypes, &out.DeviceTypes); err != nil {
			return channel.Listing{}, fmt.Errorf("unmarshalling device_types: %w", err)
		}
	}
	return out, nil
}

func channelFromRow(g gen.Channel) channel.Channel {
	return channel.Channel{
		ID:          g.ID,
		Name:        g.Name,
		Description: g.Description,
		Visible:     g.Visible,
		CreatedAt:   g.CreatedAt.Time,
		UpdatedAt:   g.UpdatedAt.Time,
		ImageID:     cloneUUIDPtr(g.ImageID),
	}
}

func paginateListings(rows []gen.Listing, pageSize int) (pagination.Page[channel.Listing], error) {
	more := len(rows) > pageSize
	if more {
		rows = rows[:pageSize]
	}
	items := make([]channel.Listing, 0, len(rows))
	for _, row := range rows {
		l, err := listingFromRow(row)
		if err != nil {
			return pagination.Page[channel.Listing]{}, fmt.Errorf("converting listing row %s: %w", row.ID, err)
		}
		items = append(items, l)
	}
	page := pagination.Page[channel.Listing]{Items: items}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = EncodeCursor(Cursor{K: last.CreatedAt, I: last.ID})
	}
	return page, nil
}

func mapListingErr(err error) error {
	if strings.Contains(err.Error(), "uq_listings_mender_release_name") {
		return channel.ErrAlreadyExists
	}
	return fmt.Errorf("create listing: %w", err)
}

func mapChannelNameErr(err error) error {
	if strings.Contains(err.Error(), "uq_channels_name") {
		return channel.ErrAlreadyExists
	}
	return fmt.Errorf("channel: %w", err)
}
