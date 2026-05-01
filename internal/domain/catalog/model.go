// Package catalog owns the slice-8 two-level model of curated
// releases:
//
//   - Release describes one Mender release wrapped with admin-supplied
//     display metadata (name, description, changelog, device types).
//     The mender_release_name is the unique key that ties the row to a
//     real release on Mender Server.
//
//   - Catalog is a named, admin-curated collection of releases. End
//     users see releases of catalogs they're explicitly subscribed
//     to, layered on top of device-type compatibility.
//
//   - Membership joins Catalog ↔ Release.
//   - Subscription joins Catalog ↔ User (end-user assignment).
//
// See docs/planning/04-domain-model.md §5 (revised on 2026-05-01 to
// drop the Channel/Visible/Published-on-the-entry model).
package catalog

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Release is the slice-8 successor to the slice-6 CatalogEntry. It
// carries display metadata only; the per-collection concerns live on
// Catalog and Membership.
type Release struct {
	ID                uuid.UUID
	Name              string
	MenderReleaseName string
	Description       string
	Changelog         string
	DeviceTypes       []string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Catalog is the named admin-curated collection. Visible doubles as
// the kill switch — flipping it false hides every member release
// from every subscriber until it's flipped back.
type Catalog struct {
	ID          uuid.UUID
	Name        string
	Description string
	Visible     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Membership joins a Catalog to a Release with bookkeeping for who
// added the link and when. Used by the admin "members" UI.
type Membership struct {
	CatalogID uuid.UUID
	ReleaseID uuid.UUID
	AddedAt   time.Time
	AddedBy   *uuid.UUID
}

// Subscription joins a Catalog to a User (end-user, typically). The
// admin manages these from the catalog detail page.
type Subscription struct {
	CatalogID    uuid.UUID
	UserID       uuid.UUID
	SubscribedAt time.Time
	SubscribedBy *uuid.UUID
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
	ErrNotFound       = errors.New("catalog entity not found")
	ErrAlreadyExists  = errors.New("catalog entity already exists with that key")
	ErrInUse          = errors.New("catalog has dependents and cannot be deleted")
	ErrNotSubscribed  = errors.New("user is not a subscriber to this catalog")
	ErrNotMember      = errors.New("release is not a member of this catalog")
)
