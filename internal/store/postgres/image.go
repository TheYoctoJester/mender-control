package postgres

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	domimage "github.com/TheYoctoJester/mender-control/internal/domain/image"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// ImageRepository implements image.Repository against PostgreSQL.
type ImageRepository struct {
	pool *pgxpool.Pool
}

func NewImageRepository(pool *pgxpool.Pool) *ImageRepository {
	return &ImageRepository{pool: pool}
}

func (r *ImageRepository) q() *gen.Queries { return gen.New(r.pool) }

// Upsert returns the existing row when the same SHA256 is already on
// file, otherwise inserts a new one. On a concurrent race where two
// callers insert the same bytes, the loser hits the 23505 unique
// violation on sha256 and we re-Get the canonical row.
func (r *ImageRepository) Upsert(ctx context.Context, in domimage.NewInput) (domimage.Image, error) {
	if existing, err := r.q().GetUploadedImageBySHA256(ctx, in.SHA256); err == nil {
		return imageFromRow(existing), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return domimage.Image{}, fmt.Errorf("lookup image by sha256: %w", err)
	}

	// The columns are int32; reject anything that would overflow on the
	// conversion. Uploaded images are bounded well below these limits by
	// imageio, so this only fires on corrupt/hostile input.
	if in.SizeBytes < 0 || in.SizeBytes > math.MaxInt32 ||
		in.Width < 0 || in.Width > math.MaxInt32 ||
		in.Height < 0 || in.Height > math.MaxInt32 {
		return domimage.Image{}, fmt.Errorf("image metadata out of range: size=%d width=%d height=%d",
			in.SizeBytes, in.Width, in.Height)
	}

	row, err := r.q().InsertUploadedImage(ctx, gen.InsertUploadedImageParams{
		Mime:      in.MIME,
		Bytes:     in.Bytes,
		SizeBytes: int32(in.SizeBytes), //nolint:gosec // bounds-checked above
		Width:     int32(in.Width),     //nolint:gosec // bounds-checked above
		Height:    int32(in.Height),    //nolint:gosec // bounds-checked above
		Sha256:    in.SHA256,
		CreatedBy: in.CreatedBy,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			// Lost the race; the row exists now.
			existing, gErr := r.q().GetUploadedImageBySHA256(ctx, in.SHA256)
			if gErr != nil {
				return domimage.Image{}, fmt.Errorf("post-conflict reread: %w", gErr)
			}
			return imageFromRow(existing), nil
		}
		return domimage.Image{}, fmt.Errorf("insert image: %w", err)
	}
	return imageFromRow(row), nil
}

func (r *ImageRepository) Get(ctx context.Context, id uuid.UUID) (domimage.Image, error) {
	row, err := r.q().GetUploadedImage(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domimage.Image{}, domimage.ErrNotFound
		}
		return domimage.Image{}, fmt.Errorf("get image: %w", err)
	}
	return imageFromRow(row), nil
}

func (r *ImageRepository) GetMeta(ctx context.Context, id uuid.UUID) (domimage.Meta, error) {
	row, err := r.q().GetUploadedImageMeta(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domimage.Meta{}, domimage.ErrNotFound
		}
		return domimage.Meta{}, fmt.Errorf("get image meta: %w", err)
	}
	return domimage.Meta{
		ID:        row.ID,
		MIME:      row.Mime,
		SizeBytes: int(row.SizeBytes),
		Width:     int(row.Width),
		Height:    int(row.Height),
		SHA256:    row.Sha256,
		CreatedAt: row.CreatedAt.Time,
	}, nil
}

// --- entity setters --------------------------------------------------------
//
// These live here rather than on each per-entity repository so that
// the image-handlers package can wire them up without touching every
// existing repo. The setters are intentionally narrow: they only
// touch image_id + updated_at and never bump other columns.

func (r *ImageRepository) SetOrganizationImage(ctx context.Context, orgID uuid.UUID, imageID *uuid.UUID) error {
	return r.q().SetOrganizationImage(ctx, gen.SetOrganizationImageParams{ID: orgID, ImageID: imageID})
}

func (r *ImageRepository) SetDeviceImage(ctx context.Context, deviceID uuid.UUID, imageID *uuid.UUID) error {
	return r.q().SetDeviceImage(ctx, gen.SetDeviceImageParams{ID: deviceID, ImageID: imageID})
}

func (r *ImageRepository) SetChannelImage(ctx context.Context, channelID uuid.UUID, imageID *uuid.UUID) error {
	return r.q().SetChannelImage(ctx, gen.SetChannelImageParams{ID: channelID, ImageID: imageID})
}

func (r *ImageRepository) SetListingImage(ctx context.Context, listingID uuid.UUID, imageID *uuid.UUID) error {
	return r.q().SetListingImage(ctx, gen.SetListingImageParams{ID: listingID, ImageID: imageID})
}

func imageFromRow(row gen.UploadedImage) domimage.Image {
	return domimage.Image{
		ID:        row.ID,
		MIME:      row.Mime,
		Bytes:     row.Bytes,
		SizeBytes: int(row.SizeBytes),
		Width:     int(row.Width),
		Height:    int(row.Height),
		SHA256:    row.Sha256,
		CreatedAt: row.CreatedAt.Time,
		CreatedBy: row.CreatedBy,
	}
}
