//go:build test || integration

package image

import (
	"bytes"
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Fake is an in-memory Repository plus entity-image setters for
// unit/integration tests. Mirrors the postgres ImageRepository
// surface: dedup by sha256 on Upsert, simple Get by id, plus per-
// entity image_id setters that record the most recently assigned id
// per entity.
type Fake struct {
	mu     sync.Mutex
	images []Image
	orgs   map[uuid.UUID]*uuid.UUID
	devs   map[uuid.UUID]*uuid.UUID
	chs    map[uuid.UUID]*uuid.UUID
	lstgs  map[uuid.UUID]*uuid.UUID
}

func NewFake() *Fake {
	return &Fake{
		orgs:  map[uuid.UUID]*uuid.UUID{},
		devs:  map[uuid.UUID]*uuid.UUID{},
		chs:   map[uuid.UUID]*uuid.UUID{},
		lstgs: map[uuid.UUID]*uuid.UUID{},
	}
}

func (f *Fake) Upsert(_ context.Context, in NewInput) (Image, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ex := range f.images {
		if bytes.Equal(ex.SHA256, in.SHA256) {
			return ex, nil
		}
	}
	img := Image{
		ID:        uuid.New(),
		MIME:      in.MIME,
		Bytes:     append([]byte(nil), in.Bytes...),
		SizeBytes: in.SizeBytes,
		Width:     in.Width,
		Height:    in.Height,
		SHA256:    append([]byte(nil), in.SHA256...),
		CreatedAt: time.Now().UTC(),
		CreatedBy: in.CreatedBy,
	}
	f.images = append(f.images, img)
	return img, nil
}

func (f *Fake) Get(_ context.Context, id uuid.UUID) (Image, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ex := range f.images {
		if ex.ID == id {
			return ex, nil
		}
	}
	return Image{}, ErrNotFound
}

func (f *Fake) GetMeta(_ context.Context, id uuid.UUID) (Meta, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ex := range f.images {
		if ex.ID == id {
			return Meta{
				ID:        ex.ID,
				MIME:      ex.MIME,
				SizeBytes: ex.SizeBytes,
				Width:     ex.Width,
				Height:    ex.Height,
				SHA256:    ex.SHA256,
				CreatedAt: ex.CreatedAt,
			}, nil
		}
	}
	return Meta{}, ErrNotFound
}

func (f *Fake) SetOrganizationImage(_ context.Context, orgID uuid.UUID, imageID *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if imageID == nil {
		delete(f.orgs, orgID)
		return nil
	}
	id := *imageID
	f.orgs[orgID] = &id
	return nil
}

func (f *Fake) SetDeviceImage(_ context.Context, deviceID uuid.UUID, imageID *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if imageID == nil {
		delete(f.devs, deviceID)
		return nil
	}
	id := *imageID
	f.devs[deviceID] = &id
	return nil
}

func (f *Fake) SetChannelImage(_ context.Context, channelID uuid.UUID, imageID *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if imageID == nil {
		delete(f.chs, channelID)
		return nil
	}
	id := *imageID
	f.chs[channelID] = &id
	return nil
}

func (f *Fake) SetListingImage(_ context.Context, listingID uuid.UUID, imageID *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if imageID == nil {
		delete(f.lstgs, listingID)
		return nil
	}
	id := *imageID
	f.lstgs[listingID] = &id
	return nil
}

// OrganizationImage returns the recorded image id (or nil) for an org.
// Test-only helper.
func (f *Fake) OrganizationImage(orgID uuid.UUID) *uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.orgs[orgID]
}

// DeviceImage returns the recorded image id (or nil) for a device.
func (f *Fake) DeviceImage(deviceID uuid.UUID) *uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.devs[deviceID]
}

// ChannelImage returns the recorded image id (or nil) for a channel.
func (f *Fake) ChannelImage(channelID uuid.UUID) *uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.chs[channelID]
}

// ListingImage returns the recorded image id (or nil) for a listing.
func (f *Fake) ListingImage(listingID uuid.UUID) *uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lstgs[listingID]
}
