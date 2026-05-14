//go:build integration

package postgres

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	domimage "github.com/TheYoctoJester/mender-control/internal/domain/image"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
)

func seedImage(t *testing.T, repo *ImageRepository, marker byte) domimage.Image {
	t.Helper()
	// Distinct sha256 per call so concurrent tests don't collide on
	// the unique index. The bytes don't matter for the FK plumbing.
	payload := bytes.Repeat([]byte{marker}, 64)
	h := sha256.Sum256(payload)
	img, err := repo.Upsert(t.Context(), domimage.NewInput{
		MIME:      "image/png",
		Bytes:     payload,
		SizeBytes: len(payload),
		Width:     32,
		Height:    32,
		SHA256:    h[:],
	})
	if err != nil {
		t.Fatalf("upsert image: %v", err)
	}
	return img
}

// TestImageRepository_UpsertDeduplicatesBySHA256 pins the contract
// the image-handlers layer relies on: identical bytes never produce
// a second row, regardless of CreatedBy.
func TestImageRepository_UpsertDeduplicatesBySHA256(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewImageRepository(pool)

	first := seedImage(t, repo, 0xab)
	second := seedImage(t, repo, 0xab)

	if first.ID != second.ID {
		t.Fatalf("expected dedup; first.ID=%s second.ID=%s", first.ID, second.ID)
	}
}

func TestImageRepository_GetReturnsBytes(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewImageRepository(pool)
	src := seedImage(t, repo, 0xcd)

	got, err := repo.Get(t.Context(), src.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !bytes.Equal(got.Bytes, src.Bytes) {
		t.Fatalf("bytes mismatch on read-back")
	}
	if got.Width != src.Width || got.Height != src.Height {
		t.Fatalf("dims mismatch: %dx%d vs %dx%d", got.Width, got.Height, src.Width, src.Height)
	}
}

func TestImageRepository_GetMissingReturnsNotFound(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewImageRepository(pool)

	_, err := repo.Get(t.Context(), uuid.New())
	if !errors.Is(err, domimage.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// TestSetOrganizationImage_SetThenClearRoundTrip covers the
// SET → entity-read → CLEAR cycle that the in-memory image.Fake
// can't exercise (the fake's image-id tracker doesn't propagate
// into the organization.Fake's domain object).
func TestSetOrganizationImage_SetThenClearRoundTrip(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	images := NewImageRepository(pool)
	orgs := NewOrganizationRepository(pool)

	org, err := orgs.CreateOrganization(t.Context(), organization.Organization{Name: "Acme"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	if org.ImageID != nil {
		t.Fatalf("fresh org has non-nil ImageID: %v", *org.ImageID)
	}

	img := seedImage(t, images, 0x10)
	if err := images.SetOrganizationImage(t.Context(), org.ID, &img.ID); err != nil {
		t.Fatalf("set org image: %v", err)
	}

	got, err := orgs.GetOrganization(t.Context(), org.ID)
	if err != nil {
		t.Fatalf("get org: %v", err)
	}
	if got.ImageID == nil || *got.ImageID != img.ID {
		t.Fatalf("after SET: ImageID = %v, want %v", got.ImageID, img.ID)
	}

	if err := images.SetOrganizationImage(t.Context(), org.ID, nil); err != nil {
		t.Fatalf("clear org image: %v", err)
	}
	got2, err := orgs.GetOrganization(t.Context(), org.ID)
	if err != nil {
		t.Fatalf("get org (after clear): %v", err)
	}
	if got2.ImageID != nil {
		t.Fatalf("after CLEAR: ImageID = %v, want nil", *got2.ImageID)
	}
}

func TestSetDeviceImage_SetThenClearRoundTrip(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	images := NewImageRepository(pool)
	devices := NewDeviceRepository(pool)

	now := time.Now().UTC().Truncate(time.Microsecond)
	dev := device.Device{
		ID:                uuid.New(),
		Name:              "test-dev",
		Status:            device.StatusAccepted,
		DeviceType:        "raspberrypi4",
		LastInventorySync: now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := devices.Upsert(t.Context(), dev); err != nil {
		t.Fatalf("upsert device: %v", err)
	}

	img := seedImage(t, images, 0x20)
	if err := images.SetDeviceImage(t.Context(), dev.ID, &img.ID); err != nil {
		t.Fatalf("set device image: %v", err)
	}
	got, err := devices.Get(t.Context(), dev.ID)
	if err != nil {
		t.Fatalf("get device: %v", err)
	}
	if got.ImageID == nil || *got.ImageID != img.ID {
		t.Fatalf("after SET: ImageID = %v, want %v", got.ImageID, img.ID)
	}

	if err := images.SetDeviceImage(t.Context(), dev.ID, nil); err != nil {
		t.Fatalf("clear: %v", err)
	}
	got2, err := devices.Get(t.Context(), dev.ID)
	if err != nil {
		t.Fatalf("get device (after clear): %v", err)
	}
	if got2.ImageID != nil {
		t.Fatalf("after CLEAR: ImageID = %v, want nil", *got2.ImageID)
	}
}

func TestSetChannelImage_SetThenClearRoundTrip(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	images := NewImageRepository(pool)
	channels := NewChannelRepository(pool)

	ch, err := channels.CreateChannel(t.Context(), channel.Channel{Name: "Stable", Visible: true})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	img := seedImage(t, images, 0x30)

	if err := images.SetChannelImage(t.Context(), ch.ID, &img.ID); err != nil {
		t.Fatalf("set channel image: %v", err)
	}
	got, err := channels.GetChannel(t.Context(), ch.ID)
	if err != nil {
		t.Fatalf("get channel: %v", err)
	}
	if got.ImageID == nil || *got.ImageID != img.ID {
		t.Fatalf("after SET: ImageID = %v, want %v", got.ImageID, img.ID)
	}

	if err := images.SetChannelImage(t.Context(), ch.ID, nil); err != nil {
		t.Fatalf("clear: %v", err)
	}
	got2, err := channels.GetChannel(t.Context(), ch.ID)
	if err != nil {
		t.Fatalf("get channel (after clear): %v", err)
	}
	if got2.ImageID != nil {
		t.Fatalf("after CLEAR: ImageID = %v, want nil", *got2.ImageID)
	}
}

func TestSetListingImage_SetThenClearRoundTrip(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	images := NewImageRepository(pool)
	channels := NewChannelRepository(pool)

	l, err := channels.CreateListing(t.Context(), channel.Listing{
		Name:              "WidgetOS 3.2",
		MenderReleaseName: "widgetos-3.2",
	})
	if err != nil {
		t.Fatalf("create listing: %v", err)
	}
	img := seedImage(t, images, 0x40)

	if err := images.SetListingImage(t.Context(), l.ID, &img.ID); err != nil {
		t.Fatalf("set listing image: %v", err)
	}
	got, err := channels.GetListing(t.Context(), l.ID)
	if err != nil {
		t.Fatalf("get listing: %v", err)
	}
	if got.ImageID == nil || *got.ImageID != img.ID {
		t.Fatalf("after SET: ImageID = %v, want %v", got.ImageID, img.ID)
	}

	if err := images.SetListingImage(t.Context(), l.ID, nil); err != nil {
		t.Fatalf("clear: %v", err)
	}
	got2, err := channels.GetListing(t.Context(), l.ID)
	if err != nil {
		t.Fatalf("get listing (after clear): %v", err)
	}
	if got2.ImageID != nil {
		t.Fatalf("after CLEAR: ImageID = %v, want nil", *got2.ImageID)
	}
}
