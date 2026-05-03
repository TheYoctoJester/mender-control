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

func TestChannelRepository_ListingRoundTrip(t *testing.T) {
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

func TestChannelRepository_DuplicateListingName(t *testing.T) {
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

func TestChannelRepository_ChannelCRUD(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewChannelRepository(pool)

	c, err := repo.CreateChannel(t.Context(), channel.Channel{
		Name: "Industrial", Description: "Sensors et al.", Visible: true,
	})
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	if c.ID == uuid.Nil {
		t.Errorf("CreateChannel returned zero ID")
	}

	c.Name = "Industrial v2"
	c.Visible = false
	if _, uErr := repo.UpdateChannel(t.Context(), c); uErr != nil {
		t.Fatalf("UpdateChannel: %v", uErr)
	}

	all, err := repo.ListChannels(t.Context(), channel.ChannelListFilter{PageSize: 10})
	if err != nil {
		t.Fatalf("ListChannels: %v", err)
	}
	if len(all) != 1 || all[0].Name != "Industrial v2" {
		t.Errorf("unexpected channels: %+v", all)
	}

	if err := repo.DeleteChannel(t.Context(), c.ID); err != nil {
		t.Fatalf("DeleteChannel: %v", err)
	}
	if _, err := repo.GetChannel(t.Context(), c.ID); !errors.Is(err, channel.ErrNotFound) {
		t.Errorf("post-Delete GetChannel: want ErrNotFound, got %v", err)
	}
}

func TestChannelRepository_DuplicateChannelName(t *testing.T) {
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

func TestChannelRepository_ListChannelsForEndUser_VisibilityFilter(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewChannelRepository(pool)

	admin := seedAdmin(t, pool, "admin@example.com")
	alice := seedEndUser(t, pool, "alice@example.com")

	visible, err := repo.CreateChannel(t.Context(), channel.Channel{Name: "Stable", Visible: true})
	if err != nil {
		t.Fatalf("CreateChannel visible: %v", err)
	}
	hidden, err := repo.CreateChannel(t.Context(), channel.Channel{Name: "Hidden", Visible: false})
	if err != nil {
		t.Fatalf("CreateChannel hidden: %v", err)
	}
	for _, c := range []channel.Channel{visible, hidden} {
		if err := repo.AddSubscriber(t.Context(), c.ID, alice.ID, &admin.ID); err != nil {
			t.Fatalf("subscribe %q: %v", c.Name, err)
		}
	}
	got, err := repo.ListChannelsForEndUser(t.Context(), alice.ID)
	if err != nil {
		t.Fatalf("ListChannelsForEndUser: %v", err)
	}
	if len(got) != 1 || got[0].ID != visible.ID {
		t.Errorf("expected only the visible channel, got %+v", got)
	}
}

func TestChannelRepository_ListChannelListingsForEndUser_DeviceTypeOverlap(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewChannelRepository(pool)
	ownerships := NewOwnershipRepository(pool)

	admin := seedAdmin(t, pool, "admin@example.com")
	alice := seedEndUser(t, pool, "alice@example.com")
	dev := seedDevice(t, pool) // device_type = "test-device"

	if _, err := ownerships.Assign(t.Context(), dev.ID, alice.ID, admin.ID, ""); err != nil {
		t.Fatalf("assign: %v", err)
	}

	ch, err := repo.CreateChannel(t.Context(), channel.Channel{Name: "Stable", Visible: true})
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	matching, err := repo.CreateListing(t.Context(), newRelease("Match", "match-1", []string{"test-device"}))
	if err != nil {
		t.Fatalf("CreateListing match: %v", err)
	}
	mismatched, err := repo.CreateListing(t.Context(), newRelease("Other", "other-1", []string{"raspberrypi4"}))
	if err != nil {
		t.Fatalf("CreateListing other: %v", err)
	}
	for _, l := range []channel.Listing{matching, mismatched} {
		if err := repo.AttachListing(t.Context(), ch.ID, l.ID, &admin.ID); err != nil {
			t.Fatalf("attach %q: %v", l.Name, err)
		}
	}

	got, err := repo.ListChannelListingsForEndUser(t.Context(), alice.ID, ch.ID)
	if err != nil {
		t.Fatalf("ListChannelListingsForEndUser: %v", err)
	}
	if len(got) != 1 || got[0].ID != matching.ID {
		t.Errorf("expected only the device-type-matching listing, got %+v", got)
	}

	// A user with no devices gets an empty list, never an error.
	bob := seedEndUser(t, pool, "bob@example.com")
	bobs, err := repo.ListChannelListingsForEndUser(t.Context(), bob.ID, ch.ID)
	if err != nil {
		t.Fatalf("bob: %v", err)
	}
	if len(bobs) != 0 {
		t.Errorf("expected empty for owner with no devices, got %+v", bobs)
	}
}

func TestChannelRepository_MembershipAndVisibility(t *testing.T) {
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
		t.Fatalf("CreateChannel: %v", err)
	}

	// Membership and subscription gates: alice should not see it
	// until both are in place AND the channel stays visible.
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

	// Hiding the channel kills visibility.
	cat.Visible = false
	if _, uErr := repo.UpdateChannel(t.Context(), cat); uErr != nil {
		t.Fatalf("UpdateChannel: %v", uErr)
	}
	visible, err = repo.IsListingVisibleToUser(t.Context(), rel.ID, alice.ID)
	if err != nil {
		t.Fatalf("IsReleaseVisibleToUser after hide: %v", err)
	}
	if visible {
		t.Errorf("expected not visible after channel hidden")
	}
}
