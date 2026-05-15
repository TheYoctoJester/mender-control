// Package group owns the device-group entity and the (group, device)
// membership edge.
//
// A Group is an org-scoped, admin-curated bucket of devices: an
// organisation's "QA fleet", "Berlin office", "Raspberry Pi 4
// cohort". Membership is many-to-many — a device can sit in zero
// or many groups in its current organisation. Devices in a
// different organisation than the group are rejected at the
// repository edge with ErrDeviceOrgMismatch; uncategorised
// devices (organization_id = NULL) cannot be in any group at all.
//
// Group names are unique within their organisation, not globally,
// so two orgs can both own a "QA" group. The Postgres uniqueness
// constraint and the in-memory fake mirror that.
package group

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Sentinel errors. Repository implementations translate
// driver/storage errors into these so callers can branch on
// errors.Is without importing pgx.
var (
	ErrNotFound          = errors.New("group: not found")
	ErrAlreadyExists     = errors.New("group: name already used in this organization")
	ErrAlreadyMember     = errors.New("group: device is already a member")
	ErrDeviceOrgMismatch = errors.New("group: device is not in the group's organization")
)

const (
	MaxNameLength        = 256
	MaxDescriptionLength = 8192
)

// Group is the entity stored in `device_groups`. ImageID and
// CreatedBy are nullable; an empty Description is the default.
type Group struct {
	ID             uuid.UUID
	OrganizationID uuid.UUID
	Name           string
	Description    string
	ImageID        *uuid.UUID
	CreatedBy      *uuid.UUID
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Membership is one row of `device_group_members`. AddedBy is
// nullable: a row whose adder was later deleted survives with a
// nil reference.
type Membership struct {
	GroupID  uuid.UUID
	DeviceID uuid.UUID
	AddedAt  time.Time
	AddedBy  *uuid.UUID
}

// Summary enriches Group with the rolling count of devices in the
// group. The list endpoint uses this so the SPA can show "Berlin
// office · 14 devices" without a follow-up round-trip.
type Summary struct {
	Group
	DeviceCount int
}
