// Package claim owns the device-claim workflow that lets a regular
// org member request ownership of an unassigned device, and an org
// admin accept or reject the request.
//
// See docs/planning/04-domain-model.md §16 (Claim) for the full
// lifecycle and the cascade rules.
package claim

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Sentinel errors. Repository implementations translate
// driver/storage errors into these so callers can branch on
// errors.Is without importing pgx.
var (
	ErrNotFound       = errors.New("claim: not found")
	ErrAlreadyPending = errors.New("claim: a pending claim already exists for this user/device")
	ErrNotPending     = errors.New("claim: claim is not pending")
	ErrInvalidStatus  = errors.New("claim: invalid status")
)

const (
	MaxNoteLength           = 4096
	MaxResolutionNoteLength = 4096
)

// Status is the lifecycle state of a claim.
//
//	pending → accepted        admin clicked Accept; ownership row written
//	pending → rejected        admin clicked Reject (with optional reason)
//	pending → cancelled       claimant withdrew their own claim
//	pending → auto_rejected   system invalidated the claim because the
//	                          device was assigned outside the flow,
//	                          moved orgs, or the claimant left the org
type Status string

const (
	StatusPending      Status = "pending"
	StatusAccepted     Status = "accepted"
	StatusRejected     Status = "rejected"
	StatusCancelled    Status = "cancelled"
	StatusAutoRejected Status = "auto_rejected"
)

func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusAccepted, StatusRejected, StatusCancelled, StatusAutoRejected:
		return true
	}
	return false
}

func (s Status) IsTerminal() bool {
	return s != StatusPending
}

// AutoRejectReason is the metadata reason the system stamps when
// auto-rejecting a pending claim. The values are also recorded in
// the audit log's metadata.reason field for the claim.auto_reject
// action.
type AutoRejectReason string

const (
	// ReasonDeviceAssigned: an admin used POST /ownerships to
	// assign the device directly. All pending claims for the
	// device are invalidated.
	ReasonDeviceAssigned AutoRejectReason = "device_assigned"
	// ReasonDeviceMoved: the device's organization changed via
	// PATCH /devices/{id}/organization. Pending claims targeted
	// at the old org's members no longer make sense.
	ReasonDeviceMoved AutoRejectReason = "device_moved"
	// ReasonMemberRemoved: the claimant lost their membership in
	// the device's org (admin removed them, or membership was
	// otherwise dissolved). Their pending claims for that org's
	// devices are invalidated.
	ReasonMemberRemoved AutoRejectReason = "member_removed"
	// ReasonSiblingAccepted: when an admin accepts one claim,
	// other pending claims on the same device are auto-rejected
	// in the same transaction.
	ReasonSiblingAccepted AutoRejectReason = "sibling_accepted"
	// ReasonClaimantDisabled: the claimant's account was disabled
	// by an admin. Pending claims by a disabled user can never be
	// accepted (the user couldn't log in to use the device anyway),
	// so the cascade clears them at disable time.
	ReasonClaimantDisabled AutoRejectReason = "claimant_disabled"
)

// Claim is the persisted record of a single claim. ResolvedBy is
// non-nil for terminal states; for AutoRejected it is the actor
// that triggered the cascade (the admin who assigned, moved, or
// removed; or the accepter on a sibling).
type Claim struct {
	ID             uuid.UUID
	DeviceID       uuid.UUID
	OrganizationID uuid.UUID
	ClaimantID     uuid.UUID
	Status         Status
	Note           string
	ResolvedAt     *time.Time
	ResolvedBy     *uuid.UUID
	ResolutionNote string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Detail enriches Claim with denormalized claimant fields so the
// admin Inbox / per-device list can render a row without a second
// round-trip. The repository's ListPendingForOrgs / ListPendingForDevice
// produces this shape.
type Detail struct {
	Claim
	ClaimantEmail       string
	ClaimantDisplayName string
	DeviceName          string // best-effort; "" when no name
	DeviceType          string
}
