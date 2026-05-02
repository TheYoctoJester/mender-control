//go:build integration

package postgres

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
)

func newRelease(name, releaseName string, deviceTypes []string) channel.Listing {
	return channel.Listing{
		Name:              name,
		MenderReleaseName: releaseName,
		Description:       "desc",
		Changelog:         "log",
		DeviceTypes:       deviceTypes,
	}
}

func TestCatalogRepository_ReleaseRoundTrip(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewChannelRepository(pool)

	created, err := repo.CreateListing(t.Context(), newRelease("WidgetOS 3.2.1", "widgetos-3.2.1", []string{"raspberrypi4"}))
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	if created.ID == uuid.Nil {
		t.Errorf("CreateRelease returned zero ID")
	}

	got, err := repo.GetListing(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("GetRelease: %v", err)
	}
	if got.Name != created.Name || got.MenderReleaseName != created.MenderReleaseName {
		t.Errorf("round-trip mismatch: %+v vs %+v", got, created)
	}
}

func TestCatalogRepository_DuplicateReleaseName(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewChannelRepository(pool)

	if _, err := repo.CreateListing(t.Context(), newRelease("First", "rel-1", nil)); err != nil {
		t.Fatalf("first CreateRelease: %v", err)
	}
	_, err := repo.CreateListing(t.Context(), newRelease("Second", "rel-1", nil))
	if !errors.Is(err, channel.ErrAlreadyExists) {
		t.Errorf("want ErrAlreadyExists, got %v", err)
	}
}

func TestCatalogRepository_CatalogCRUD(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewChannelRepository(pool)

	c, err := repo.CreateChannel(t.Context(), channel.Channel{
		Name: "Industrial", Description: "Sensors et al.", Visible: true,
	})
	if err != nil {
		t.Fatalf("CreateCatalog: %v", err)
	}
	if c.ID == uuid.Nil {
		t.Errorf("CreateCatalog returned zero ID")
	}

	c.Name = "Industrial v2"
	c.Visible = false
	if _, uErr := repo.UpdateChannel(t.Context(), c); uErr != nil {
		t.Fatalf("UpdateCatalog: %v", uErr)
	}

	all, err := repo.ListChannels(t.Context(), channel.ChannelListFilter{PageSize: 10})
	if err != nil {
		t.Fatalf("ListCatalogs: %v", err)
	}
	if len(all) != 1 || all[0].Name != "Industrial v2" {
		t.Errorf("unexpected catalogs: %+v", all)
	}

	if err := repo.DeleteChannel(t.Context(), c.ID); err != nil {
		t.Fatalf("DeleteCatalog: %v", err)
	}
	if _, err := repo.GetChannel(t.Context(), c.ID); !errors.Is(err, channel.ErrNotFound) {
		t.Errorf("post-Delete GetCatalog: want ErrNotFound, got %v", err)
	}
}

func TestCatalogRepository_DuplicateCatalogName(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewChannelRepository(pool)

	if _, err := repo.CreateChannel(t.Context(), channel.Channel{Name: "Industrial", Visible: true}); err != nil {
		t.Fatalf("first: %v", err)
	}
	_, err := repo.CreateChannel(t.Context(), channel.Channel{Name: "Industrial"})
	if !errors.Is(err, channel.ErrAlreadyExists) {
		t.Errorf("want ErrAlreadyExists, got %v", err)
	}
}

func TestCatalogRepository_MembershipAndVisibility(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewChannelRepository(pool)

	admin := seedAdmin(t, pool, "admin@example.com")
	alice := seedEndUser(t, pool, "alice@example.com")

	rel, err := repo.CreateListing(t.Context(), newRelease("WidgetOS", "widgetos-1", []string{"tester"}))
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	cat, err := repo.CreateChannel(t.Context(), channel.Channel{Name: "Industrial", Visible: true})
	if err != nil {
		t.Fatalf("CreateCatalog: %v", err)
	}

	// Membership and subscription gates: alice should not see it
	// until both are in place AND the catalog stays visible.
	visible, err := repo.IsListingVisibleToUser(t.Context(), rel.ID, alice.ID)
	if err != nil {
		t.Fatalf("IsReleaseVisibleToUser: %v", err)
	}
	if visible {
		t.Errorf("expected not visible before membership/subscription")
	}

	if mErr := repo.AttachListing(t.Context(), cat.ID, rel.ID, &admin.ID); mErr != nil {
		t.Fatalf("AddMembership: %v", mErr)
	}
	if sErr := repo.AddSubscriber(t.Context(), cat.ID, alice.ID, &admin.ID); sErr != nil {
		t.Fatalf("AddSubscriber: %v", sErr)
	}
	visible, err = repo.IsListingVisibleToUser(t.Context(), rel.ID, alice.ID)
	if err != nil {
		t.Fatalf("IsReleaseVisibleToUser after wiring: %v", err)
	}
	if !visible {
		t.Errorf("expected visible after membership+subscription")
	}

	// Hiding the catalog kills visibility.
	cat.Visible = false
	if _, uErr := repo.UpdateChannel(t.Context(), cat); uErr != nil {
		t.Fatalf("UpdateCatalog: %v", uErr)
	}
	visible, err = repo.IsListingVisibleToUser(t.Context(), rel.ID, alice.ID)
	if err != nil {
		t.Fatalf("IsReleaseVisibleToUser after hide: %v", err)
	}
	if visible {
		t.Errorf("expected not visible after catalog hidden")
	}
}
