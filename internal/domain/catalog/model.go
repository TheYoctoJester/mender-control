// Package catalog owns the curated list of releases the customer
// admin exposes to end users. Each entry maps to one Mender Server
// release; the admin can hide entries (visible=false), keep them as
// drafts (published_at IS NULL), or scope them to internal channels
// the end user never sees.
//
// See docs/planning/04-domain-model.md §5 and 06-database-schema.md §4.6.
package catalog

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

type Channel string

const (
	ChannelStable   Channel = "stable"
	ChannelBeta     Channel = "beta"
	ChannelInternal Channel = "internal"
)

func (c Channel) Valid() bool {
	switch c {
	case ChannelStable, ChannelBeta, ChannelInternal:
		return true
	}
	return false
}

// CatalogEntry maps 1:1 to a row in catalog_entries. DeviceTypes is
// the set of Mender device-type strings this entry is compatible
// with; the end-user query filters by overlap against the caller's
// owned devices' device_type values.
type CatalogEntry struct {
	ID                uuid.UUID
	Name              string
	MenderReleaseName string
	Description       string
	Changelog         string
	Channel           Channel
	Visible           bool
	DeviceTypes       []string
	PublishedAt       *time.Time
	PublishedBy       *uuid.UUID
	CreatedAt         time.Time
	UpdatedAt         time.Time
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
	ErrNotFound      = errors.New("catalog entry not found")
	ErrAlreadyExists = errors.New("catalog entry already exists for this release")
)
