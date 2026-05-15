// Package channel owns the slice-8 two-level model of curated
// releases — renamed on 2026-05-02 from "catalog" to "channel" to
// match the user-facing vocabulary:
//
//   - Listing wraps one Mender Server release with admin-supplied
//     display metadata (name, description, changelog, device types).
//     The mender_release_name is the unique key tying the listing
//     back to the upstream artifact.
//
//   - Channel is a named, admin-curated collection of listings.
//     End users see listings of channels they're explicitly
//     subscribed to, layered on top of device-type compatibility.
//
//   - ChannelListing joins Channel ↔ Listing.
//
//   - Subscription joins Channel ↔ User (end-user assignment).
//
// See docs/planning/04-domain-model.md §5 (revised on 2026-05-02).
package channel

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Listing is the admin-curated wrapper around one Mender release.
// Display metadata only; per-channel concerns live on Channel +
// ChannelListing.
type Listing struct {
	ID                uuid.UUID
	Name              string
	MenderReleaseName string
	Description       string
	Changelog         string
	DeviceTypes       []string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	ImageID           *uuid.UUID
}

// Channel is the named admin-curated collection. Visible doubles as
// the kill switch — flipping it false hides every member listing
// from every subscriber until it's flipped back.
type Channel struct {
	ID          uuid.UUID
	Name        string
	Description string
	Visible     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ImageID     *uuid.UUID
}

// ChannelListing joins a Channel to a Listing with bookkeeping for
// who attached the link and when. Used by the admin "listings on
// this channel" UI.
type ChannelListing struct {
	ChannelID uuid.UUID
	ListingID uuid.UUID
	AddedAt   time.Time
	AddedBy   *uuid.UUID
}

// Subscription joins a Channel to a User (end-user, typically). The
// admin manages these from the channel detail page.
type Subscription struct {
	ChannelID    uuid.UUID
	UserID       uuid.UUID
	SubscribedAt time.Time
	SubscribedBy *uuid.UUID
}

// OrgSubscription joins a Channel to an Organization. Every member
// of the org gets visibility on the channel, in addition to any
// direct user subscriptions. End-user predicates UNION the two.
type OrgSubscription struct {
	ChannelID      uuid.UUID
	OrganizationID uuid.UUID
	SubscribedAt   time.Time
	SubscribedBy   *uuid.UUID
}

const (
	MaxNameLength            = 256
	MaxReleaseNameLength     = 256
	MaxDescriptionLength     = 8192
	MaxChangelogLength       = 8192
	MaxDeviceTypesPerEntry   = 256
	MaxDeviceTypeStringChars = 256
)

var (
	ErrNotFound         = errors.New("channel/listing not found")
	ErrAlreadyExists    = errors.New("channel/listing already exists with that key")
	ErrInUse            = errors.New("channel has dependents and cannot be deleted")
	ErrNotSubscribed    = errors.New("user is not a subscriber to this channel")
	ErrNotAttached      = errors.New("listing is not attached to this channel")
	ErrOrgNotSubscribed = errors.New("organization is not a subscriber to this channel")
)
