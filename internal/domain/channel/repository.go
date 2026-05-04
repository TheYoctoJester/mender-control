package channel

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// ListingListFilter narrows the admin Listing list. The end-user
// list (ListListingsForEndUser) uses a dedicated path because its
// predicate joins through subscriptions, channel_listings, and the
// device-type compatibility check on ownerships.
type ListingListFilter struct {
	Search string
	pagination.PageRequest
}

// ChannelListFilter narrows the admin Channel list.
type ChannelListFilter struct {
	Search   string
	PageSize int
}

// Repository persists every entity in this package. Listings (the
// per-Mender-release wrappers) and Channels (the admin-curated
// collections that hold them) live in one Postgres-backed type so
// transactional operations across the join tables are easy to
// express.
type Repository interface {
	// --- Listings ---------------------------------------------------------
	GetListing(ctx context.Context, id uuid.UUID) (Listing, error)
	GetListingByMenderReleaseName(ctx context.Context, name string) (Listing, error)
	CreateListing(ctx context.Context, l Listing) (Listing, error)
	UpdateListing(ctx context.Context, l Listing) (Listing, error)
	DeleteListing(ctx context.Context, id uuid.UUID) error
	ListListings(ctx context.Context, filter ListingListFilter) (pagination.Page[Listing], error)

	// ListListingsForEndUser returns listings the user can see
	// through any of their subscribed channels (visible=true) AND
	// that are compatible with at least one of their actively-owned
	// devices' device_type.
	ListListingsForEndUser(ctx context.Context, ownerID uuid.UUID, filter ListingListFilter) (pagination.Page[Listing], error)

	// IsListingVisibleToUser is the deployment-create scope check:
	// returns true iff there's any (channel, subscription) pair
	// that connects the user to this listing through a visible
	// channel.
	IsListingVisibleToUser(ctx context.Context, listingID, userID uuid.UUID) (bool, error)

	// --- Channels ---------------------------------------------------------
	GetChannel(ctx context.Context, id uuid.UUID) (Channel, error)
	CreateChannel(ctx context.Context, c Channel) (Channel, error)
	UpdateChannel(ctx context.Context, c Channel) (Channel, error)
	DeleteChannel(ctx context.Context, id uuid.UUID) error
	ListChannels(ctx context.Context, filter ChannelListFilter) ([]Channel, error)

	// --- Channel ↔ Listing memberships -----------------------------------
	AttachListing(ctx context.Context, channelID, listingID uuid.UUID, addedBy *uuid.UUID) error
	DetachListing(ctx context.Context, channelID, listingID uuid.UUID) error
	ListChannelListings(ctx context.Context, channelID uuid.UUID) ([]Listing, error)
	ListChannelsForListing(ctx context.Context, listingID uuid.UUID) ([]Channel, error)

	// --- Subscriptions ----------------------------------------------------
	AddSubscriber(ctx context.Context, channelID, userID uuid.UUID, subscribedBy *uuid.UUID) error
	RemoveSubscriber(ctx context.Context, channelID, userID uuid.UUID) error
	ListSubscribers(ctx context.Context, channelID uuid.UUID) ([]Subscriber, error)
	ListChannelsForUser(ctx context.Context, userID uuid.UUID) ([]Channel, error)

	// ListChannelsForEndUser is the visibility-aware sibling of
	// ListChannelsForUser: returns only channels with visible=true.
	// Used by GET /me/channels (the end-user "Releases by channel"
	// surface).
	ListChannelsForEndUser(ctx context.Context, userID uuid.UUID) ([]Channel, error)

	// ListChannelListingsForEndUser returns the listings attached
	// to channelID that overlap one of userID's actively-owned
	// device types. Caller verifies channel visibility +
	// subscription separately (typically via ListChannelsForEndUser
	// in the same request).
	ListChannelListingsForEndUser(ctx context.Context, userID, channelID uuid.UUID) ([]Listing, error)

	// --- Organization subscriptions --------------------------------------
	//
	// Mirrors AddSubscriber/RemoveSubscriber/ListSubscribers but on
	// the organization axis. End-user predicates union direct
	// (user) and indirect (via org membership) cases.
	AddOrgSubscriber(ctx context.Context, channelID, orgID uuid.UUID, subscribedBy *uuid.UUID) error
	RemoveOrgSubscriber(ctx context.Context, channelID, orgID uuid.UUID) error
	ListOrgSubscribers(ctx context.Context, channelID uuid.UUID) ([]OrgSubscriber, error)
}

// Subscriber is the lightweight user shape returned by the channel
// detail "who's subscribed" view. Email + display name is enough.
type Subscriber struct {
	UserID       uuid.UUID
	Email        string
	DisplayName  string
	Role         string
	SubscribedAt time.Time
}

// OrgSubscriber is the lightweight org shape for the channel-
// detail "Organizations" section. Carrying name + description
// avoids a second round-trip from the SPA.
type OrgSubscriber struct {
	OrganizationID uuid.UUID
	Name           string
	Description    string
	SubscribedAt   time.Time
}
