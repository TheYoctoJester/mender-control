// Package device holds the locally-cached Device entity. Mender Server is
// authoritative; the rows in this package are a sync cache populated by the
// device-sync worker. See docs/planning/04-domain-model.md §3.
package device

import (
	"time"

	"github.com/google/uuid"
)

type Status string

const (
	StatusAccepted        Status = "accepted"
	StatusPending         Status = "pending"
	StatusRejected        Status = "rejected"
	StatusPreauthorized   Status = "preauthorized"
	StatusNoAuth          Status = "noauth"
	StatusDecommissioned  Status = "decommissioned"
)

func (s Status) Valid() bool {
	switch s {
	case StatusAccepted, StatusPending, StatusRejected,
		StatusPreauthorized, StatusNoAuth, StatusDecommissioned:
		return true
	}
	return false
}

// Device is the cached view of a Mender Server device. ID is verbatim the
// Mender Server UUID. InventoryAttrs is the inventory scope (system +
// inventory + tags-effective) flattened into a name->value map; the Mender
// type is preserved (string, number, []string).
//
// ActiveOwnerID is populated by Repository.List from a JOIN against the
// active partial index; Repository.Get does not populate it (callers
// who need ownership lookup an Ownership directly).
//
// OrganizationID was added in slice 11. Every device belongs to exactly
// one organization. The Postgres column carries a default that pins
// new arrivals to the auto-created Default Organization, so the
// device-sync worker stays org-agnostic until an admin reassigns the
// row through the management API. The zero value (uuid.Nil) means
// "let the database default fill this in" on Upsert.
type Device struct {
	ID                uuid.UUID
	Name              string
	Status            Status
	DeviceType        string
	InstalledArtifact string
	LastSeenAt        *time.Time
	LastInventorySync time.Time
	InventoryAttrs    map[string]any
	Tags              map[string]string
	OrganizationID    uuid.UUID
	// ClaimKey is the short token a regular org member enters to
	// claim this device. The column has a DEFAULT that derives the
	// initial value from the device UUID; an admin can rotate it
	// via the repository's RegenerateClaimKey. Visibility is
	// admin-only at the API layer — physical possession of the
	// device (where the manufacturer printed/displayed the key) is
	// the auth signal for end users.
	ClaimKey          string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	ActiveOwnerID     *uuid.UUID
}

const (
	MaxNameLength       = 256
	MaxDeviceTypeLength = 256
	MaxArtifactLength   = 256
)
