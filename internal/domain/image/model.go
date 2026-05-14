// Package image owns the UploadedImage domain entity and the
// repository contract used by the API handlers.
//
// Bytes are stored verbatim as they leave internal/imageio (always
// re-encoded PNG). The Repository's Upsert is dedup-aware: identical
// bytes hash to the same SHA256 and the existing row is returned
// rather than inserting a duplicate.
package image

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound = errors.New("image: not found")
)

// Image is a single uploaded asset.
type Image struct {
	ID        uuid.UUID
	MIME      string
	Bytes     []byte
	SizeBytes int
	Width     int
	Height    int
	SHA256    []byte
	CreatedAt time.Time
	CreatedBy *uuid.UUID
}

// Meta is the metadata-only view used by HEAD/ETag short-circuits.
// Bytes are not loaded.
type Meta struct {
	ID        uuid.UUID
	MIME      string
	SizeBytes int
	Width     int
	Height    int
	SHA256    []byte
	CreatedAt time.Time
}

// NewInput is what callers hand to Upsert. CreatedBy is optional —
// nil means the upload was anonymous / system-originated.
type NewInput struct {
	MIME      string
	Bytes     []byte
	SizeBytes int
	Width     int
	Height    int
	SHA256    []byte
	CreatedBy *uuid.UUID
}

// Repository is the persistence contract.
type Repository interface {
	// Upsert returns the existing row if an image with the same
	// SHA256 already exists; otherwise inserts a new row. Always
	// returns the canonical Image (with id, created_at populated).
	Upsert(ctx context.Context, in NewInput) (Image, error)

	// Get fetches an image (bytes included) by id.
	Get(ctx context.Context, id uuid.UUID) (Image, error)

	// GetMeta fetches metadata only (no bytes).
	GetMeta(ctx context.Context, id uuid.UUID) (Meta, error)
}
